package gsm

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"gameservermanager-fygoos/gsm/wire"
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
	header             map[string][]string
	host, remote       string
}

func (q request) send(h http.Handler) *httptest.ResponseRecorder {
	r := httptest.NewRequest(q.method, q.path, strings.NewReader(q.body))
	r.Header["X-Requested-With"], r.Header[adminHeader] = q.with, q.admin
	for k, v := range q.header {
		r.Header[k] = v
	}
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

func testHandler(t *testing.T, m *Manager, a *Access) http.Handler {
	return Handler(m, testPrefix, a, NewAudit(t.TempDir()))
}

func errorCode(w *httptest.ResponseRecorder) wire.Code {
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
		{method: "POST", path: "/api/servers", body: `{"name":"x","template":"game","ports":{"SERVER_PORT":5000}}`},
		{method: "POST", path: "/api/servers/" + id + "/start"},
		{method: "POST", path: "/api/servers/" + id + "/stop"},
		{method: "POST", path: "/api/servers/" + id + "/restart"},
		{method: "POST", path: "/api/servers/" + id + "/kill"},
		{method: "POST", path: "/api/servers/" + id + "/command", body: `{"command":"ping"}`},
		{method: "DELETE", path: "/api/servers/" + id},
	}
}

func TestOnlyAnAdminInTheFygoOSWindowMayChangeAnything(t *testing.T) {
	m, _ := startManager(t, t.TempDir(), newFake())
	id := newServer(t, m)
	for name, c := range map[string]struct {
		peer
		with, admin []string
		want        wire.Code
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
		h := testHandler(t, m, NewAccess(c.UID, []uint32{listedUID}))
		for _, prefix := range []string{"", testPrefix} {
			for _, q := range changes(id) {
				q.path, q.with, q.admin = prefix+q.path, c.with, c.admin
				if w := q.send(h); w.Code != http.StatusForbidden || errorCode(w) != c.want {
					t.Errorf("%s: %s %s: %d %s", name, q.method, q.path, w.Code, w.Body)
				}
			}
		}
	}
	if v, _ := m.Server(id); v.State != wire.Stopped || len(m.Servers()) != 1 {
		t.Fatal("something changed")
	}
	for _, uid := range []uint32{0, listedUID} {
		h := testHandler(t, m, NewAccess(peer{uid, true}.UID, []uint32{listedUID}))
		q := request{method: "POST", path: testPrefix + "/api/servers/" + id + "/start", with: ours, admin: yes}
		if w := q.send(h); w.Code != http.StatusAccepted {
			t.Errorf("uid %d: %d %s", uid, w.Code, w.Body)
		}
		waitState(t, m, id, wire.Running)
		m.Stop(t.Context(), id)
	}
}

func TestDevModeOnlyOpensThePortOf127001(t *testing.T) {
	m, _ := startManager(t, t.TempDir(), newFake())
	a := NewAccess(peer{}.UID, nil)
	if a.AllowDev(0) == nil {
		t.Fatal("accepted as root")
	}
	if err := a.AllowDev(1000); err != nil {
		t.Fatal(err)
	}
	h := testHandler(t, m, a)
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
	f := newFake()
	m, _ := startManager(t, t.TempDir(), f)
	h := testHandler(t, m, NewAccess(peer{0, true}.UID, nil))
	for _, id := range []string{"..", "../..", "..%2f..", "%2e%2e", "%2e%2e%2f%2e%2e%2fetc", "names.json", "0123456789abcdef"} {
		for _, prefix := range []string{"", testPrefix} {
			q := request{method: "DELETE", path: prefix + "/api/servers/" + id, with: ours, admin: yes}
			if w := q.send(h); w.Code != http.StatusNotFound && w.Code != http.StatusMethodNotAllowed {
				t.Errorf("%s: %d %s", q.path, w.Code, w.Body)
			}
		}
	}
	if len(f.calls) != 0 {
		t.Errorf("sent to the broker: %q", f.calls)
	}
}

func TestTheSameErrorOverAndOverDoesNotFillTheLog(t *testing.T) {
	m, _ := startManager(t, t.TempDir(), newFake())
	h := testHandler(t, m, NewAccess(peer{1000, true}.UID, nil)) // any local user
	var out bytes.Buffer
	log.SetOutput(&out)
	defer log.SetOutput(os.Stderr)
	for i := range 2000 {
		q := request{method: "POST", path: fmt.Sprintf("/api/servers/%016x/start", i), with: ours, admin: yes,
			header: map[string][]string{"Origin": {fmt.Sprintf("http://%d.example", i)}}}
		if w := q.send(h); w.Code != http.StatusForbidden {
			t.Fatal(w.Code, w.Body)
		}
	}
	if n := strings.Count(out.String(), "\n"); n == 0 || n > 10 {
		t.Errorf("%d lines", n)
	}
}

func TestAChangeFromAnotherSiteIsRefused(t *testing.T) {
	m, _ := startManager(t, t.TempDir(), newFake())
	h := testHandler(t, m, NewAccess(peer{0, true}.UID, nil))
	for _, c := range []struct {
		host         string
		origin, site []string
		ok           bool
	}{
		{"192.0.2.9", nil, nil, true},
		{"192.0.2.9", []string{"http://192.0.2.9:5666"}, nil, true}, // what FygoOS sends
		{"nas.example:5667", []string{"https://nas.example:5667"}, []string{"same-origin"}, true},
		{"[2001:db8::1]", []string{"http://[2001:db8::1]:5666"}, nil, true},
		{"nas.example:5667", []string{"https://nas.example:8080"}, nil, false},
		{"192.0.2.9", []string{"https://evil.example"}, nil, false},
		{"192.0.2.9", []string{"http://192.0.2.9.evil.example"}, nil, false},
		{"192.0.2.9", []string{"null"}, nil, false},
		{"192.0.2.9", []string{""}, nil, false},
		{"192.0.2.9", []string{"http://192.0.2.9", "http://192.0.2.9"}, nil, false},
		{"192.0.2.9", nil, []string{"cross-site"}, false},
		{"192.0.2.9", nil, []string{"same-site"}, false},
		{"192.0.2.9", nil, []string{"none"}, false},
	} {
		q := request{method: "POST", path: "/api/servers/0123456789abcdef/start", with: ours, admin: yes, host: c.host, header: map[string][]string{}}
		if c.origin != nil {
			q.header["Origin"] = c.origin
		}
		if c.site != nil {
			q.header["Sec-Fetch-Site"] = c.site
		}
		want := CodeBadOrigin
		if c.ok {
			want = wire.CodeNotFound
		}
		if w := q.send(h); errorCode(w) != want {
			t.Errorf("%s from %q %q: %s", c.host, c.origin, c.site, w.Body)
		}
	}
}

func TestAnActionIsWrittenWithItsAuthorButNotTheTypedCommand(t *testing.T) {
	m, _ := startManager(t, t.TempDir(), newFake())
	id := newServer(t, m)
	start(t, m, id)
	dir := t.TempDir()
	h := Handler(m, testPrefix, NewAccess(peer{0, true}.UID, nil), NewAudit(dir))
	q := request{method: "POST", path: "/api/servers/" + id + "/command", body: `{"command":"login secret"}`, with: ours, admin: yes,
		header: map[string][]string{"X-Trim-Userid": {"1000"}, "X-Trim-Username": {"val\x1b[2J\n"}}}
	q.send(h)
	b, _ := os.ReadFile(dir + "/audit.log")
	if s := string(b); !strings.Contains(s, `"uid":1000,"user":"val","action":"command","server":"`+id+`","result":"ok"`) || strings.Contains(s, "secret") {
		t.Error(s)
	}
}

func TestABadBodyIsRefused(t *testing.T) {
	m, _ := startManager(t, t.TempDir(), newFake())
	h := testHandler(t, m, NewAccess(peer{0, true}.UID, nil))
	for _, body := range []string{"", "{", "[]", `{"nme":"x"}`, `{"name":"x"} {}`, `{"cpu":"1"}`, `{"memory_mb":1.5}`, `{"name":"` + strings.Repeat("x", wire.MaxBody) + `"}`} {
		q := request{method: "POST", path: "/api/servers", body: body, with: ours, admin: yes}
		if w := q.send(h); errorCode(w) != wire.CodeBadRequest {
			t.Errorf("%.30q: %d %s", body, w.Code, w.Body)
		}
	}
}

func TestTheRuntimeGivesTheBoundsOfTheForm(t *testing.T) {
	m, _ := startManager(t, t.TempDir(), newFake())
	w := request{method: "GET", path: "/api/runtime", admin: yes}.send(testHandler(t, m, NewAccess(peer{0, true}.UID, nil)))
	want := `{"reachable":true,"canEdit":true,"canRead":true,"engine":{"version":"29","arch":"arm64","cpus":4,"memory_mb":4096},"disk_free_mb":10000,"diskMode":"watched"}`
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
	m, _ := startManager(t, t.TempDir(), newFake())
	id := newServer(t, m)
	start(t, m, id)
	s := httptest.NewServer(testHandler(t, m, NewAccess(peer{0, true}.UID, nil)))
	defer s.Close()

	watch := func(last string) (*bufio.Scanner, func()) {
		req, _ := http.NewRequestWithContext(t.Context(), "GET", s.URL+testPrefix+"/api/servers/"+id+"/console", nil)
		req.Header.Set("Last-Event-ID", last)
		req.Header.Set(adminHeader, "true")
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
	until(sc, `"text":"ready"`)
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
		u, ok := a.who(r)
		return ok && a.may(u, RightAdmin, nil)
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

func TestOnlyAnAdminInTheWindowSeesAnything(t *testing.T) {
	f := newFake()
	m, _ := startManager(t, t.TempDir(), f)
	id := newServer(t, m)
	start(t, m, id)
	for name, c := range map[string]struct {
		peer
		admin []string
		ok    bool
	}{
		"port":               {peer{}, yes, false},
		"other local user":   {peer{1000, true}, yes, false},
		"window, not admin":  {peer{listedUID, true}, []string{"false"}, false},
		"window, no header":  {peer{listedUID, true}, nil, false},
		"window of an admin": {peer{0, true}, yes, true},
	} {
		h := testHandler(t, m, NewAccess(c.UID, []uint32{listedUID}))
		for _, path := range []string{"/api/templates", "/api/servers", "/api/servers/" + id, "/api/servers/0123456789abcdef", "/api/servers/" + id + "/console"} {
			if c.ok && strings.HasSuffix(path, "console") {
				continue // it never ends
			}
			w := request{method: "GET", path: path, admin: c.admin}.send(h)
			if refused := errorCode(w) == CodeForbidden; refused == c.ok {
				t.Errorf("%s, %s: %d %s", name, path, w.Code, w.Body)
			}
		}
		w := request{method: "GET", path: "/api/runtime", admin: c.admin}.send(h)
		if got := w.Body.String(); strings.Contains(got, `"canEdit":true`) != c.ok || strings.Contains(got, "engine") != c.ok {
			t.Errorf("%s, runtime: %s", name, got)
		}
	}
}
