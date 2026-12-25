package broker

import (
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"net/url"
	"time"

	"gameservermanager-fygoos/gsm/wire"
)

const (
	maxRequests = 128 // at the same time
	maxLogs     = 64  // of them, so that logs never keep the other verbs out
	bodyTimeout = 10 * time.Second
)

// Handler offers the verbs of BROKER.md and nothing else. Who may call it is
// checked before, on the connection: see Listen.
func (b *Broker) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/runtime", noBody(func(w http.ResponseWriter, r *http.Request) error {
		v, err := b.Runtime(r.Context())
		if err != nil {
			return err
		}
		return answer(w, v)
	}))
	mux.HandleFunc("GET /v1/templates", noBody(func(w http.ResponseWriter, _ *http.Request) error { return answer(w, b.Games()) }))
	mux.HandleFunc("GET /v1/servers", noBody(func(w http.ResponseWriter, r *http.Request) error { return answer(w, b.Servers(r.Context())) }))
	mux.HandleFunc("PUT /v1/servers/{id}", withBody(func(r *http.Request, q wire.Install) error {
		return b.Install(r.Context(), r.PathValue("id"), q)
	}))
	mux.HandleFunc("POST /v1/servers/{id}/input", withBody(func(r *http.Request, q wire.Input) error {
		return b.Input(r.Context(), r.PathValue("id"), q.Line)
	}))
	for name, do := range map[string]func(*http.Request, string) error{
		"start":        func(r *http.Request, id string) error { return b.Start(r.Context(), id) },
		"stop":         func(r *http.Request, id string) error { return b.Stop(r.Context(), id) },
		"kill":         func(r *http.Request, id string) error { return b.Kill(r.Context(), id) },
		"remove":       func(r *http.Request, id string) error { return b.Remove(r.Context(), id) },
		"delete-files": func(r *http.Request, id string) error { return b.DeleteFiles(r.Context(), id) },
	} {
		mux.HandleFunc("POST /v1/servers/{id}/"+name, noBody(func(w http.ResponseWriter, r *http.Request) error {
			if err := do(r, r.PathValue("id")); err != nil {
				return err
			}
			w.WriteHeader(http.StatusNoContent)
			return nil
		}))
	}
	logs := make(chan struct{}, maxLogs)
	mux.HandleFunc("GET /v1/servers/{id}/logs", func(w http.ResponseWriter, r *http.Request) {
		if !take(logs) {
			refuse(w, r, wire.Fail(wire.CodeBusy, nil))
			return
		}
		defer func() { <-logs }()
		b.logs(w, r)
	})

	all := make(chan struct{}, maxRequests)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !take(all) {
			refuse(w, r, wire.Fail(wire.CodeBusy, nil))
			return
		}
		defer func() { <-all }()
		mux.ServeHTTP(w, r)
	})
}

func take(slots chan struct{}) bool {
	select {
	case slots <- struct{}{}:
		return true
	default:
		return false
	}
}

// valid refuses what no verb uses, instead of ignoring it.
func valid(r *http.Request, query url.Values) error {
	if id := r.PathValue("id"); id != "" && !wire.ValidID(id) {
		return wire.Failf(wire.CodeBadRequest, "id %.40q", id)
	}
	if got := r.URL.RawQuery; got != query.Encode() {
		return wire.Failf(wire.CodeBadRequest, "query %.80q", got)
	}
	return nil
}

func noBody(do func(http.ResponseWriter, *http.Request) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		err := valid(r, nil)
		if err == nil && r.ContentLength != 0 {
			err = wire.Failf(wire.CodeBadRequest, "this verb takes no body")
		}
		if err == nil {
			err = do(w, r)
		}
		if err != nil {
			refuse(w, r, err)
		}
	}
}

func withBody[T any](do func(*http.Request, T) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		http.NewResponseController(w).SetReadDeadline(time.Now().Add(bodyTimeout)) //nolint:errcheck // not in tests
		var q T
		err := valid(r, nil)
		if err == nil {
			err = wire.Decode(http.MaxBytesReader(w, r.Body, wire.MaxBody), &q)
		}
		http.NewResponseController(w).SetReadDeadline(time.Time{}) //nolint:errcheck
		if err == nil {
			err = do(r, q)
		}
		if err != nil {
			refuse(w, r, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

func answer(w http.ResponseWriter, v any) error {
	out, err := json.Marshal(v)
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "application/json")
	w.Write(out) //nolint:errcheck // the caller may be gone
	return nil
}

// refuse sends the code only: what Go says about it may hold a path.
func refuse(w http.ResponseWriter, r *http.Request, err error) {
	log.Printf("%s %.100q: %.500v", r.Method, r.URL.Path, err)
	status := http.StatusConflict
	switch wire.CodeOf(err) {
	case wire.CodeBadRequest:
		status = http.StatusBadRequest
	case wire.CodeNotFound:
		status = http.StatusNotFound
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(struct { //nolint:errcheck
		Code wire.Code `json:"code"`
	}{wire.CodeOf(err)})
}

// logs streams the output of the last container until it stops, one JSON object
// per chunk. since is the only parameter.
func (b *Broker) logs(w http.ResponseWriter, r *http.Request) {
	var since time.Time
	query := url.Values{}
	if s := r.URL.Query().Get("since"); s != "" {
		var err error
		if since, err = time.Parse(time.RFC3339Nano, s); err != nil {
			refuse(w, r, wire.Fail(wire.CodeBadRequest, err))
			return
		}
		query.Set("since", s)
	}
	err := valid(r, query)
	if err == nil && r.ContentLength != 0 {
		err = wire.Failf(wire.CodeBadRequest, "this verb takes no body")
	}
	if err != nil {
		refuse(w, r, err)
		return
	}
	rc, enc, begun := http.NewResponseController(w), json.NewEncoder(w), false
	ctx, cancel := contextOf(r, b)
	defer cancel()
	err = b.Log(ctx, r.PathValue("id"), since, func(container string) {
		begun = true
		w.Header().Set("Content-Type", "application/x-ndjson")
		w.Header().Set(wire.HeaderContainer, container)
		w.WriteHeader(http.StatusOK)
		rc.Flush() //nolint:errcheck
	}, func(c wire.Chunk) {
		rc.SetWriteDeadline(time.Now().Add(time.Minute)) //nolint:errcheck
		if enc.Encode(c) != nil || rc.Flush() != nil {
			cancel()
		}
	})
	if err != nil && !begun {
		refuse(w, r, err)
	} else if err != nil && !errors.Is(err, io.EOF) && ctx.Err() == nil {
		log.Printf("log of %s: %v", r.PathValue("id"), err)
	}
}
