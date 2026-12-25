package gsm

import (
	"errors"
	"go/build"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"gameservermanager-fygoos/gsm/wire"
)

func TestThisSideKnowsNothingOfDockerNorOfTheCodeOfTheBroker(t *testing.T) {
	for _, dir := range []string{".", "wire", "jsonfile"} {
		p, err := build.ImportDir(dir, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, i := range p.Imports {
			if strings.HasSuffix(i, "/broker") || i == "os/exec" {
				t.Errorf("%s imports %s", dir, i)
			}
		}
	}
}

func console(t *testing.T, m *Manager, id string) *Console {
	t.Helper()
	s, err := m.get(id)
	if err != nil {
		t.Fatal(err)
	}
	return s.console
}

func TestAServerIsMadeStartedStoppedAndDeleted(t *testing.T) {
	f := newFake()
	m, _ := startManager(t, t.TempDir(), f)
	id := newServer(t, m)
	if r, _ := m.record(id); r.Owner != 1001 || r.Name != "Test" {
		t.Errorf("%+v", r)
	}
	wantCode(t, m.Command(t.Context(), id, "ping"), wire.CodeWrongState)
	start(t, m, id)
	wantCode(t, m.Delete(t.Context(), id), wire.CodeMustStop)
	if err := m.Command(t.Context(), id, "ping"); err != nil {
		t.Fatal(err)
	}
	c := console(t, m, id)
	waitFor(t, "pong", func() bool { return strings.Contains(texts(c), "stdout:pong") })
	if err := m.Command(t.Context(), id, " quit"); err != nil { // a stop, not a crash
		t.Fatal(err)
	}
	waitState(t, m, id, wire.Stopped)
	const want = "stdout:ready\ninput:ping\nstdout:pong\ninput: quit\napp:The server stopped (exit code 0).\n"
	waitFor(t, "the end in the console", func() bool { return texts(c) == want })
	if err := m.Delete(t.Context(), id); err != nil {
		t.Fatal(err)
	}
	if want := []string{"start", "remove", "stop", "remove", "delete-files"}; !reflect.DeepEqual(f.calls, want) {
		t.Errorf("verbs %q", f.calls)
	}
	if len(m.Servers()) != 0 || len(m.records) != 0 {
		t.Error("something is left")
	}
}

func TestAnotherRunFindsTheNamesTheConsoleAndTheStates(t *testing.T) {
	f, dir := newFake(), t.TempDir()
	m, stop := startManager(t, dir, f)
	id := newServer(t, m)
	start(t, m, id)
	waitFor(t, "ready kept", func() bool { r, _ := m.record(id); return r.Ready == "c" })
	stop()
	f.Input(t.Context(), id, "ping")
	f.mu.Lock()
	f.servers[id].out = f.servers[id].out[1:] // the log was cut since: "ready" is gone
	f.mu.Unlock()
	m, _ = startManager(t, dir, f)
	if v := waitState(t, m, id, wire.Running); v.Name != "Test" {
		t.Errorf("name %q", v.Name)
	}
	waitFor(t, "history", func() bool { return strings.Contains(texts(console(t, m, id)), "stdout:pong") })
	f.Input(t.Context(), id, "die")
	if v := waitState(t, m, id, wire.Crashed); *v.ExitCode != 3 {
		t.Errorf("exit code %d", *v.ExitCode)
	}
}

func TestAGameIsStartingUntilItSaysItIsReadyOrForTooLong(t *testing.T) {
	f := newFake()
	f.quiet = true
	m, _ := startManager(t, t.TempDir(), f)
	id := newServer(t, m)
	if err := m.Start(t.Context(), id); err != nil {
		t.Fatal(err)
	}
	waitState(t, m, id, wire.Starting)
	f.mu.Lock()
	long := time.Now().Add(-readyAfter)
	f.servers[id].Started = &long
	f.mu.Unlock()
	waitState(t, m, id, wire.Running)
}

func TestARestartIsAStopThenAStart(t *testing.T) {
	f := newFake()
	m, _ := startManager(t, t.TempDir(), f)
	id := newServer(t, m)
	wantCode(t, m.Restart(id), wire.CodeWrongState)
	start(t, m, id)
	if err := m.Restart(id); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "a new container", func() bool {
		v, _ := m.Server(id)
		m.mu.Lock()
		defer m.mu.Unlock()
		return m.servers[id].live.Container == "cc" && v.State == wire.Running
	})
}

func TestAServerWithoutANameIsStillShown(t *testing.T) {
	f := newFake()
	id := wire.NewID()
	f.Install(t.Context(), id, wire.Install{Template: "game"})
	m, _ := startManager(t, t.TempDir(), f)
	if v := waitState(t, m, id, wire.Stopped); v.Name != "Server "+id[:6] {
		t.Errorf("name %q", v.Name)
	}
}

func TestARefusedServerLeavesNothing(t *testing.T) {
	f, dir := newFake(), t.TempDir()
	f.refuse = wire.CodeOverMemory
	m, _ := startManager(t, dir, f)
	_, err := m.Create(t.Context(), User{}, CreateRequest{Name: "Test", Template: "game"})
	wantCode(t, err, wire.CodeOverMemory)
	if len(m.records) != 0 {
		t.Error("its name is left")
	}
}

func TestABadNewServerIsNotSentToTheBroker(t *testing.T) {
	f := newFake()
	m, _ := startManager(t, t.TempDir(), f)
	for name, c := range map[string]struct {
		want   wire.Code
		change func(*CreateRequest)
	}{
		"no name":            {CodeBadName, func(q *CreateRequest) { q.Name = "" }},
		"markup in the name": {CodeBadName, func(q *CreateRequest) { q.Name = "<b>x" }},
		"long name":          {CodeBadName, func(q *CreateRequest) { q.Name = strings.Repeat("x", 41) }},
		"unknown game":       {wire.CodeUnknownGame, func(q *CreateRequest) { q.Template = "../x" }},
		"shell":              {wire.CodeBadVariable, func(q *CreateRequest) { q.Variables = map[string]string{"SERVER_NAME": "$(id)"} }},
		"unknown variable":   {wire.CodeBadVariable, func(q *CreateRequest) { q.Variables = map[string]string{"LD_PRELOAD": "x"} }},
		"low port":           {wire.CodeBadPort, func(q *CreateRequest) { q.Ports = map[string]int{"SERVER_PORT": 80} }},
		"CPU zero":           {wire.CodeBadCPU, func(q *CreateRequest) { q.CPUs = new(0.0) }},
		"memory zero":        {wire.CodeBadMemory, func(q *CreateRequest) { q.MemoryMB = new(int64(0)) }},
		"disk zero":          {wire.CodeBadDisk, func(q *CreateRequest) { q.DiskMB = new(int64(0)) }},
	} {
		q := CreateRequest{Name: "Test", Template: "game"}
		c.change(&q)
		if _, err := m.Create(t.Context(), User{}, q); wire.CodeOf(err) != c.want {
			t.Errorf("%s: %v, want %s", name, err, c.want)
		}
	}
	if len(f.servers) != 0 {
		t.Error("something was made")
	}
}

func TestWithoutTheBrokerTheStatesAreUnknown(t *testing.T) {
	f := newFake()
	m, _ := startManager(t, t.TempDir(), f)
	id := newServer(t, m)
	f.mu.Lock()
	f.down = wire.Fail(CodeNoBroker, errors.New("connection refused"))
	f.mu.Unlock()
	waitState(t, m, id, wire.Unknown)
	f.mu.Lock()
	f.down = nil
	f.mu.Unlock()
	waitState(t, m, id, wire.Stopped)
}

func TestTheAuditLogIsBounded(t *testing.T) {
	dir := t.TempDir()
	a := NewAudit(dir)
	path := filepath.Join(dir, "audit.log")
	os.WriteFile(path, make([]byte, maxAudit-10), 0o600)
	a.Add(User{UID: 1001, Name: "val"}, "stop", "0123456789abcdef", wire.Fail(wire.CodeWrongState, errors.New("a cause")))
	b, _ := os.ReadFile(path)
	if s := string(b); !strings.HasSuffix(s, `"uid":1001,"user":"val","action":"stop","server":"0123456789abcdef","result":"wrong_state"}`+"\n") || len(b) > 300 {
		t.Errorf("%d bytes: %.300s", len(b), s)
	}
	if fi, err := os.Stat(path + ".1"); err != nil || fi.Size() != maxAudit-10 {
		t.Error("the full one is gone")
	}
}
