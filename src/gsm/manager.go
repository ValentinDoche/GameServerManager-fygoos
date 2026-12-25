package gsm

import (
	"context"
	"errors"
	"fmt"
	"log"
	"maps"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
)

type State string

const (
	Installing State = "installing"
	Stopped    State = "stopped"
	Starting   State = "starting"
	Running    State = "running"
	Stopping   State = "stopping"
	Crashed    State = "crashed"
	DiskFull   State = "disk_full"
	Failed     State = "error"
	// DeleteFailed: part of the files may be gone. It can only be deleted again.
	DeleteFailed State = "delete_failed"
)

const (
	engineTimeout  = 30 * time.Second
	installTimeout = 30 * time.Minute
	killGrace      = 10 * time.Second
	maxCommand     = 512
	maxServers     = 50
	// commandGap is the time between two lines sent to a game. OpenTTD reads its
	// input through a buffer but waits on the pipe: a line that comes together
	// with another stays in the buffer until the next one.
	commandGap = 250 * time.Millisecond
)

type Options struct {
	DataDir   string
	Engine    Engine
	GameUID   int // used when the app runs as root; else its own UID
	Templates []*Template
	PortFree  func(PortBinding) bool
	DiskFree  func(dir string) (mb int64, ok bool)
	Measure   time.Duration // between two checks of what the servers take
	Retry     time.Duration // between two tries to reach the engine
}

// server is a Record and what is only true while the app runs.
type server struct {
	Record
	state       State
	step        string // while installing: pull | install
	done, total int64
	failure     Code
	container   string
	started     time.Time
	oom         bool
	console     *Console
	input       sync.Mutex // one line at a time, see commandGap
	usage       Usage
	overDisk    bool // the installation was cancelled for that
	sizeLogged  bool
	cancel      context.CancelFunc // of the installation
	installed   chan struct{}      // closed when the installation has ended
}

// Manager runs the servers. Its lock is never held during a call to the
// engine: the state says what is going on, and refuses what does not fit.
type Manager struct {
	opt    Options
	store  *Store
	uid    int
	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup

	mu      sync.Mutex
	servers map[string]*server
	adopted bool // the containers of a previous run have been found
}

func New(opt Options) (*Manager, error) {
	if opt.Templates == nil {
		var err error
		if opt.Templates, err = Templates(); err != nil {
			return nil, err
		}
	}
	if opt.PortFree == nil {
		opt.PortFree = portFree
	}
	if opt.DiskFree == nil {
		opt.DiskFree = diskFree
	}
	if opt.Measure == 0 {
		opt.Measure = 10 * time.Second
	}
	if opt.Retry == 0 {
		opt.Retry = 3 * time.Second
	}
	uid := opt.GameUID
	if euid := os.Geteuid(); euid > 0 {
		uid = euid // it can't give files to another user
	}
	if uid <= 0 {
		return nil, fmt.Errorf("refused: game servers as uid %d", uid)
	}
	store, err := openStore(opt.DataDir)
	if err != nil {
		return nil, err
	}
	records, err := store.load()
	if err != nil {
		return nil, err
	}
	m := &Manager{opt: opt, store: store, uid: uid, servers: map[string]*server{}}
	m.ctx, m.cancel = context.WithCancel(context.Background())
	for _, r := range records {
		s := &server{Record: r, state: Stopped, console: NewConsole()}
		if r.Crashed {
			s.state = Crashed
		}
		if r.DiskFull {
			s.state = DiskFull
		}
		if !r.Installed {
			s.state, s.failure = Failed, r.Failed
			if s.failure == "" {
				s.failure = CodeInterrupted
			}
		}
		if r.Deleting {
			s.state = DeleteFailed
		}
		m.servers[r.ID] = s
	}
	return m, nil
}

// Run finds the containers of a previous run, once the engine answers, then
// starts to measure the servers.
func (m *Manager) Run(ctx context.Context) {
	for said := false; ; {
		err := m.adopt()
		if err == nil {
			m.wg.Go(m.measureLoop)
			return
		}
		if !said {
			log.Printf("looking for running servers: %v (retrying)", err)
			said = true
		}
		select {
		case <-ctx.Done():
			return
		case <-m.ctx.Done():
			return
		case <-time.After(m.opt.Retry):
		}
	}
}

// Close stops watching. The game servers keep running.
func (m *Manager) Close() {
	m.cancel()
	m.wg.Wait()
}

func (m *Manager) adopt() error {
	ctx, cancel := context.WithTimeout(m.ctx, engineTimeout)
	defer cancel()
	list, err := m.opt.Engine.List(ctx)
	if err != nil {
		return err
	}
	for _, found := range list {
		m.mu.Lock()
		s := m.servers[found.Server]
		m.mu.Unlock()
		if s == nil {
			log.Printf("container %.12s has our label but no known server: left alone", found.ID)
			continue
		}
		if found.Role != roleGame {
			if err := m.opt.Engine.Remove(ctx, found.ID); err != nil {
				return err
			}
			continue
		}
		c, err := m.opt.Engine.Inspect(ctx, found.ID)
		if errors.Is(err, errNoContainer) {
			continue
		} else if err != nil {
			return err
		}
		m.mu.Lock()
		if s.container != "" {
			m.mu.Unlock()
			continue // found by an earlier try
		}
		if s.Deleting && !c.Running {
			m.mu.Unlock()
			continue // the next deletion removes it
		}
		s.container, s.started = c.ID, c.StartedAt
		s.state = Starting
		if s.Ready == c.ID {
			s.state = Running
		}
		if !c.Running && !s.Wanted {
			s.state = Stopping // the end of the log settles it
		}
		if c.Running {
			s.Wanted, s.DiskFull = true, false
		}
		m.mu.Unlock()
		log.Printf("server %s: found its container %.12s (running: %t)", s.ID, c.ID, c.Running)
		m.watch(s, c.ID)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, s := range m.servers {
		if s.container == "" && s.Installed && s.Wanted {
			s.state, s.Crashed, s.Wanted = Crashed, true, false // its container is gone
		}
	}
	m.adopted = true
	return m.save()
}

// save must be called with the lock.
func (m *Manager) save() error {
	var list []Record
	for _, s := range m.servers {
		list = append(list, s.Record)
	}
	slices.SortFunc(list, func(a, b Record) int { return a.Created.Compare(b.Created) })
	return m.store.save(list)
}

func (m *Manager) saveOrLog() {
	if err := m.save(); err != nil {
		log.Printf("saving servers.json: %v", err)
	}
}

func (m *Manager) template(id string) *Template {
	for _, t := range m.opt.Templates {
		if t.ID == id {
			return t
		}
	}
	return nil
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

func (m *Manager) Create(ctx context.Context, q CreateRequest) (string, error) {
	t := m.template(q.Template)
	if t == nil {
		return "", fail(CodeUnknownGame, nil)
	}
	if !namePattern.MatchString(q.Name) {
		return "", fail(CodeBadName, nil)
	}
	r := Record{ID: newID(), Name: q.Name, Template: t.ID, Variables: map[string]string{}, Ports: map[string]int{},
		Created: time.Now().UTC()}
	for _, v := range t.Variables {
		value, given := q.Variables[v.Env]
		if !given {
			value = v.Default
		}
		if !v.accepts(value) {
			return "", fail(CodeBadVariable, errors.New(v.Env))
		}
		r.Variables[v.Env] = value
	}
	for env := range q.Variables {
		if _, ok := r.Variables[env]; !ok {
			return "", fail(CodeBadVariable, fmt.Errorf("unknown %.40q", env))
		}
	}
	for _, p := range t.Ports {
		port, given := q.Ports[p.Env]
		if !given {
			port = p.Default
		}
		if port < 1024 || port > 65535 {
			return "", fail(CodeBadPort, nil)
		}
		r.Ports[p.Env] = port
	}
	for env := range q.Ports {
		if _, ok := r.Ports[env]; !ok {
			return "", fail(CodeBadPort, fmt.Errorf("unknown %.40q", env))
		}
	}
	info, err := m.Info(ctx)
	if err != nil {
		return "", err
	}
	if t.Images[info.Arch] == "" {
		return "", fail(CodeArch, errors.New(info.Arch))
	}
	r.CPUs, r.MemoryMB, r.DiskMB = min(t.CPUs, info.CPUs), t.Memory.Default, t.Disk.Default
	if q.CPUs != nil {
		r.CPUs = *q.CPUs
	}
	if q.MemoryMB != nil {
		r.MemoryMB = *q.MemoryMB
	}
	if q.DiskMB != nil {
		r.DiskMB = *q.DiskMB
	}
	if !(r.CPUs >= 0.1 && r.CPUs <= info.CPUs) { // written so that NaN is refused
		return "", fail(CodeBadCPU, fmt.Errorf("%v of %v cores", r.CPUs, info.CPUs))
	}
	if r.MemoryMB < max(1, t.Memory.Min) || r.MemoryMB > info.MemoryMB {
		return "", fail(CodeBadMemory, fmt.Errorf("%d MB of %d", r.MemoryMB, info.MemoryMB))
	}
	free, known := m.opt.DiskFree(m.store.dir)
	if r.DiskMB < max(1, t.Disk.Min) || r.DiskMB > 1<<40 || (known && r.DiskMB > free) {
		return "", fail(CodeBadDisk, fmt.Errorf("%d MB, %d free", r.DiskMB, free))
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.adopted {
		return "", fail(CodeNoEngine, errors.New("running servers not known yet"))
	}
	if len(m.servers) >= maxServers {
		return "", fail(CodeWrongState, errors.New("too many servers"))
	}
	used := map[int]bool{}
	for _, b := range bindings(t, r) {
		for _, other := range m.servers {
			for _, p := range other.Ports {
				if p == b.Port {
					return "", fail(CodePortTaken, fmt.Errorf("%d is the port of server %s", p, other.ID))
				}
			}
		}
		if !m.opt.PortFree(b) {
			return "", fail(CodePortTaken, fmt.Errorf("%d/%s is in use on the host", b.Port, b.Proto))
		}
	}
	for _, port := range r.Ports {
		if used[port] {
			return "", fail(CodeBadPort, errors.New("same port twice"))
		}
		used[port] = true
	}
	if _, err := m.store.makeFolder(r.ID, m.uid); err != nil {
		return "", err
	}
	s := &server{Record: r, state: Installing, step: "pull", console: NewConsole(), installed: make(chan struct{})}
	m.servers[r.ID] = s
	if err := m.save(); err != nil {
		delete(m.servers, r.ID)
		m.store.removeFolder(r.ID) //nolint:errcheck // empty, and the save error matters more
		return "", err
	}
	ictx, cancel := context.WithTimeout(m.ctx, installTimeout)
	s.cancel = cancel
	m.wg.Go(func() {
		defer close(s.installed)
		defer cancel()
		m.install(ictx, s, t, t.Images[info.Arch])
	})
	return r.ID, nil
}

func bindings(t *Template, r Record) []PortBinding {
	var list []PortBinding
	for _, p := range t.Ports {
		for _, proto := range p.Protos {
			list = append(list, PortBinding{r.Ports[p.Env], proto})
		}
	}
	return list
}

func (m *Manager) install(ctx context.Context, s *server, t *Template, image string) {
	err := m.runInstall(ctx, s, t, image)
	size, _ := m.store.size(s.ID) // what can be read of it
	m.mu.Lock()
	defer m.mu.Unlock()
	s.usage.DiskMB = size >> 20
	if s.overDisk || (err == nil && size > s.DiskMB<<20) {
		err = fail(CodeDiskFull, err)
	}
	if m.ctx.Err() != nil {
		return // the app is closing: the next run says "interrupted"
	}
	s.step = ""
	if err != nil {
		log.Printf("server %s: installation: %v", s.ID, err)
		s.state, s.failure = Failed, codeOf(err)
		s.Failed = s.failure
		s.console.Say("app", messages[s.failure].text)
	} else {
		s.state, s.Installed = Stopped, true
		s.console.Say("app", "Installed. The server can be started.")
	}
	m.saveOrLog()
}

func (m *Manager) runInstall(ctx context.Context, s *server, t *Template, image string) error {
	e := m.opt.Engine
	has, err := e.HasImage(ctx, image)
	if err != nil {
		return fail(CodeNoEngine, err)
	}
	if !has {
		s.console.Say("app", "Downloading the image "+image+".")
		err := e.Pull(ctx, image, func(done, total int64) {
			m.mu.Lock()
			defer m.mu.Unlock()
			s.done, s.total = done, total
		})
		if err != nil {
			return fail(CodePull, err)
		}
	}
	if t.Install == nil {
		return nil
	}
	m.mu.Lock()
	s.step, s.done, s.total = "install", 0, 0
	m.mu.Unlock()
	s.console.Say("app", "Installing "+t.Name+".")
	folder, err := m.store.folder(s.ID)
	if err != nil {
		return err
	}
	id, err := e.Create(ctx, Spec{Name: "gsm.install." + s.ID, Server: s.ID, Role: roleInstall, Image: image,
		Script: strings.Join(t.Install.Script, "\n"), Folder: folder, UID: m.uid, MemoryMB: t.Install.MemoryMB, CPUs: s.CPUs})
	if err != nil {
		return fail(CodeInstall, err)
	}
	defer func() { // also when the installation is cancelled
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), engineTimeout)
		defer cancel()
		if err := e.Remove(ctx, id); err != nil {
			log.Printf("server %s: removing the install container: %v", s.ID, err)
		}
	}()
	if err := e.Start(ctx, id); err != nil {
		return fail(CodeInstall, err)
	}
	if err := e.Logs(ctx, id, time.Time{}, func(c Chunk) { s.console.Write(c) }); err != nil && ctx.Err() == nil {
		log.Printf("server %s: install log: %v", s.ID, err)
	}
	s.console.Flush()
	code, err := e.Wait(ctx, id)
	if err != nil {
		return fail(CodeInstall, err)
	}
	if code != 0 {
		return fail(CodeInstall, fmt.Errorf("exit code %d", code))
	}
	return nil
}

// get returns a server with the lock held on success.
func (m *Manager) get(id string) (*server, error) {
	m.mu.Lock()
	s := m.servers[id]
	if s == nil {
		m.mu.Unlock()
		return nil, fail(CodeNotFound, nil)
	}
	return s, nil
}

func (m *Manager) Start(ctx context.Context, id string) error {
	s, err := m.get(id)
	if err != nil {
		return err
	}
	if !m.adopted {
		m.mu.Unlock()
		return fail(CodeNoEngine, errors.New("running servers not known yet"))
	}
	before := s.state
	if !s.Installed || (before != Stopped && before != Crashed && before != DiskFull && before != Failed) {
		m.mu.Unlock()
		return fail(CodeWrongState, nil)
	}
	old := s.container
	s.state, s.failure, s.oom, s.ExitCode, s.Crashed, s.DiskFull = Starting, "", false, nil, false, false
	m.mu.Unlock()

	cid, err := m.launch(ctx, s, old)
	m.mu.Lock()
	defer m.mu.Unlock()
	if err != nil {
		s.state, s.failure = Failed, codeOf(err) // s.container stays: the next start removes it
		if s.failure == CodeDiskFull {
			s.state, s.DiskFull = DiskFull, true
		}
		m.saveOrLog()
		return err
	}
	s.container, s.started, s.Wanted, s.Ready = cid, time.Now(), true, ""
	m.saveOrLog()
	m.watch(s, cid)
	return nil
}

// launch makes a new container each time: a container only holds settings, the
// game is in the folder.
func (m *Manager) launch(ctx context.Context, s *server, old string) (string, error) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*engineTimeout)
	defer cancel()
	e := m.opt.Engine
	t := m.template(s.Template)
	if t == nil {
		return "", fail(CodeUnknownGame, nil)
	}
	info, err := m.Info(ctx)
	if err != nil {
		return "", err
	}
	folder, err := m.store.folder(s.ID)
	if err != nil {
		return "", fail(CodeStart, err)
	}
	// What can't be read is not counted, but the rest is enough to say no.
	if size, _ := m.store.size(s.ID); size > s.DiskMB<<20 {
		return "", fail(CodeDiskFull, fmt.Errorf("%d MB of %d", size>>20, s.DiskMB))
	}
	if old != "" {
		if err := e.Remove(ctx, old); err != nil {
			return "", fail(CodeStart, err)
		}
	}
	ports := bindings(t, s.Record)
	env := maps.Clone(s.Variables)
	for name, port := range s.Ports {
		env[name] = fmt.Sprint(port)
	}
	for _, b := range ports {
		if !m.opt.PortFree(b) {
			return "", fail(CodePortTaken, fmt.Errorf("%d/%s", b.Port, b.Proto))
		}
	}
	id, err := e.Create(ctx, Spec{Name: "gsm." + s.ID, Server: s.ID, Role: roleGame, Image: t.Images[info.Arch],
		Script: t.startScript(), Env: env, Folder: folder, UID: m.uid, MemoryMB: s.MemoryMB, CPUs: s.CPUs, Ports: ports})
	if err != nil {
		return "", fail(CodeStart, err)
	}
	if err := e.Start(ctx, id); err != nil {
		if rerr := e.Remove(ctx, id); rerr != nil {
			log.Printf("server %s: removing the container that did not start: %v", s.ID, rerr)
		}
		if errors.Is(err, errPortInUse) {
			return "", fail(CodePortTaken, err)
		}
		return "", fail(CodeStart, err)
	}
	return id, nil
}

// watch follows the output of a container until it stops, and comes back if the
// connection to the engine ends first.
func (m *Manager) watch(s *server, cid string) {
	t := m.template(s.Template)
	m.wg.Go(func() {
		var last time.Time
		for m.ctx.Err() == nil {
			since := last
			err := m.opt.Engine.Logs(m.ctx, cid, since, func(c Chunk) {
				if !since.IsZero() && !c.Time.After(since) {
					return // already seen
				}
				last = c.Time
				for _, line := range s.console.Write(c) {
					if t != nil && t.done.MatchString(line) {
						m.ready(s, cid)
					}
				}
			})
			if err != nil && m.ctx.Err() == nil {
				log.Printf("server %s: log: %v", s.ID, err)
			}
			c, err := m.opt.Engine.Inspect(m.ctx, cid)
			if errors.Is(err, errNoContainer) || (err == nil && !c.Running) {
				s.console.Flush()
				m.exited(s, cid, c, err == nil)
				return
			}
			select {
			case <-m.ctx.Done():
			case <-time.After(m.opt.Retry):
			}
		}
	})
}

func (m *Manager) ready(s *server, cid string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if s.container != cid || s.state != Starting {
		return
	}
	s.state, s.Ready = Running, cid
	m.saveOrLog()
}

func (m *Manager) exited(s *server, cid string, c Container, known bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if s.container != cid {
		return
	}
	asked := s.state == Stopping && !s.Crashed // Crashed: already known from a previous run of the app
	s.state, s.Crashed, s.Wanted, s.Ready = Crashed, true, false, ""
	if asked {
		s.state, s.Crashed = Stopped, false
	}
	if s.DiskFull {
		s.state, s.Crashed = DiskFull, false
	}
	if !known {
		s.container = ""
		s.console.Say("app", "The container of the server is gone.")
	} else {
		s.ExitCode, s.oom = &c.ExitCode, c.OOMKilled
		what := "The server stopped"
		if !asked {
			what = "The server stopped by itself"
		}
		if c.OOMKilled {
			what += ", out of memory"
		}
		s.console.Say("app", fmt.Sprintf("%s (exit code %d).", what, c.ExitCode))
	}
	m.saveOrLog()
}

// Stop asks the game to stop, then insists. It returns at once unless wait.
func (m *Manager) Stop(id string, wait bool) error {
	s, err := m.get(id)
	if err != nil {
		return err
	}
	if s.state != Running && s.state != Starting || s.container == "" {
		m.mu.Unlock()
		return fail(CodeWrongState, nil)
	}
	before, cid := s.state, s.container
	s.state, s.Wanted = Stopping, false
	m.saveOrLog()
	m.mu.Unlock()

	result := make(chan error, 1)
	m.wg.Go(func() { result <- m.halt(s, cid, before) })
	if !wait {
		return nil
	}
	return <-result
}

func (m *Manager) halt(s *server, cid string, before State) error {
	e := m.opt.Engine
	t := m.template(s.Template)
	if before == Running && t != nil && len(t.Stop.Commands) > 0 {
		err := m.send(m.ctx, s, cid, t.Stop.Commands...)
		if err == nil && m.waitExit(s, cid, time.Duration(t.Stop.GraceSeconds)*time.Second) {
			return nil
		}
		if m.ctx.Err() != nil { // the app is closing, the game goes on stopping
			return fail(CodeStop, m.ctx.Err())
		}
		log.Printf("server %s: did not stop on its own command (%v), sending SIGTERM", s.ID, err)
	}
	ctx, cancel := context.WithTimeout(m.ctx, killGrace+engineTimeout)
	defer cancel()
	err := e.Stop(ctx, cid, killGrace)
	if err == nil && m.waitExit(s, cid, engineTimeout) {
		return nil
	}
	if m.ctx.Err() != nil {
		return fail(CodeStop, m.ctx.Err())
	}
	log.Printf("server %s: stop: %v", s.ID, err)
	m.mu.Lock()
	defer m.mu.Unlock()
	if s.container == cid && s.state == Stopping { // still there: say so
		s.state, s.Wanted, s.DiskFull = before, true, false
		s.console.Say("app", messages[CodeStop].text)
	}
	return fail(CodeStop, err)
}

// waitExit waits until the watcher has seen the end of the container.
func (m *Manager) waitExit(s *server, cid string, limit time.Duration) bool {
	end := time.Now().Add(limit)
	for time.Now().Before(end) && m.ctx.Err() == nil {
		m.mu.Lock()
		over := s.container != cid || s.state != Stopping
		m.mu.Unlock()
		if over {
			return true
		}
		time.Sleep(50 * time.Millisecond)
	}
	return false
}

// Restart answers at once; what goes wrong then shows in the state.
func (m *Manager) Restart(id string) error {
	s, err := m.get(id)
	if err != nil {
		return err
	}
	ok := s.state == Running || s.state == Starting
	m.mu.Unlock()
	if !ok {
		return fail(CodeWrongState, nil)
	}
	m.wg.Go(func() {
		err := m.Stop(id, true)
		if err == nil && m.ctx.Err() == nil {
			err = m.Start(m.ctx, id)
		}
		if err != nil {
			log.Printf("server %s: restart: %v", id, err)
		}
	})
	return nil
}

// send writes lines to the input of a game, one at a time.
func (m *Manager) send(ctx context.Context, s *server, cid string, lines ...string) error {
	s.input.Lock()
	defer s.input.Unlock()
	for _, l := range lines {
		if err := m.opt.Engine.Stdin(ctx, cid, []byte(l+"\n")); err != nil {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(commandGap):
		}
	}
	return nil
}

// Command sends one line to the console of the game.
func (m *Manager) Command(ctx context.Context, id, text string) error {
	if strings.TrimSpace(text) == "" || len(text) > maxCommand || hasControl(text) {
		return fail(CodeBadCommand, nil)
	}
	s, err := m.get(id)
	if err != nil {
		return err
	}
	if s.state != Running && s.state != Starting {
		m.mu.Unlock()
		return fail(CodeWrongState, nil)
	}
	cid, before := s.container, s.state
	if t := m.template(s.Template); t != nil && t.isStop(text) {
		s.state, s.Wanted = Stopping, false // asked for, so not a crash
		m.saveOrLog()
		m.mu.Unlock()
		s.console.Say("input", text)
		m.wg.Go(func() { m.halt(s, cid, before) }) //nolint:errcheck // logged there
		return nil
	}
	m.mu.Unlock()
	if cid == "" {
		return fail(CodeWrongState, nil)
	}
	s.console.Say("input", text)
	ctx, cancel := context.WithTimeout(ctx, engineTimeout)
	defer cancel()
	if err := m.send(ctx, s, cid, text); err != nil {
		return fail(CodeCommandNotSent, err)
	}
	return nil
}

// Delete removes the container, then the folder with the saves.
func (m *Manager) Delete(ctx context.Context, id string) error {
	s, err := m.get(id)
	if err != nil {
		return err
	}
	if !m.adopted { // it may be running: the state is only what was saved
		m.mu.Unlock()
		return fail(CodeNoEngine, errors.New("running servers not known yet"))
	}
	switch s.state {
	case Running, Starting, Stopping:
		m.mu.Unlock()
		return fail(CodeMustStop, nil)
	}
	installed, cancel := s.installed, s.cancel
	m.mu.Unlock()
	if installed != nil {
		cancel()
		<-installed // its container is removed
	}
	m.mu.Lock()
	switch s.state {
	case Running, Starting, Stopping: // started meanwhile
		m.mu.Unlock()
		return fail(CodeMustStop, nil)
	}
	before := s.state
	s.state = Stopping // nothing else may start it now
	m.mu.Unlock()

	ctx, stop := context.WithTimeout(context.WithoutCancel(ctx), 2*engineTimeout)
	defer stop()
	if err := m.removeContainers(ctx, s); err != nil {
		m.mu.Lock()
		defer m.mu.Unlock()
		if s.state == Stopping { // else a running container was found
			s.state = before
		}
		return err
	}
	m.mu.Lock()
	s.Deleting = true // saved first: the app may be stopped in the middle
	err = m.save()
	if err != nil {
		s.state, s.Deleting = before, before == DeleteFailed
		m.mu.Unlock()
		return fail(CodeDelete, err)
	}
	m.mu.Unlock()
	err = m.store.removeFolder(id)
	m.mu.Lock()
	defer m.mu.Unlock()
	if err != nil {
		s.state = DeleteFailed
		return fail(CodeDelete, err)
	}
	delete(m.servers, id)
	return m.save()
}

// removeContainers asks the engine for the containers of a server instead of
// trusting what the app remembers. A running one is taken back, so that the user
// can stop it, and nothing is removed.
func (m *Manager) removeContainers(ctx context.Context, s *server) error {
	list, err := m.opt.Engine.List(ctx)
	if err != nil {
		return fail(CodeNoEngine, err)
	}
	list = slices.DeleteFunc(list, func(c Container) bool { return c.Server != s.ID })
	for _, c := range list {
		if !c.Running {
			continue
		}
		log.Printf("server %s: found the container %.12s still running", s.ID, c.ID)
		m.mu.Lock()
		defer m.mu.Unlock()
		s.container, s.state, s.Wanted, s.Crashed, s.DiskFull = c.ID, Starting, true, false, false
		m.saveOrLog()
		m.watch(s, c.ID)
		return fail(CodeMustStop, nil)
	}
	for _, c := range list {
		if err := m.opt.Engine.Remove(ctx, c.ID); err != nil {
			return fail(CodeDelete, err)
		}
	}
	return nil
}

func (m *Manager) Info(ctx context.Context) (EngineInfo, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	i, err := m.opt.Engine.Info(ctx)
	if err != nil {
		return i, fail(CodeNoEngine, err)
	}
	return i, nil
}

func hasControl(s string) bool { return strings.ContainsFunc(s, unicode.IsControl) }
