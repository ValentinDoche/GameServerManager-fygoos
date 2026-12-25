package gsm

import (
	"embed"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net/http"
	"path"
	"strconv"
	"strings"
	"time"
)

//go:embed ui
var uiFiles embed.FS

const (
	maxBody         = 16 << 10
	requestedWith   = "gameservermanager" // X-Requested-With on changes: forces a CORS preflight cross-site
	contentSecurity = "default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data:; " +
		"connect-src 'self'; object-src 'none'; base-uri 'self'; form-action 'none'; frame-ancestors 'self'"
	heartbeat = 15 * time.Second
)

// Handler serves the UI and the API, under prefix or not (the gateway may strip
// it). access tells which requests may change something.
func Handler(m *Manager, prefix string, access *Access) http.Handler {
	ui, err := fs.Sub(uiFiles, "ui")
	if err != nil {
		panic(err) // the ui folder is embedded at build time
	}
	a := api{m: m, access: access, run: strconv.FormatInt(time.Now().UnixNano(), 36)}
	mux := http.NewServeMux()
	files := http.FileServerFS(ui)
	mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		// Revalidate every time: a new package must not run with an old app.js.
		w.Header().Set("Cache-Control", "no-cache")
		files.ServeHTTP(w, r)
	})
	mux.HandleFunc("GET /api/runtime", a.runtime)
	mux.HandleFunc("GET /api/templates", func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, http.StatusOK, m.opt.Templates) })
	mux.HandleFunc("GET /api/servers", func(w http.ResponseWriter, r *http.Request) {
		list := m.Servers()
		for i := range list {
			list[i] = a.shown(r, list[i])
		}
		writeJSON(w, http.StatusOK, list)
	})
	mux.HandleFunc("GET /api/servers/{id}", func(w http.ResponseWriter, r *http.Request) {
		a.answer(w, r, http.StatusOK)(m.Server(r.PathValue("id")))
	})
	mux.HandleFunc("GET /api/servers/{id}/console", a.console)

	mux.HandleFunc("POST /api/servers", a.change(func(w http.ResponseWriter, r *http.Request) {
		var q CreateRequest
		if !readJSON(w, r, &q) {
			return
		}
		id, err := m.Create(r.Context(), q)
		if err != nil {
			writeError(w, r, err)
			return
		}
		a.answer(w, r, http.StatusCreated)(m.Server(id))
	}))
	mux.HandleFunc("DELETE /api/servers/{id}", a.change(func(w http.ResponseWriter, r *http.Request) {
		if err := m.Delete(r.Context(), r.PathValue("id")); err != nil {
			writeError(w, r, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	action := func(do func(r *http.Request, id string) error) http.HandlerFunc {
		return a.change(func(w http.ResponseWriter, r *http.Request) {
			if err := do(r, r.PathValue("id")); err != nil {
				writeError(w, r, err)
				return
			}
			a.answer(w, r, http.StatusAccepted)(m.Server(r.PathValue("id")))
		})
	}
	mux.HandleFunc("POST /api/servers/{id}/start", action(func(r *http.Request, id string) error { return m.Start(r.Context(), id) }))
	mux.HandleFunc("POST /api/servers/{id}/stop", action(func(_ *http.Request, id string) error { return m.Stop(id, false) }))
	mux.HandleFunc("POST /api/servers/{id}/restart", action(func(_ *http.Request, id string) error { return m.Restart(id) }))
	mux.HandleFunc("POST /api/servers/{id}/command", a.change(func(w http.ResponseWriter, r *http.Request) {
		var q struct {
			Command string `json:"command"`
		}
		if !readJSON(w, r, &q) {
			return
		}
		if err := m.Command(r.Context(), r.PathValue("id"), q.Command); err != nil {
			writeError(w, r, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", contentSecurity)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		if r.URL.Path == prefix {
			http.Redirect(w, r, prefix+"/", http.StatusMovedPermanently)
			return
		}
		r2 := r.Clone(r.Context())
		if rest, ok := strings.CutPrefix(r.URL.Path, prefix+"/"); ok {
			r2.URL.Path, r2.URL.RawPath = "/"+rest, ""
		}
		// No redirect to a cleaned path: it would lose the prefix.
		if p := r2.URL.Path; path.Clean(p) != strings.TrimSuffix(p, "/") && p != "/" {
			writeError(w, r, fail(CodeNotFound, nil))
			return
		}
		mux.ServeHTTP(w, r2)
	})
}

type api struct {
	m      *Manager
	access *Access
	run    string // tells the line numbers of this run from those of another
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	b, err := json.Marshal(v) // before the status: a failure must not look like an answer
	if err != nil {
		log.Printf("answer: %v", err)
		status, b = http.StatusInternalServerError, []byte(`{"error":{"code":"internal","message":"Something went wrong. See the log of the app."}}`)
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	w.Write(append(b, '\n')) //nolint:errcheck // the client may be gone
}

func writeError(w http.ResponseWriter, r *http.Request, err error) {
	code := codeOf(err)
	if code != CodeForbidden && code != CodeMissingHeader && code != CodeNotFound {
		log.Printf("%s %.200q: %v", r.Method, r.URL.Path, err)
	}
	writeJSON(w, messages[code].status, map[string]Problem{"error": problem(code)})
}

// shown takes the settings of the game out of what others than admins get.
func (a api) shown(r *http.Request, v ServerView) ServerView {
	if !a.access.canEdit(r) {
		v.Variables = nil
	}
	return v
}

func (a api) answer(w http.ResponseWriter, r *http.Request, status int) func(ServerView, error) {
	return func(v ServerView, err error) {
		if err != nil {
			writeError(w, r, err)
			return
		}
		writeJSON(w, status, a.shown(r, v))
	}
}

func readJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody))
	dec.DisallowUnknownFields()
	err := dec.Decode(v)
	if err == nil {
		if _, more := dec.Token(); more != io.EOF {
			err = fmt.Errorf("something after the JSON")
		}
	}
	if err != nil {
		writeError(w, r, fail(CodeBadRequest, err))
		return false
	}
	return true
}

// change lets a request through only from the FygoOS window of an admin.
func (a api) change(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if v := r.Header.Values("X-Requested-With"); len(v) != 1 || v[0] != requestedWith {
			writeError(w, r, fail(CodeMissingHeader, nil))
			return
		}
		if !a.access.canEdit(r) {
			writeError(w, r, fail(CodeForbidden, nil))
			return
		}
		next(w, r)
	}
}

func (a api) runtime(w http.ResponseWriter, r *http.Request) {
	out := struct {
		Reachable bool        `json:"reachable"`
		CanEdit   bool        `json:"canEdit"`
		CanRead   bool        `json:"canRead"` // the consoles
		Engine    *EngineInfo `json:"engine,omitempty"`
		DiskFree  *int64      `json:"disk_free_mb,omitempty"` // where the servers are
		DiskMode  string      `json:"diskMode"`               // watched: measured now and then; strict would be a quota
		Error     *Problem    `json:"error,omitempty"`
	}{DiskMode: "watched", CanEdit: a.access.canEdit(r), CanRead: a.access.canRead(r)}
	if free, ok := a.m.opt.DiskFree(a.m.store.dir); ok {
		out.DiskFree = &free
	}
	info, err := a.m.Info(r.Context())
	if err != nil {
		p := problem(codeOf(err))
		out.Error = &p
	} else {
		out.Reachable, out.Engine = true, &info
	}
	writeJSON(w, http.StatusOK, out)
}

// console sends the history, then each new line and each change of state. A
// browser that comes back gives the last line it has; "reset" tells it to empty
// its screen when that line belongs to another run of the app.
func (a api) console(w http.ResponseWriter, r *http.Request) {
	if !a.access.canRead(r) {
		writeError(w, r, fail(CodeForbidden, nil))
		return
	}
	admin := a.access.canEdit(r)
	id := r.PathValue("id")
	c, err := a.m.console(id)
	if err != nil {
		writeError(w, r, err)
		return
	}
	var after uint64
	if run, n, ok := strings.Cut(r.Header.Get("Last-Event-ID"), "-"); ok && run == a.run {
		after, _ = strconv.ParseUint(n, 10, 64)
	}
	history, next, stop, ok := c.Watch(after)
	if !ok {
		http.Error(w, "too many viewers", http.StatusServiceUnavailable)
		return
	}
	defer stop()
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Accel-Buffering", "no")
	rc := http.NewResponseController(w)
	send := func(event, eventID string, v any) bool {
		b, err := json.Marshal(v)
		if err != nil {
			return false
		}
		rc.SetWriteDeadline(time.Now().Add(heartbeat)) //nolint:errcheck // not in tests
		if eventID != "" {
			fmt.Fprintf(w, "id: %s\n", eventID)
		}
		_, err = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, b)
		return err == nil
	}
	line := func(l Line) bool {
		if l.Stream == "input" && !admin {
			return true // what an admin typed may be a password
		}
		return send("line", a.run+"-"+strconv.FormatUint(l.N, 10), l)
	}
	if after == 0 {
		send("reset", "", struct{}{})
	}
	for _, l := range history {
		if !line(l) {
			return
		}
	}
	var shown string
	state := func() bool { // false when the server is gone or the browser is
		v, err := a.m.Server(id)
		if err != nil {
			send("deleted", "", struct{}{})
			rc.Flush() //nolint:errcheck
			return false
		}
		v = a.shown(r, v)
		if b, _ := json.Marshal(v); string(b) != shown {
			shown = string(b)
			if !send("state", "", v) {
				return false
			}
		}
		return rc.Flush() == nil
	}
	if !state() {
		return
	}
	tick := time.NewTicker(500 * time.Millisecond)
	defer tick.Stop()
	alive := time.Now()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-a.m.ctx.Done():
			return
		case l, open := <-next:
			if !open || !line(l) || rc.Flush() != nil {
				return
			}
		case <-tick.C:
			if time.Since(alive) > heartbeat {
				alive = time.Now()
				rc.SetWriteDeadline(alive.Add(heartbeat)) //nolint:errcheck
				if _, err := io.WriteString(w, ": alive\n\n"); err != nil {
					return
				}
			}
			if !state() {
				return
			}
		}
	}
}
