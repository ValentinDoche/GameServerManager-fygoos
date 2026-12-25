package gsm

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"gameservermanager-fygoos/gsm/jsonfile"
	"gameservermanager-fygoos/gsm/wire"
)

const (
	pollEvery = time.Second
	// readyAfter is when a game counts as ready even if its log, cut since then,
	// does not say so any more.
	readyAfter     = 10 * time.Minute
	restartTimeout = 3 * time.Minute
)

// server is what the broker last said of a server, with its name and console.
type server struct {
	Record
	live       wire.Server
	console    *Console
	following  string // container whose log is or was read
	restarting bool
}

// Manager follows the servers of the broker. Nothing here is needed to keep them
// running: it finds everything again at its next start.
type Manager struct {
	broker Broker
	path   string
	poll   time.Duration
	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup

	refreshing sync.Mutex // so that an older answer never replaces a newer one

	mu      sync.Mutex
	records map[string]Record
	servers map[string]*server
	games   []wire.Game
	down    error // why the broker does not answer
}

func NewManager(b Broker, dir string) (*Manager, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	m := &Manager{broker: b, path: filepath.Join(dir, "names.json"), poll: pollEvery, records: map[string]Record{}, servers: map[string]*server{},
		down: errors.New("not asked yet")}
	if err := jsonfile.Load(m.path, &m.records); err != nil {
		return nil, err
	}
	for id := range m.records {
		if !wire.ValidID(id) {
			return nil, fmt.Errorf("%s: bad id %q", m.path, id)
		}
	}
	m.ctx, m.cancel = context.WithCancel(context.Background())
	return m, nil
}

// Run follows the broker until ctx is done.
func (m *Manager) Run(ctx context.Context) {
	said := false
	for {
		err := m.refresh(ctx)
		if err != nil && !said && ctx.Err() == nil {
			log.Printf("broker: %v (retrying)", err)
		}
		said = err != nil
		select {
		case <-ctx.Done():
			return
		case <-time.After(m.poll):
		}
	}
}

// Close stops following. The game servers keep running.
func (m *Manager) Close() {
	m.cancel()
	m.wg.Wait()
}

// refresh asks the broker for the servers, and reads the log of each new
// container.
func (m *Manager) refresh(ctx context.Context) error {
	m.refreshing.Lock()
	defer m.refreshing.Unlock()
	list, err := m.broker.Servers(ctx)
	m.mu.Lock()
	games := m.games
	m.mu.Unlock()
	if err == nil && games == nil {
		games, err = m.broker.Games(ctx)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if ctx.Err() != nil {
		return ctx.Err() // the caller left: that says nothing of the broker
	}
	if m.down = err; err != nil {
		return err
	}
	m.games = games
	now := map[string]*server{}
	for _, live := range list {
		s := m.servers[live.ID]
		if s == nil {
			s = &server{console: NewConsole()}
			var named bool
			if s.Record, named = m.records[live.ID]; !named {
				s.Record = Record{ID: live.ID, Name: "Server " + live.ID[:min(6, len(live.ID))], Owner: unknownUID}
			}
		}
		s.live = live
		now[live.ID] = s
		if live.Container != "" && live.Container != s.following && m.ctx.Err() == nil {
			s.following = live.Container
			m.wg.Go(func() { m.follow(s, live.Container) })
		}
	}
	m.servers = now
	return nil
}

// look refreshes at once. A failure shows in the state, and Run asks again.
func (m *Manager) look(ctx context.Context) { m.refresh(ctx) } //nolint:errcheck

// saveRecord must be called with the lock.
func (m *Manager) saveRecord(r Record) error {
	before, had := m.records[r.ID]
	m.records[r.ID] = r
	err := jsonfile.Save(m.path, m.records)
	if err != nil {
		delete(m.records, r.ID)
		if had {
			m.records[r.ID] = before
		}
	}
	return err
}

func (m *Manager) forget(id string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.records, id)
	if err := jsonfile.Save(m.path, m.records); err != nil {
		log.Printf("forgetting server %s: %v", id, err)
	}
}

func (m *Manager) game(id string) *wire.Game {
	for i := range m.games {
		if m.games[i].ID == id {
			return &m.games[i]
		}
	}
	return nil
}

// follow reads the log of a container into the console until it has stopped, and
// comes back if the connection ends first.
func (m *Manager) follow(s *server, container string) {
	var last time.Time
	for failures := 0; ; {
		since := last
		err := m.broker.Logs(m.ctx, s.ID, since, func(from string, c wire.Chunk) bool {
			if from != container {
				return false
			}
			if !since.IsZero() && !c.Time.After(since) {
				return true // already seen
			}
			last = c.Time
			for _, line := range s.console.Write(c) {
				m.ready(s, container, line)
			}
			return true
		})
		if err == nil {
			failures = 0
		} else if failures++; failures == 1 && m.ctx.Err() == nil {
			log.Printf("server %s: log: %v", s.ID, err)
		}
		m.look(m.ctx)
		m.mu.Lock()
		live, down := s.live, m.down
		gone := m.servers[s.ID] != s || live.Container != container
		m.mu.Unlock()
		if gone || m.ctx.Err() != nil {
			return
		}
		switch live.Phase {
		case wire.Stopped, wire.Crashed, wire.DiskFull, wire.Failed:
			if (err == nil || failures > 5) && down == nil {
				s.console.Flush()
				s.console.Say("app", ending(live))
				return
			}
		}
		select {
		case <-m.ctx.Done():
			return
		case <-time.After(m.poll):
		}
	}
}

func ending(s wire.Server) string {
	switch {
	case s.Phase == wire.Failed:
		return messages[s.Failure].text
	case s.Phase == wire.DiskFull:
		return fmt.Sprintf("The server was stopped: it uses %d MB, over its limit of %d MB, or its folder cannot be measured.", s.Usage.DiskMB, s.DiskMB)
	case s.ExitCode == nil:
		return "Installed. The server can be started."
	}
	what := "The server stopped"
	if s.Phase == wire.Crashed {
		what = "The server stopped by itself"
	}
	if s.OutOfMemory {
		what += ", out of memory"
	}
	return fmt.Sprintf("%s (exit code %d).", what, *s.ExitCode)
}

func (m *Manager) ready(s *server, container, line string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	g := m.game(s.live.Template)
	if g == nil || s.Ready == container || !g.Ready(line) {
		return
	}
	s.Ready = container
	if _, named := m.records[s.ID]; !named {
		return
	}
	if err := m.saveRecord(s.Record); err != nil {
		log.Printf("server %s: %v", s.ID, err)
	}
}

// CreateRequest is a new server. What is left out takes the default.
type CreateRequest struct {
	Name      string            `json:"name"`
	Template  string            `json:"template"`
	Variables map[string]string `json:"variables"`
	Ports     map[string]int    `json:"ports"`
	CPUs      *float64          `json:"cpu"`
	MemoryMB  *int64            `json:"memory_mb"`
	DiskMB    *int64            `json:"disk_mb"`
}

var namePattern = regexp.MustCompile(`^[\p{L}\p{N}._-]([\p{L}\p{N} ._-]{0,38}[\p{L}\p{N}._-])?$`)

func (m *Manager) Create(ctx context.Context, by User, q CreateRequest) (string, error) {
	if !namePattern.MatchString(q.Name) {
		return "", wire.Fail(CodeBadName, nil)
	}
	host, err := m.broker.Runtime(ctx)
	if err != nil {
		return "", err
	}
	m.mu.Lock()
	g := m.game(q.Template)
	m.mu.Unlock()
	if g == nil {
		return "", wire.Fail(wire.CodeUnknownGame, nil)
	}
	in := wire.Install{Template: q.Template, Variables: q.Variables, Ports: q.Ports}
	g.Defaults(&in, host)
	if q.CPUs != nil {
		in.CPUs = *q.CPUs
	}
	if q.MemoryMB != nil {
		in.MemoryMB = *q.MemoryMB
	}
	if q.DiskMB != nil {
		in.DiskMB = *q.DiskMB
	}
	if err := g.Check(in, host); err != nil { // the broker checks again
		return "", err
	}
	r := Record{ID: wire.NewID(), Name: q.Name, Owner: by.UID}
	m.mu.Lock()
	err = m.saveRecord(r) // first: a server must not be left without its name
	m.mu.Unlock()
	if err != nil {
		return "", err
	}
	if err := m.broker.Install(ctx, r.ID, in); err != nil {
		if wire.CodeOf(err) != CodeNoBroker { // else it may have been done
			m.forget(r.ID)
		}
		return r.ID, err
	}
	m.look(ctx)
	return r.ID, nil
}

// Start, Stop and Kill answer once the broker has begun.
func (m *Manager) Start(ctx context.Context, id string) error { return m.do(ctx, id, "start") }
func (m *Manager) Stop(ctx context.Context, id string) error  { return m.do(ctx, id, "stop") }
func (m *Manager) Kill(ctx context.Context, id string) error  { return m.do(ctx, id, "kill") }

func (m *Manager) do(ctx context.Context, id, verb string) error {
	if _, err := m.get(id); err != nil {
		return err
	}
	err := m.broker.Do(ctx, id, verb)
	m.look(ctx)
	return err
}

// Restart answers at once; what goes wrong then is said in the console.
func (m *Manager) Restart(id string) error {
	s, err := m.get(id)
	if err != nil {
		return err
	}
	m.mu.Lock()
	ok := s.live.Phase == wire.Running && !s.restarting
	s.restarting = s.restarting || ok
	m.mu.Unlock()
	if !ok {
		return wire.Fail(wire.CodeWrongState, nil)
	}
	m.wg.Go(func() {
		err := m.restart(s)
		m.mu.Lock()
		s.restarting = false
		m.mu.Unlock()
		if err != nil && m.ctx.Err() == nil {
			log.Printf("server %s: restart: %v", id, err)
			s.console.Say("app", "The server was not restarted. "+messages[wire.CodeOf(err)].text)
		}
	})
	return nil
}

func (m *Manager) restart(s *server) error {
	if err := m.Stop(m.ctx, s.ID); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(m.ctx, restartTimeout)
	defer cancel()
	for {
		m.mu.Lock()
		phase := s.live.Phase
		m.mu.Unlock()
		switch phase {
		case wire.Stopping, wire.Unknown:
		case wire.Stopped:
			return m.Start(m.ctx, s.ID)
		default:
			return wire.Failf(wire.CodeStop, "%s", phase)
		}
		select {
		case <-ctx.Done():
			return wire.Fail(wire.CodeStop, ctx.Err())
		case <-time.After(m.poll / 4):
		}
		m.look(ctx)
	}
}

// Command sends one line to the console of the game. The one that stops the game
// becomes a stop, so that its end is not a crash.
func (m *Manager) Command(ctx context.Context, id, text string) error {
	if !wire.ValidCommand(text) {
		return wire.Fail(wire.CodeBadCommand, nil)
	}
	s, err := m.get(id)
	if err != nil {
		return err
	}
	m.mu.Lock()
	phase, g := s.live.Phase, m.game(s.live.Template)
	m.mu.Unlock()
	if phase != wire.Running {
		return wire.Fail(wire.CodeWrongState, nil)
	}
	s.console.Say("input", text)
	if g != nil && g.IsStop(text) {
		return m.Stop(ctx, id)
	}
	return m.broker.Input(ctx, id, text)
}

// Delete removes the containers, then the folder with the saves.
func (m *Manager) Delete(ctx context.Context, id string) error {
	if _, err := m.get(id); err != nil {
		return err
	}
	ctx = context.WithoutCancel(ctx) // not half of it because the browser left
	err := m.broker.Do(ctx, id, "remove")
	if err == nil {
		err = m.broker.Do(ctx, id, "delete-files")
	}
	if err == nil {
		m.forget(id)
	}
	m.look(ctx)
	return err
}

func (m *Manager) get(id string) (*server, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s := m.servers[id]
	if s == nil {
		return nil, wire.Fail(wire.CodeNotFound, nil)
	}
	return s, nil
}

// record returns what the access check needs to know of a server.
func (m *Manager) record(id string) (Record, error) {
	s, err := m.get(id)
	if err != nil {
		return Record{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return s.Record, nil
}

func (m *Manager) Games() []wire.Game {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]wire.Game{}, m.games...)
}

// Problem is an error as the UI gets it.
type Problem struct {
	Code    wire.Code `json:"code"`
	Message string    `json:"message"`
}

func problem(c wire.Code) *Problem { return &Problem{c, messages[c].text} }

type PortView struct {
	Name   string   `json:"name"`
	Port   int      `json:"port"`
	Protos []string `json:"protos"`
}

type ServerView struct {
	ID          string            `json:"id"`
	Name        string            `json:"name"`
	Template    string            `json:"template"`
	Game        string            `json:"game"`
	State       wire.Phase        `json:"state"` // starting until the game says that it is ready
	Progress    *wire.Progress    `json:"progress,omitempty"`
	Error       *Problem          `json:"error,omitempty"`
	ExitCode    *int              `json:"exitCode,omitempty"`
	OutOfMemory bool              `json:"outOfMemory,omitempty"`
	Installed   bool              `json:"installed"`
	Ports       []PortView        `json:"ports"`
	Variables   map[string]string `json:"variables"`
	CPUs        float64           `json:"cpu"`
	MemoryMB    int64             `json:"memory_mb"`
	DiskMB      int64             `json:"disk_mb"`
	Usage       wire.Usage        `json:"usage"`
	Created     time.Time         `json:"created"`
	Started     *time.Time        `json:"started,omitempty"`
}

// view must be called with the lock.
func (m *Manager) view(s *server) ServerView {
	l := s.live
	v := ServerView{ID: s.ID, Name: s.Name, Template: l.Template, Game: l.Template, State: l.Phase, Progress: l.Progress, ExitCode: l.ExitCode,
		OutOfMemory: l.OutOfMemory, Installed: l.Installed, Ports: []PortView{}, Variables: l.Variables, CPUs: l.CPUs, MemoryMB: l.MemoryMB,
		DiskMB: l.DiskMB, Usage: l.Usage, Created: l.Created}
	if g := m.game(l.Template); g != nil {
		v.Game = g.Name
		for _, p := range g.Ports {
			v.Ports = append(v.Ports, PortView{p.Name, l.Ports[p.Env], p.Protos})
		}
	}
	if l.Failure != "" {
		v.Error = problem(l.Failure)
	}
	switch {
	case m.down != nil:
		v.State = wire.Unknown
	case l.Phase == wire.Removing:
		v.State = wire.Stopping
	case l.Phase == wire.Running && s.Ready != l.Container && l.Started != nil && time.Since(*l.Started) < readyAfter:
		v.State = wire.Starting
	}
	if l.Phase == wire.Running || l.Phase == wire.Stopping {
		v.Started = l.Started
	}
	return v
}

func (m *Manager) Servers() []ServerView {
	m.mu.Lock()
	defer m.mu.Unlock()
	list := []ServerView{}
	for _, s := range m.servers {
		list = append(list, m.view(s))
	}
	slices.SortFunc(list, func(a, b ServerView) int {
		if c := a.Created.Compare(b.Created); c != 0 {
			return c
		}
		return strings.Compare(a.ID, b.ID)
	})
	return list
}

func (m *Manager) Server(id string) (ServerView, error) {
	s, err := m.get(id)
	if err != nil {
		return ServerView{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.view(s), nil
}
