package gsm

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

const (
	testPrefix = "/app/gameservermanager"
	listedUID  = 990
)

// peer is the process at the other end of the socket; not known on the port.
type peer struct {
	uid   uint32
	known bool
}

func (p peer) UID(*http.Request) (uint32, bool) { return p.uid, p.known }

type request struct {
	method, path, body string
	with, admin        []string
	host, remote       string
}

func (q request) send(h http.Handler) *httptest.ResponseRecorder {
	r := httptest.NewRequest(q.method, q.path, strings.NewReader(q.body))
	r.Header["X-Requested-With"], r.Header[adminHeader] = q.with, q.admin
	if q.host != "" {
		r.Host = q.host
	}
	if q.remote != "" {
		r.RemoteAddr = q.remote
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func errorCode(w *httptest.ResponseRecorder) Code {
	var e struct{ Error Problem }
	json.Unmarshal(w.Body.Bytes(), &e)
	return e.Error.Code
}

var (
	ours = []string{requestedWith}
	yes  = []string{"true"}
)

func changes(id string) []request {
	return []request{
		{method: "POST", path: "/api/servers", body: `{"name":"x","template":"openttd","ports":{"SERVER_PORT":5000}}`},
		{method: "POST", path: "/api/servers/" + id + "/start"},
		{method: "POST", path: "/api/servers/" + id + "/stop"},
		{method: "POST", path: "/api/servers/" + id + "/restart"},
		{method: "POST", path: "/api/servers/" + id + "/command", body: `{"command":"ping"}`},
		{method: "DELETE", path: "/api/servers/" + id},
	}
}

func TestOnlyAnAdminInTheFygoOSWindowMayChangeAnything(t *testing.T) {
	m := startManager(t, t.TempDir(), newFake())
	id := newServer(t, m, 3979)
	for name, c := range map[string]struct {
		peer
		with, admin []string
		want        Code
	}{
		"port":                    {peer{}, ours, yes, CodeForbidden},
		"other local user":        {peer{1000, true}, ours, yes, CodeForbidden},
		"unknown peer, uid 990":   {peer{listedUID, false}, ours, yes, CodeForbidden},
		"no admin header":         {peer{0, true}, ours, nil, CodeForbidden},
		"not admin":               {peer{0, true}, ours, []string{"false"}, CodeForbidden},
		"admin header twice":      {peer{0, true}, ours, []string{"true", "true"}, CodeForbidden},
		"admin header list":       {peer{0, true}, ours, []string{"false,true"}, CodeForbidden},
		"no requested-with":       {peer{0, true}, nil, yes, CodeMissingHeader},
		"another requested-with":  {peer{0, true}, []string{"XMLHttpRequest"}, yes, CodeMissingHeader},
		"requested-with repeated": {peer{0, true}, []string{requestedWith, "x"}, yes, CodeMissingHeader},
	} {
		h := Handler(m, testPrefix, NewAccess(c.UID, []uint32{listedUID}))
		for _, prefix := range []string{"", testPrefix} {
			for _, q := range changes(id) {
				q.path, q.with, q.admin = prefix+q.path, c.with, c.admin
				if w := q.send(h); w.Code != http.StatusForbidden || errorCode(w) != c.want {
					t.Errorf("%s: %s %s: %d %s", name, q.method, q.path, w.Code, w.Body)
				}
			}
		}
	}
	if v, _ := m.Server(id); v.State != Stopped || len(m.Servers()) != 1 {
		t.Fatal("something changed")
	}
	for _, uid := range []uint32{0, listedUID} {
		h := Handler(m, testPrefix, NewAccess(peer{uid, true}.UID, []uint32{listedUID}))
		q := request{method: "POST", path: testPrefix + "/api/servers/" + id + "/start", with: ours, admin: yes}
		if w := q.send(h); w.Code != http.StatusAccepted {
			t.Errorf("uid %d: %d %s", uid, w.Code, w.Body)
		}
		waitState(t, m, id, Running)
		m.Stop(id, true)
	}
}

func TestDevModeOnlyOpensThePortOf127001(t *testing.T) {
	m := startManager(t, t.TempDir(), newFake())
	a := NewAccess(peer{}.UID, nil)
	if a.AllowDev(0) == nil {
		t.Fatal("accepted as root")
	}
	if err := a.AllowDev(1000); err != nil {
		t.Fatal(err)
	}
	h := Handler(m, testPrefix, a)
	for _, c := range []struct {
		remote, host string
		want         int
	}{
		{"127.0.0.1:5", "127.0.0.1:18480", http.StatusNotFound}, // let through, unknown server
		{"127.0.0.1:5", "localhost:18480", http.StatusNotFound},
		{"127.0.0.1:5", "evil.example:18480", http.StatusForbidden}, // DNS rebinding
		{"192.0.2.1:5", "127.0.0.1:18480", http.StatusForbidden},
		{"@", "127.0.0.1:18480", http.StatusForbidden},
	} {
		q := request{method: "POST", path: "/api/servers/0123456789abcdef/start", with: ours, host: c.host, remote: c.remote}
		if w := q.send(h); w.Code != c.want {
			t.Errorf("%s to %s: %d, want %d", c.remote, c.host, w.Code, c.want)
		}
	}
}

func TestAPathOutOfTheServersIsNotFound(t *testing.T) {
	dir := t.TempDir()
	m := startManager(t, dir, newFake())
	h := Handler(m, testPrefix, NewAccess(peer{0, true}.UID, nil))
	for _, id := range []string{"..", "../..", "..%2f..", "%2e%2e", "%2e%2e%2f%2e%2e%2fetc", "servers.json", "0123456789abcdef"} {
		for _, prefix := range []string{"", testPrefix} {
			q := request{method: "DELETE", path: prefix + "/api/servers/" + id, with: ours, admin: yes}
			if w := q.send(h); w.Code != http.StatusNotFound && w.Code != http.StatusMethodNotAllowed {
				t.Errorf("%s: %d %s", q.path, w.Code, w.Body)
			}
		}
	}
	if _, err := os.Stat(dir + "/servers"); err != nil {
		t.Error(err)
	}
}

func TestABadBodyIsRefused(t *testing.T) {
	m := startManager(t, t.TempDir(), newFake())
	h := Handler(m, testPrefix, NewAccess(peer{0, true}.UID, nil))
	for _, body := range []string{"", "{", "[]", `{"nme":"x"}`, `{"name":"x"} {}`, `{"cpu":"1"}`, `{"memory_mb":1.5}`, `{"name":"` + strings.Repeat("x", maxBody) + `"}`} {
		q := request{method: "POST", path: "/api/servers", body: body, with: ours, admin: yes}
		if w := q.send(h); errorCode(w) != CodeBadRequest {
			t.Errorf("%.30q: %d %s", body, w.Code, w.Body)
		}
	}
}

func TestTheRuntimeGivesTheBoundsOfTheForm(t *testing.T) {
	m := startManager(t, t.TempDir(), newFake())
	w := request{method: "GET", path: "/api/runtime"}.send(Handler(m, testPrefix, NewAccess(peer{}.UID, nil)))
	want := `{"reachable":true,"canEdit":false,"canRead":false,"engine":{"version":"29","arch":"arm64","cpus":4,"memory_mb":4096},"disk_free_mb":10000,"diskMode":"watched"}`
	if got := strings.TrimSpace(w.Body.String()); got != want {
		t.Errorf("%s\nwant %s", got, want)
	}
}

func TestEveryCodeHasAStatusAndASentence(t *testing.T) {
	for c, m := range messages {
		if m.status < 400 || !strings.HasSuffix(m.text, ".") {
			t.Errorf("%s: %+v", c, m)
		}
	}
}

func TestTheConsoleSendsItsHistoryThenTheNewLines(t *testing.T) {
	m := startManager(t, t.TempDir(), newFake())
	id := newServer(t, m, 3979)
	start(t, m, id)
	s := httptest.NewServer(Handler(m, testPrefix, NewAccess(peer{0, true}.UID, nil)))
	defer s.Close()

	watch := func(last string) (*bufio.Scanner, func()) {
		req, _ := http.NewRequestWithContext(t.Context(), "GET", s.URL+testPrefix+"/api/servers/"+id+"/console", nil)
		req.Header.Set("Last-Event-ID", last)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		if ct := resp.Header.Get("Content-Type"); ct != "text/event-stream" {
			t.Fatal(ct)
		}
		return bufio.NewScanner(resp.Body), func() { resp.Body.Close() }
	}
	until := func(sc *bufio.Scanner, want string) (seen []string) {
		for sc.Scan() {
			seen = append(seen, sc.Text())
			if strings.Contains(sc.Text(), want) {
				return seen
			}
		}
		t.Fatalf("%q never came: %q", want, seen)
		return nil
	}
	sc, stop := watch("")
	until(sc, "event: reset")
	until(sc, "GSM: server ready")
	until(sc, `"state":"running"`)
	m.Command(t.Context(), id, "ping")
	seen := until(sc, "pong")
	last := strings.TrimPrefix(seen[len(seen)-3], "id: ")
	stop()

	m.Command(t.Context(), id, "ping")
	sc, stop = watch(last)
	defer stop()
	if seen := strings.Join(until(sc, "pong"), "\n"); strings.Contains(seen, "ready") || strings.Contains(seen, "reset") {
		t.Errorf("lines sent twice: %s", seen)
	}
}

func TestOnlyTheExactValueTrueMakesAnAdmin(t *testing.T) {
	a := NewAccess(peer{0, true}.UID, nil)
	admin := func(values ...string) bool {
		r := httptest.NewRequest("GET", "/", nil)
		r.Header[adminHeader] = values
		return a.canEdit(r)
	}
	if !admin("true") {
		t.Error("true refused")
	}
	for _, v := range []string{"", " ", "0", "1", "-1", "2", "n", "y", "no", "yes", "off", "on", "null", "nil", "none", "undefined", "NaN", "false", "False",
		"TRUE", "True", " true", "true ", "true\t", `"true"`, `"false"`, "[]", "{}", "[true]", "true,true", "false,true", "true;false", "truefalse", "tru\u0435"} {
		if admin(v) {
			t.Errorf("%q accepted", v)
		}
	}
	if admin() || admin("true", "true") || admin("true", "false") {
		t.Error("none or several headers accepted")
	}
}

func TestSecretsAreOnlyShownToThoseWhoMaySeeThem(t *testing.T) {
	f := newFake()
	m := startManager(t, t.TempDir(), f)
	id := create(t, m, CreateRequest{Variables: map[string]string{"SERVER_NAME": "variable-secret"}})
	waitState(t, m, id, Stopped)
	start(t, m, id)
	if err := m.Command(t.Context(), id, "rcon command-secret"); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		peer
		admin                     []string
		console, input, variables bool
	}{
		"port":                {peer{}, yes, false, false, false},
		"other local user":    {peer{1000, true}, yes, false, false, false},
		"window, not admin":   {peer{listedUID, true}, []string{"false"}, true, false, false},
		"window, no header":   {peer{listedUID, true}, nil, true, false, false},
		"window of an admin":  {peer{listedUID, true}, yes, true, true, true},
		"root, as FygoOS may": {peer{0, true}, yes, true, true, true},
	} {
		t.Run(name, func(t *testing.T) {
			s := httptest.NewServer(Handler(m, testPrefix, NewAccess(c.UID, []uint32{listedUID})))
			defer s.Close()
			get := func(path string) (int, string) { // what comes in half a second: the console never ends
				ctx, cancel := context.WithTimeout(t.Context(), 500*time.Millisecond)
				defer cancel()
				req, _ := http.NewRequestWithContext(ctx, "GET", s.URL+testPrefix+path, nil)
				req.Header[adminHeader] = c.admin
				resp, err := http.DefaultClient.Do(req)
				if err != nil {
					t.Fatal(err)
				}
				defer resp.Body.Close()
				b, _ := io.ReadAll(resp.Body)
				return resp.StatusCode, string(b)
			}
			code, console := get("/api/servers/" + id + "/console")
			if (code == http.StatusOK) != c.console || strings.Contains(console, "GSM: server ready") != c.console {
				t.Errorf("console: %d", code)
			}
			if strings.Contains(console, "command-secret") != c.input {
				t.Errorf("typed commands shown: %t", !c.input)
			}
			_, list := get("/api/servers")
			_, one := get("/api/servers/" + id)
			for what, body := range map[string]string{"list": list, "server": one} {
				if !strings.Contains(body, `"state":"running"`) || strings.Contains(body, "variable-secret") != c.variables {
					t.Errorf("%s: %s", what, body)
				}
			}
			if c.console && strings.Contains(console, "variable-secret") != c.variables {
				t.Errorf("state in the console: %s", console)
			}
		})
	}
}
