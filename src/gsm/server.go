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

	"gameservermanager-fygoos/gsm/logs"
	"gameservermanager-fygoos/gsm/wire"
)

//go:embed ui
var uiFiles embed.FS

const (
	requestedWith   = "gameservermanager" // X-Requested-With on changes: forces a CORS preflight cross-site
	contentSecurity = "default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data:; " +
		"connect-src 'self'; object-src 'none'; base-uri 'self'; form-action 'none'; frame-ancestors 'self'"
	heartbeat    = 25 * time.Second // the nginx of FygoOS cuts a silent connection after 300 s
	writeTimeout = 15 * time.Second
	errorsLogged = 5 // a minute for each code: any local user can cause some
)

// Handler serves the UI and the API, under prefix or not (the gateway may strip
// it). Every route of the API goes through guard, but the one that tells the UI
// who it talks to.
func Handler(m *Manager, prefix string, access *Access, audit *Audit) http.Handler {
	ui, err := fs.Sub(uiFiles, "ui")
	if err != nil {
		panic(err) // the ui folder is embedded at build time
	}
	a := api{m: m, access: access, audit: audit, errors: logs.NewLimiter(errorsLogged, time.Minute), run: strconv.FormatInt(time.Now().UnixNano(), 36)}
	mux := http.NewServeMux()
	files := http.FileServerFS(ui)
	mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		// Revalidate every time: a new package must not run with an old app.js.
		w.Header().Set("Cache-Control", "no-cache")
		files.ServeHTTP(w, r)
	})
	mux.HandleFunc("GET /api/runtime", a.runtime)
	mux.HandleFunc("GET /api/templates", a.guard(RightView, func(w http.ResponseWriter, _ *http.Request, _ User) error {
		writeJSON(w, http.StatusOK, m.Games())
		return nil
	}))
	mux.HandleFunc("GET /api/servers", a.guard(RightView, func(w http.ResponseWriter, _ *http.Request, _ User) error {
		writeJSON(w, http.StatusOK, m.Servers())
		return nil
	}))
	mux.HandleFunc("GET /api/servers/{id}", a.guard(RightView, func(w http.ResponseWriter, r *http.Request, _ User) error {
		return a.server(w, r.PathValue("id"), http.StatusOK)
	}))
	mux.HandleFunc("GET /api/servers/{id}/console", a.guard(RightConsole, a.console))

	mux.HandleFunc("POST /api/servers", a.change("create", RightAdmin, func(w http.ResponseWriter, r *http.Request, u User) (string, error) {
		var q CreateRequest
		if err := readJSON(w, r, &q); err != nil {
			return "", err
		}
		id, err := m.Create(r.Context(), u, q)
		if err != nil {
			return id, err
		}
		return id, a.server(w, id, http.StatusCreated)
	}))
	mux.HandleFunc("DELETE /api/servers/{id}", a.change("delete", RightAdmin, func(w http.ResponseWriter, r *http.Request, _ User) (string, error) {
		id := r.PathValue("id")
		if err := m.Delete(r.Context(), id); err != nil {
			return id, err
		}
		w.WriteHeader(http.StatusNoContent)
		return id, nil
	}))
	for name, do := range map[string]func(r *http.Request, id string) error{
		"start":   func(r *http.Request, id string) error { return m.Start(r.Context(), id) },
		"stop":    func(r *http.Request, id string) error { return m.Stop(r.Context(), id) },
		"kill":    func(r *http.Request, id string) error { return m.Kill(r.Context(), id) },
		"restart": func(_ *http.Request, id string) error { return m.Restart(id) },
	} {
		mux.HandleFunc("POST /api/servers/{id}/"+name, a.change(name, RightPower, func(w http.ResponseWriter, r *http.Request, _ User) (string, error) {
			id := r.PathValue("id")
			if err := do(r, id); err != nil {
				return id, err
			}
			return id, a.server(w, id, http.StatusAccepted)
		}))
	}
	// The audit says that a command was typed, not which one: it may hold a password.
	mux.HandleFunc("POST /api/servers/{id}/command", a.change("command", RightConsole, func(w http.ResponseWriter, r *http.Request, _ User) (string, error) {
		id := r.PathValue("id")
		var q struct {
			Command string `json:"command"`
		}
		if err := readJSON(w, r, &q); err != nil {
			return id, err
		}
		if err := m.Command(r.Context(), id, q.Command); err != nil {
			return id, err
		}
		w.WriteHeader(http.StatusNoContent)
		return id, nil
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
			a.fail(w, r, wire.Fail(wire.CodeNotFound, nil))
			return
		}
		mux.ServeHTTP(w, r2)
	})
}

type api struct {
	m      *Manager
	access *Access
	audit  *Audit
	errors *logs.Limiter // by code
	run    string        // tells the line numbers of this run from those of another
}

// guard lets a request through when its sender has a right on the server of the
// path, if any.
func (a api) guard(right Right, next func(http.ResponseWriter, *http.Request, User) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		u, err := a.allowed(r, right)
		if err == nil {
			err = next(w, r, u)
		}
		if err != nil {
			a.fail(w, r, err)
		}
	}
}

func (a api) allowed(r *http.Request, right Right) (User, error) {
	u, ok := a.access.who(r)
	if !ok {
		return u, wire.Fail(CodeForbidden, nil)
	}
	id := r.PathValue("id")
	if id == "" {
		if !a.access.may(u, right, nil) {
			return u, wire.Fail(CodeForbidden, nil)
		}
		return u, nil
	}
	rec, err := a.m.record(id)
	if !a.access.may(u, right, &rec) { // before "not found": that would tell which ids exist
		return u, wire.Fail(CodeForbidden, nil)
	}
	return u, err
}

// change is guard for what changes something: only from our own page, and
// written in the audit log. next returns the id of the server.
func (a api) change(action string, right Right, next func(http.ResponseWriter, *http.Request, User) (string, error)) http.HandlerFunc {
	guarded := a.guard(right, func(w http.ResponseWriter, r *http.Request, u User) error {
		id, err := next(w, r, u)
		a.audit.Add(u, action, id, err)
		return err
	})
	return func(w http.ResponseWriter, r *http.Request) {
		if v := r.Header.Values("X-Requested-With"); len(v) != 1 || v[0] != requestedWith {
			a.fail(w, r, wire.Fail(CodeMissingHeader, nil))
			return
		}
		if !sameOrigin(r) {
			a.fail(w, r, wire.Failf(CodeBadOrigin, "Origin %.100q, Host %.100q, Sec-Fetch-Site %.40q", r.Header.Get("Origin"), r.Host, r.Header.Get("Sec-Fetch-Site")))
			return
		}
		guarded(w, r)
	}
}

func (a api) server(w http.ResponseWriter, id string, status int) error {
	v, err := a.m.Server(id)
	if err != nil {
		return err
	}
	writeJSON(w, status, v)
	return nil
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

func (a api) fail(w http.ResponseWriter, r *http.Request, err error) {
	code := wire.CodeOf(err)
	if code != CodeForbidden && code != CodeMissingHeader && code != wire.CodeNotFound {
		a.errors.Printf(string(code), "%s %.200q: %.500v", r.Method, r.URL.Path, err)
	}
	writeJSON(w, messages[code].status, map[string]*Problem{"error": problem(code)})
}

func readJSON(w http.ResponseWriter, r *http.Request, v any) error {
	return wire.Decode(http.MaxBytesReader(w, r.Body, wire.MaxBody), v)
}

// runtime tells the UI whether its user is an admin; the rest is for admins.
func (a api) runtime(w http.ResponseWriter, r *http.Request) {
	type engine struct {
		Version  string  `json:"version"`
		Arch     string  `json:"arch"`
		CPUs     float64 `json:"cpus"`
		MemoryMB int64   `json:"memory_mb"`
	}
	var out struct {
		Reachable bool     `json:"reachable"`
		CanEdit   bool     `json:"canEdit"`
		CanRead   bool     `json:"canRead"`
		Engine    *engine  `json:"engine,omitempty"`
		DiskFree  *int64   `json:"disk_free_mb,omitempty"` // where the servers are
		DiskMode  string   `json:"diskMode,omitempty"`
		Error     *Problem `json:"error,omitempty"`
	}
	u, ok := a.access.who(r)
	if !ok || !a.access.may(u, RightView, nil) {
		out.Error = problem(CodeForbidden)
		writeJSON(w, http.StatusOK, out)
		return
	}
	out.CanRead, out.CanEdit = true, a.access.may(u, RightAdmin, nil)
	v, err := a.m.broker.Runtime(r.Context())
	if err != nil {
		out.Error = problem(wire.CodeOf(err))
	} else {
		out.Reachable, out.DiskFree, out.DiskMode = true, v.DiskFree, v.DiskMode
		out.Engine = &engine{v.Version, v.Arch, v.CPUs, v.MemoryMB}
	}
	writeJSON(w, http.StatusOK, out)
}

// console sends the history, then each new line and each change of state. A
// browser that comes back gives the last line it has; "reset" tells it to empty
// its screen when that line belongs to another run of the app.
func (a api) console(w http.ResponseWriter, r *http.Request, u User) error {
	id := r.PathValue("id")
	s, err := a.m.get(id)
	if err != nil {
		return err
	}
	rec, err := a.m.record(id)
	if err != nil {
		return err
	}
	// What an admin typed may be a password.
	typed := a.access.may(u, RightAdmin, &rec)
	var after uint64
	if run, n, ok := strings.Cut(r.Header.Get("Last-Event-ID"), "-"); ok && run == a.run {
		after, _ = strconv.ParseUint(n, 10, 64)
	}
	history, next, stop, ok := s.console.Watch(after, u.Admin)
	if !ok {
		return wire.Fail(CodeViewers, nil)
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
		rc.SetWriteDeadline(time.Now().Add(writeTimeout)) //nolint:errcheck // not in tests
		if eventID != "" {
			fmt.Fprintf(w, "id: %s\n", eventID)
		}
		_, err = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, b)
		return err == nil
	}
	line := func(l Line) bool {
		if l.Stream == "input" && !typed {
			return true
		}
		return send("line", a.run+"-"+strconv.FormatUint(l.N, 10), l)
	}
	if after == 0 {
		send("reset", "", struct{}{})
	}
	for _, l := range history {
		if !line(l) {
			return nil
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
		if b, _ := json.Marshal(v); string(b) != shown {
			shown = string(b)
			if !send("state", "", v) {
				return false
			}
		}
		return rc.Flush() == nil
	}
	if !state() {
		return nil
	}
	tick := time.NewTicker(500 * time.Millisecond)
	defer tick.Stop()
	alive := time.Now()
	for {
		select {
		case <-r.Context().Done():
			return nil
		case <-a.m.ctx.Done():
			return nil
		case l, open := <-next:
			if !open || !line(l) || rc.Flush() != nil {
				return nil
			}
		case <-tick.C:
			if time.Since(alive) >= heartbeat {
				alive = time.Now()
				rc.SetWriteDeadline(alive.Add(writeTimeout)) //nolint:errcheck
				if _, err := io.WriteString(w, ": alive\n\n"); err != nil {
					return nil
				}
			}
			if !state() {
				return nil
			}
		}
	}
}
