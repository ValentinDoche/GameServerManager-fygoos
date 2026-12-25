package broker

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"gameservermanager-fygoos/gsm/wire"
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
	installing chan struct{}     // when set, installs last until it is closed
	deaf       bool              // the game ignores its input
	networks   map[string]string // server by id
	stops      []time.Duration
	onCreate   func()
	noStats    bool // Stats never answers
}

type fakeContainer struct {
	Container
	spec    Spec
	out     []wire.Chunk
	changed chan struct{}
}

func newFake() *fakeEngine {
	return &fakeEngine{images: map[string]bool{}, containers: map[string]*fakeContainer{}, networks: map[string]string{}}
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
	if f.onCreate != nil {
		f.onCreate()
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.made++
	id := fmt.Sprintf("%s-%d", c.Name, f.made)
	f.containers[id] = &fakeContainer{Container: Container{ID: id, Server: c.Server, Template: c.Template, Role: c.Role}, spec: c, changed: make(chan struct{})}
	return id, nil
}

func (c *fakeContainer) wake() { close(c.changed); c.changed = make(chan struct{}) }

func (c *fakeContainer) say(text string) {
	c.out = append(c.out, wire.Chunk{Time: time.Now(), Data: []byte(text + "\n")})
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

func (f *fakeEngine) Stop(_ context.Context, id string, grace time.Duration) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	c := f.containers[id]
	if c == nil {
		return errNoContainer
	}
	f.stops = append(f.stops, grace)
	if c.Running {
		c.exit(143)
	}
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

func (f *fakeEngine) Logs(ctx context.Context, id string, _ time.Time, each func(wire.Chunk)) error {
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

func (f *fakeEngine) Wait(ctx context.Context, id string) (int, error) {
	err := f.Logs(ctx, id, time.Time{}, func(wire.Chunk) {})
	c, ierr := f.Inspect(ctx, id)
	return c.ExitCode, errors.Join(err, ierr)
}

func (f *fakeEngine) Network(_ context.Context, server string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for id, s := range f.networks {
		if s == server {
			return id, nil
		}
	}
	id := fmt.Sprintf("%064x", len(f.networks)+1)
	f.networks[id] = server
	return id, nil
}

func (f *fakeEngine) Networks(context.Context) (names []string, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, s := range f.networks {
		names = append(names, "gsm-"+s)
	}
	return names, f.down
}

func (f *fakeEngine) RemoveNetworks(_ context.Context, server string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for id, s := range f.networks {
		if server == "" || s == server {
			delete(f.networks, id)
		}
	}
	return nil
}

func (f *fakeEngine) Stats(ctx context.Context, _ string) (float64, int64, error) {
	if f.noStats {
		<-ctx.Done()
		return 0, 0, ctx.Err()
	}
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

// fakeMeter says what the test wants.
type fakeMeter struct {
	mu   sync.Mutex
	used map[string]int64 // MB
	err  error
	hold chan struct{} // when set, a measure lasts until it is closed
}

func (m *fakeMeter) Mode() string              { return "watched" }
func (m *fakeMeter) Limit(string, int64) error { return nil }

func (m *fakeMeter) Used(ctx context.Context, id string) (int64, error) {
	m.mu.Lock()
	hold, n, err := m.hold, m.used[id]<<20, m.err
	m.mu.Unlock()
	if hold != nil {
		select {
		case <-hold:
		case <-ctx.Done():
			return 0, ctx.Err()
		}
	}
	return n, err
}

func (m *fakeMeter) set(id string, mb int64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.used == nil {
		m.used = map[string]int64{}
	}
	m.used[id] = mb
}

const testID = "0123456789abcdef"

func options(dir string, f *fakeEngine, m *fakeMeter) Options {
	return Options{Servers: filepath.Join(dir, "servers"), State: filepath.Join(dir, "state"), GameUID: 64200, GameGID: 64200, Engine: f,
		Meter: func(*Folders) Meter { return m }, PortFree: func(PortBinding) bool { return true },
		DiskFree: func(string) (int64, bool) { return 10000, true }, Tick: 10 * time.Millisecond}
}

// start runs a broker. stop, called at the end anyway, closes it.
func startBroker(t *testing.T, opt Options) (b *Broker, stop func()) {
	t.Helper()
	b, err := New(opt)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { b.Run(ctx); close(done) }()
	stop = sync.OnceFunc(func() { cancel(); <-done; b.Close() })
	t.Cleanup(stop)
	return b, stop
}

func request(port int) wire.Install {
	return wire.Install{Template: "openttd", Variables: map[string]string{"SERVER_NAME": "Test", "MAX_PLAYERS": "5"},
		Ports: map[string]int{"SERVER_PORT": port}, CPUs: 1, MemoryMB: 512, DiskMB: 1000}
}

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for range 2000 {
		if ok() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("waited too long: %s", what)
}

func state(t *testing.T, b *Broker, id string) wire.Server {
	t.Helper()
	for _, s := range b.Servers(t.Context()) {
		if s.ID == id {
			return s
		}
	}
	return wire.Server{}
}

func waitPhase(t *testing.T, b *Broker, id string, want wire.Phase) (s wire.Server) {
	t.Helper()
	waitFor(t, string(want), func() bool { s = state(t, b, id); return s.Phase == want })
	return s
}

// installed returns a server ready to start.
func installed(t *testing.T, b *Broker, port int) string {
	t.Helper()
	id := wire.NewID()
	ok(t, b.Install(t.Context(), id, request(port)))
	waitPhase(t, b, id, wire.Stopped)
	return id
}

func running(t *testing.T, b *Broker, port int) string {
	t.Helper()
	id := installed(t, b, port)
	ok(t, b.Start(t.Context(), id))
	waitPhase(t, b, id, wire.Running)
	return id
}

func ok(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func wantCode(t *testing.T, err error, want wire.Code) {
	t.Helper()
	if err == nil || wire.CodeOf(err) != want {
		t.Errorf("got %v, want %s", err, want)
	}
}

// twoMeters gives one server a meter of its own.
type twoMeters struct {
	*fakeMeter
	fast *fakeMeter
	id   atomic.Pointer[string]
}

func (m *twoMeters) Used(ctx context.Context, id string) (int64, error) {
	if only := m.id.Load(); only != nil && *only == id {
		return m.fast.Used(ctx, id)
	}
	return m.fakeMeter.Used(ctx, id)
}
