package gsm

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeEngine is a Docker in memory. Its game says it is ready, answers "ping",
// dies on "die" and stops on "quit".
type fakeEngine struct {
	mu         sync.Mutex
	down       error
	images     map[string]bool
	containers map[string]*fakeContainer
	removed    []string
	made       int
	pullErr    error
	installRC  int
	installing chan struct{} // when set, installs last until it is closed
	deaf       bool          // the game ignores its input
}

type fakeContainer struct {
	Container
	spec    Spec
	out     []Chunk
	changed chan struct{}
}

func newFake() *fakeEngine {
	return &fakeEngine{images: map[string]bool{}, containers: map[string]*fakeContainer{}}
}

func (f *fakeEngine) Info(context.Context) (EngineInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return EngineInfo{Version: "29", Arch: "arm64", CPUs: 4, MemoryMB: 4096}, f.down
}

func (f *fakeEngine) HasImage(_ context.Context, image string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.images[image], f.down
}

func (f *fakeEngine) Pull(_ context.Context, image string, progress func(done, total int64)) error {
	if f.pullErr != nil {
		return f.pullErr
	}
	progress(50, 100)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.images[image] = true
	return nil
}

func (f *fakeEngine) Create(_ context.Context, c Spec) (string, error) {
	if _, err := createBody(c); err != nil {
		return "", err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.made++
	id := fmt.Sprintf("%s-%d", c.Name, f.made)
	f.containers[id] = &fakeContainer{Container: Container{ID: id, Server: c.Server, Role: c.Role}, spec: c, changed: make(chan struct{})}
	return id, nil
}

func (c *fakeContainer) wake() { close(c.changed); c.changed = make(chan struct{}) }

func (c *fakeContainer) say(text string) {
	c.out = append(c.out, Chunk{Time: time.Now(), Data: []byte(text + "\n")})
	c.wake()
}

func (c *fakeContainer) exit(code int) { c.Running, c.ExitCode = false, code; c.wake() }

func (f *fakeEngine) Start(_ context.Context, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	c := f.containers[id]
	c.Running, c.StartedAt = true, time.Now()
	if c.Role == roleGame {
		c.say("GSM: server ready")
		return nil
	}
	c.say("unpacking")
	if f.installing == nil {
		c.exit(f.installRC)
		return nil
	}
	go func() {
		<-f.installing
		f.mu.Lock()
		defer f.mu.Unlock()
		if c.Running {
			c.exit(f.installRC)
		}
	}()
	return nil
}

func (f *fakeEngine) Stop(_ context.Context, id string, _ time.Duration) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	c := f.containers[id]
	if c == nil {
		return errNoContainer
	}
	c.exit(143)
	return nil
}

func (f *fakeEngine) Remove(_ context.Context, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if c := f.containers[id]; c != nil {
		c.exit(137)
		delete(f.containers, id)
		f.removed = append(f.removed, id)
	}
	return nil
}

func (f *fakeEngine) Inspect(_ context.Context, id string) (Container, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if c := f.containers[id]; c != nil {
		return c.Container, nil
	}
	return Container{}, errNoContainer
}

func (f *fakeEngine) List(context.Context) ([]Container, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var list []Container
	for _, c := range f.containers {
		list = append(list, c.Container)
	}
	return list, f.down
}

func (f *fakeEngine) Logs(ctx context.Context, id string, _ time.Time, each func(Chunk)) error {
	f.mu.Lock()
	c := f.containers[id]
	if c == nil {
		f.mu.Unlock()
		return errNoContainer
	}
	for sent := 0; ; {
		out, running, changed := slices.Clone(c.out[sent:]), c.Running, c.changed
		f.mu.Unlock()
		for _, ch := range out {
			each(ch)
		}
		sent += len(out)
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

func (f *fakeEngine) Wait(_ context.Context, id string) (int, error) {
	c, err := f.Inspect(context.Background(), id)
	return c.ExitCode, err
}

func (f *fakeEngine) Stats(context.Context, string) (float64, int64, error) {
	return 0.5, 100 << 20, nil
}

func (f *fakeEngine) Stdin(_ context.Context, id string, data []byte) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	c := f.containers[id]
	if c == nil || !c.Running {
		return errors.New("not running")
	}
	for line := range bytes.Lines(data) {
		switch strings.TrimSpace(string(line)) {
		case "ping":
			c.say("pong")
		case "die":
			c.exit(3)
			return nil
		case "quit":
			if !f.deaf {
				c.exit(0)
				return nil
			}
		}
	}
	return nil
}

func (f *fakeEngine) game(t *testing.T, server string) Container {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, c := range f.containers {
		if c.Server == server && c.Role == roleGame {
			return c.Container
		}
	}
	t.Fatal("no game container")
	return Container{}
}

func (f *fakeEngine) left() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.containers)
}

func startManager(t *testing.T, dir string, f *fakeEngine) *Manager {
	t.Helper()
	m, err := New(Options{DataDir: dir, Engine: f, GameUID: 64200, PortFree: func(PortBinding) bool { return true },
		DiskFree: func(string) (int64, bool) { return 10000, true }, Measure: 10 * time.Millisecond, Retry: 5 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Close)
	m.Run(t.Context())
	return m
}

func waitFor(t *testing.T, ok func() bool) {
	t.Helper()
	for range 1000 {
		if ok() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("waited too long")
}

func waitState(t *testing.T, m *Manager, id string, want State) (v ServerView) {
	t.Helper()
	for range 1000 {
		if v, _ = m.Server(id); v.State == want {
			return v
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("state %s, want %s (%+v)", v.State, want, v.Error)
	return v
}

func create(t *testing.T, m *Manager, q CreateRequest) string {
	t.Helper()
	q.Name, q.Template = "Test", "openttd"
	id, err := m.Create(t.Context(), q)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func newServer(t *testing.T, m *Manager, port int) string {
	t.Helper()
	id := create(t, m, CreateRequest{Ports: map[string]int{"SERVER_PORT": port}})
	waitState(t, m, id, Stopped)
	return id
}

func start(t *testing.T, m *Manager, id string) {
	t.Helper()
	if err := m.Start(t.Context(), id); err != nil {
		t.Fatal(err)
	}
	waitState(t, m, id, Running)
}

func wantCode(t *testing.T, err error, want Code) {
	t.Helper()
	if err == nil || codeOf(err) != want {
		t.Errorf("got %v, want %s", err, want)
	}
}

func texts(c *Console) string {
	h, _, stop, _ := c.Watch(0)
	defer stop()
	var b strings.Builder
	for _, l := range h {
		b.WriteString(l.Stream + ":" + l.Text + "\n")
	}
	return b.String()
}
