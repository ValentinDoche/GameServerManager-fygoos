package gsm

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"gameservermanager-fygoos/gsm/wire"
)

// fakeBroker is a broker in memory with one game. Its servers are installed at
// once, say they are ready, answer "ping" and die on "die".
type fakeBroker struct {
	mu      sync.Mutex
	down    error
	refuse  wire.Code // of the next installations
	servers map[string]*fakeServer
	calls   []string
	made    int
	quiet   bool // the game does not say it is ready
}

type fakeServer struct {
	wire.Server
	out     []wire.Chunk
	changed chan struct{}
}

func newFake() *fakeBroker { return &fakeBroker{servers: map[string]*fakeServer{}} }

func (s *fakeServer) wake() { close(s.changed); s.changed = make(chan struct{}) }

func (s *fakeServer) say(text string) {
	s.out = append(s.out, wire.Chunk{Time: time.Now(), Data: []byte(text + "\n")})
	s.wake()
	time.Sleep(time.Millisecond) // two lines never have the same time
}

func (s *fakeServer) end(p wire.Phase, code int) { s.Phase, s.ExitCode = p, &code; s.wake() }

func (f *fakeBroker) Runtime(context.Context) (wire.Runtime, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	free := int64(10000)
	return wire.Runtime{Version: "29", Arch: "arm64", CPUs: 4, MemoryMB: 4096, DiskFree: &free, DiskMode: "watched"}, f.down
}

func (f *fakeBroker) Games(context.Context) ([]wire.Game, error) {
	g := wire.Game{ID: "game", Name: "The game", Archs: []string{"arm64"}, Memory: wire.Limit{Min: 128, Default: 512}, Disk: wire.Limit{Min: 768, Default: 2048}, CPUs: 1,
		Variables: []wire.Variable{{Env: "SERVER_NAME", Default: "x", Pattern: "[A-Za-z0-9 -]{1,40}"}},
		Ports:     []wire.Port{{Env: "SERVER_PORT", Name: "Game", Protos: []string{"tcp"}, Default: 3979}}, Done: "^ready$"}
	g.Stop.Commands = []string{"save", "quit"}
	return []wire.Game{g}, g.Compile()
}

func (f *fakeBroker) Servers(context.Context) ([]wire.Server, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	list := []wire.Server{}
	for _, s := range f.servers {
		list = append(list, s.Server)
	}
	return list, f.down
}

func (f *fakeBroker) Install(_ context.Context, id string, q wire.Install) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.refuse != "" {
		return wire.Fail(f.refuse, nil)
	}
	f.servers[id] = &fakeServer{Server: wire.Server{ID: id, Install: q, Created: time.Now(), Phase: wire.Stopped, Installed: true}, changed: make(chan struct{})}
	return nil
}

func (f *fakeBroker) Do(_ context.Context, id, verb string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, verb)
	s := f.servers[id]
	if s == nil {
		return wire.Fail(wire.CodeNotFound, nil)
	}
	switch verb {
	case "start":
		if s.Phase == wire.Running {
			return wire.Fail(wire.CodeWrongState, nil)
		}
		f.made++
		now := time.Now()
		s.Phase, s.Container, s.Started, s.ExitCode, s.out = wire.Running, strings.Repeat("c", f.made), &now, nil, nil
		if !f.quiet {
			s.say("ready")
		}
	case "stop":
		s.end(wire.Stopped, 0)
	case "kill":
		s.end(wire.Stopped, 137)
	case "remove":
		if s.Phase == wire.Running {
			return wire.Fail(wire.CodeMustStop, nil)
		}
	case "delete-files":
		delete(f.servers, id)
	}
	return nil
}

func (f *fakeBroker) Input(_ context.Context, id, line string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	switch line {
	case "ping":
		f.servers[id].say("pong")
	case "die":
		f.servers[id].end(wire.Crashed, 3)
	}
	return nil
}

func (f *fakeBroker) Logs(ctx context.Context, id string, _ time.Time, each func(string, wire.Chunk) bool) error {
	f.mu.Lock()
	s := f.servers[id]
	if s == nil {
		f.mu.Unlock()
		return errors.New("no such server")
	}
	container := s.Container
	for sent := 0; ; {
		out, running, changed := append([]wire.Chunk{}, s.out...), s.Phase == wire.Running, s.changed
		f.mu.Unlock()
		for ; sent < len(out); sent++ {
			if !each(container, out[sent]) {
				return nil
			}
		}
		if !running {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-changed:
		}
		f.mu.Lock()
	}
}

func startManager(t *testing.T, dir string, f *fakeBroker) (m *Manager, stop func()) {
	t.Helper()
	m, err := NewManager(f, dir)
	if err != nil {
		t.Fatal(err)
	}
	m.poll = 10 * time.Millisecond
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { m.Run(ctx); close(done) }()
	stop = sync.OnceFunc(func() { cancel(); <-done; m.Close() })
	t.Cleanup(stop)
	waitFor(t, "the first answer", func() bool { m.mu.Lock(); defer m.mu.Unlock(); return m.down == nil })
	return m, stop
}

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for range 1000 {
		if ok() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("waited too long: %s", what)
}

func waitState(t *testing.T, m *Manager, id string, want wire.Phase) (v ServerView) {
	t.Helper()
	waitFor(t, string(want), func() bool { v, _ = m.Server(id); return v.State == want })
	return v
}

func newServer(t *testing.T, m *Manager) string {
	t.Helper()
	id, err := m.Create(t.Context(), User{UID: 1001}, CreateRequest{Name: "Test", Template: "game"})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func start(t *testing.T, m *Manager, id string) {
	t.Helper()
	if err := m.Start(t.Context(), id); err != nil {
		t.Fatal(err)
	}
	waitState(t, m, id, wire.Running)
}

func wantCode(t *testing.T, err error, want wire.Code) {
	t.Helper()
	if err == nil || wire.CodeOf(err) != want {
		t.Errorf("got %v, want %s", err, want)
	}
}

func texts(c *Console) string {
	h, _, stop, _ := c.Watch(0, true)
	defer stop()
	var b strings.Builder
	for _, l := range h {
		b.WriteString(l.Stream + ":" + l.Text + "\n")
	}
	return b.String()
}
