package broker

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"gameservermanager-fygoos/gsm/wire"
)

func send(h http.Handler, method, path, body string) (int, wire.Code) {
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(method, path, strings.NewReader(body)))
	var e struct{ Code wire.Code }
	json.Unmarshal(w.Body.Bytes(), &e)
	return w.Code, e.Code
}

const goodInstall = `{"template":"openttd","variables":{"SERVER_NAME":"x","MAX_PLAYERS":"5"},"ports":{"SERVER_PORT":4000},"cpu":1,"memory_mb":512,"disk_mb":1000}`

func TestAVerbWithAnythingMoreThanItsParametersIsRefused(t *testing.T) {
	f := newFake()
	b, _ := startBroker(t, options(t.TempDir(), f, &fakeMeter{}))
	h := b.Handler()
	const at = "/v1/servers/" + testID
	for _, field := range []string{"image", "images", "script", "install", "startup", "cmd", "entrypoint", "path", "folder", "mounts", "binds", "volumes", "network",
		"privileged", "cap_add", "devices", "user", "uid", "HostConfig", "labels", "id"} {
		body := strings.Replace(goodInstall, "{", `{"`+field+`":"x",`, 1)
		if status, code := send(h, "PUT", at, body); status != 400 || code != wire.CodeBadRequest {
			t.Errorf("%s: %d %s", field, status, code)
		}
	}
	for _, q := range [][3]string{
		{"PUT", at, ""}, {"PUT", at, "[]"}, {"PUT", at, goodInstall + "{}"}, {"PUT", at + "?image=x", goodInstall},
		{"PUT", at, `{"template":"` + strings.Repeat("x", wire.MaxBody) + `"}`},
		{"POST", at + "/start", `{"image":"x"}`}, {"POST", at + "/start?force=1", ""}, {"POST", at + "/delete-files", `{"path":"/"}`},
		{"POST", at + "/input", `{"line":"x","id":"y"}`}, {"GET", at + "/logs?since=yesterday", ""}, {"GET", at + "/logs?tail=5", ""},
		{"PUT", "/v1/servers/0123456789ABCDEF", goodInstall}, {"POST", "/v1/servers/%2e%2e/remove", ""}, {"POST", "/v1/servers/..%2f..%2fetc/delete-files", ""},
	} {
		if status, code := send(h, q[0], q[1], q[2]); status != 400 || code != wire.CodeBadRequest {
			t.Errorf("%s %s %.40s: %d %s", q[0], q[1], q[2], status, code)
		}
	}
	for _, q := range [][2]string{{"POST", at + "/exec"}, {"POST", at + "/restart"}, {"DELETE", at}, {"GET", "/containers/json"}, {"POST", "/v1/containers/create"}} {
		if status, _ := send(h, q[0], q[1], ""); status != 404 && status != 405 {
			t.Errorf("%s %s: %d", q[0], q[1], status)
		}
	}
	if len(b.Servers(t.Context())) != 0 || f.made != 0 {
		t.Fatal("something was made")
	}
	if status, code := send(h, "PUT", at, goodInstall); status != 204 {
		t.Errorf("good: %d %s", status, code)
	}
}

type conn struct {
	net.Conn
	uid    uint32
	err    error
	closed bool
}

func (c *conn) Close() error { c.closed = true; return nil }

type queue struct {
	net.Listener
	list []*conn
}

func (q *queue) Accept() (net.Conn, error) {
	if len(q.list) == 0 {
		return nil, net.ErrClosed
	}
	c := q.list[0]
	q.list = q.list[1:]
	return c, nil
}

func TestOnlyTheWebServerAndRootGetAConnection(t *testing.T) {
	list := []*conn{{uid: 1000}, {uid: 0, err: errors.New("unknown")}, {uid: 64200}, {uid: 990}, {uid: 0}}
	p := &peers{Listener: &queue{list: list}, uid: func(c net.Conn) (uint32, error) { return c.(*conn).uid, c.(*conn).err }, allowed: []uint32{0, 990}, said: map[uint32]bool{}}
	for _, want := range list[3:] {
		if c, err := p.Accept(); err != nil || c != net.Conn(want) || want.closed {
			t.Errorf("%+v, %v", c, err)
		}
	}
	if _, err := p.Accept(); err == nil {
		t.Error("another one got in")
	}
	for _, c := range list[:3] {
		if !c.closed {
			t.Errorf("%+v was not closed", c)
		}
	}
}

func FuzzInstallRequest(f *testing.F) {
	games, err := Templates()
	if err != nil {
		f.Fatal(err)
	}
	host := wire.Runtime{Arch: "amd64", CPUs: 4, MemoryMB: 4096}
	f.Add([]byte(goodInstall))
	f.Add([]byte(`{"template":"openttd","cpu":1e309}`))
	f.Fuzz(func(t *testing.T, b []byte) {
		var q wire.Install
		if wire.Decode(bytes.NewReader(b), &q) != nil || games[0].Check(q, host) != nil {
			return
		}
		// What passes is a container that createBody accepts, within the limits.
		if q.CPUs > 4 || q.MemoryMB > 4096 || q.DiskMB < 768 || len(q.Ports) != 1 || len(q.Variables) != 2 {
			t.Errorf("%+v", q)
		}
		for _, v := range q.Variables {
			if strings.ContainsAny(v, "$`\"\\\n;|&") {
				t.Errorf("value %q", v)
			}
		}
		if _, err := createBody(Spec{Folder: t.TempDir(), UID: 1, GID: 1, Network: testNet, CPUs: q.CPUs, MemoryMB: q.MemoryMB}); err != nil {
			t.Error(err)
		}
	})
}

func TestTheSameRefusalOverAndOverDoesNotFillTheLog(t *testing.T) {
	b, _ := startBroker(t, options(t.TempDir(), newFake(), &fakeMeter{}))
	h := b.Handler()
	var out bytes.Buffer
	log.SetOutput(&out)
	defer log.SetOutput(os.Stderr)
	for i := range 2000 {
		send(h, "POST", fmt.Sprintf("/v1/servers/%016x/start", i), "")
		send(h, "GET", fmt.Sprintf("/v1/servers/%016x/logs?since=%d", i, i), "")
		send(h, "PUT", fmt.Sprintf("/v1/servers/%016x", i), "{")
	}
	if n := strings.Count(out.String(), "\n"); n == 0 || n > 20 {
		t.Errorf("%d lines", n)
	}
}
