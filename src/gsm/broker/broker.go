// Package broker is the part of the app that runs as root. It alone holds the
// Docker socket, and offers a few verbs on ids to the web server, which it does
// not trust. See ../BROKER.md. Keep it small.
package broker

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"math"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"gameservermanager-fygoos/gsm/jsonfile"
	"gameservermanager-fygoos/gsm/wire"
)

const (
	engineTimeout  = 30 * time.Second
	installTimeout = 30 * time.Minute
	killGrace      = 10 * time.Second // between SIGTERM and SIGKILL
	overGrace      = 5 * time.Second  // for a server over its storage limit, then SIGKILL
	// MaxServers is how many servers there may be: each has a network, and Docker
	// has about 30 by default. It is also how many users the games need.
	MaxServers = 20
	// commandGap is the time between two lines sent to a game. OpenTTD reads its
	// input through a buffer but waits on the pipe: a line that comes together
	// with another stays in the buffer until the next one.
	commandGap = 250 * time.Millisecond
)

// Record is what the registry keeps of a server.
type Record struct {
	ID   string `json:"id"`
	Slot int    `json:"slot"` // 0 to MaxServers-1: its user is GameUID+Slot
	wire.Install
	Created   time.Time `json:"created"`
	Installed bool      `json:"installed"`
	Failed    wire.Code `json:"failed,omitempty"` // why the installation failed
	Wanted    bool      `json:"wanted"`           // it should run: an exit is a crash
	DiskFull  bool      `json:"disk_full,omitempty"`
	Deleting  bool      `json:"deleting,omitempty"` // its folder may be partly gone
}

// server is a Record and what is only true while the broker runs.
type server struct {
	Record
	busy      wire.Phase // what is being done to it: one thing at a time
	progress  wire.Progress
	cancel    context.CancelFunc // of the installation
	installed chan struct{}      // closed when the installation has ended
	usage     wire.Usage
	measured  bool // since it last ran
	measuring bool
	asking    bool          // Docker, for the processor and the memory
	over      bool          // the installation was cancelled for its size
	input     chan struct{} // held by who writes a line, see commandGap
}

type Options struct {
	Servers  string // folder of the servers
	State    string // folder of the registry
	GameUID  int    // the first of MaxServers users, one for each server
	GameGID  int    // the same for the groups
	Engine   Engine
	Games    []*Template                             // nil: those of the app
	Meter    func(*Folders) Meter                    // nil: Watch
	PortFree func(PortBinding) bool                  // nil: tries to listen
	DiskFree func(dir string) (mb int64, known bool) // nil: asks the system
	Tick     time.Duration                           // between two checks of the servers
}

// Broker runs the servers of its registry. Its lock is never held during a call
// to the engine: busy says what is going on, and refuses what does not fit.
type Broker struct {
	opt      Options
	folders  *Folders
	meter    Meter
	registry string
	ctx      context.Context
	cancel   context.CancelFunc
	wg       sync.WaitGroup

	mu      sync.Mutex
	servers map[string]*server
	seen    map[string]Container // details that Docker does not list, by container
}

func New(opt Options) (*Broker, error) {
	if last := math.MaxInt32 - MaxServers; opt.GameUID <= 0 || opt.GameGID <= 0 || opt.GameUID > last || opt.GameGID > last {
		return nil, fmt.Errorf("refused: game servers as %d:%d", opt.GameUID, opt.GameGID)
	}
	if opt.Games == nil {
		var err error
		if opt.Games, err = Templates(); err != nil {
			return nil, err
		}
	}
	if opt.PortFree == nil {
		opt.PortFree = portFree
	}
	if opt.DiskFree == nil {
		opt.DiskFree = diskFree
	}
	if opt.Meter == nil {
		opt.Meter = func(f *Folders) Meter { return NewWatch(f) }
	}
	if opt.Tick == 0 {
		opt.Tick = 10 * time.Second
	}
	state, err := makeReal(opt.State)
	if err != nil {
		return nil, err
	}
	b := &Broker{opt: opt, registry: filepath.Join(state, "servers.json"), servers: map[string]*server{}, seen: map[string]Container{}}
	var records []Record
	if err := jsonfile.Load(b.registry, &records); err != nil {
		return nil, err
	}
	slots := map[int]bool{}
	for _, r := range records {
		if !wire.ValidID(r.ID) || b.servers[r.ID] != nil {
			return nil, fmt.Errorf("%s: bad id %q", b.registry, r.ID)
		}
		if r.Slot < 0 || r.Slot >= MaxServers || slots[r.Slot] {
			return nil, fmt.Errorf("%s: server %s: slot %d is out of range or used twice", b.registry, r.ID, r.Slot)
		}
		slots[r.Slot] = true
		if !r.Installed && r.Failed == "" {
			r.Failed = wire.CodeInterrupted
		}
		b.servers[r.ID] = newServer(r)
	}
	if b.folders, err = openFolders(opt.Servers); err != nil {
		return nil, err
	}
	b.meter = opt.Meter(b.folders)
	b.ctx, b.cancel = context.WithCancel(context.Background())
	return b, nil
}

func newServer(r Record) *server { return &server{Record: r, input: make(chan struct{}, 1)} }

// Run looks after the servers until ctx is done.
func (b *Broker) Run(ctx context.Context) {
	said := false
	for {
		if err := b.check(ctx); err != nil && !said && ctx.Err() == nil {
			log.Printf("looking at the servers: %v (retrying)", err)
			said = true
		} else if err == nil {
			said = false
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(b.opt.Tick):
		}
	}
}

// Close stops what is going on. The game servers keep running.
func (b *Broker) Close() {
	b.cancel()
	b.wg.Wait()
	b.folders.root.Close()
}

// save must be called with the lock.
func (b *Broker) save() error {
	list := []Record{}
	for _, s := range b.servers {
		list = append(list, s.Record)
	}
	slices.SortFunc(list, func(x, y Record) int { return x.Created.Compare(y.Created) })
	return jsonfile.Save(b.registry, list)
}

func (b *Broker) saveOrLog() {
	if err := b.save(); err != nil {
		log.Printf("saving the registry: %v", err)
	}
}

func (b *Broker) template(id string) *Template { return find(b.opt.Games, id) }

func find(games []*Template, id string) *Template {
	for _, t := range games {
		if t.ID == id {
			return t
		}
	}
	return nil
}

// claim reserves a server for one action. The caller must release it.
func (b *Broker) claim(id string, what wire.Phase) (*server, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	s := b.servers[id]
	if s == nil {
		return nil, wire.Fail(wire.CodeNotFound, nil)
	}
	if s.busy != "" {
		return nil, wire.Failf(wire.CodeWrongState, "%s", s.busy)
	}
	s.busy = what
	return s, nil
}

func (b *Broker) release(s *server) {
	b.mu.Lock()
	defer b.mu.Unlock()
	s.busy = ""
}

// change writes a change of a claimed server before anything acts on it.
func (b *Broker) change(s *server, do func(*Record)) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	before := s.Record
	do(&s.Record)
	if err := b.save(); err != nil {
		s.Record = before
		return err
	}
	return nil
}

// containers asks Docker, each time, for the containers of a server: what the
// broker remembers is never enough to act on.
func (b *Broker) containers(ctx context.Context, id string) ([]Container, error) {
	ctx, cancel := context.WithTimeout(ctx, engineTimeout)
	defer cancel()
	list, err := b.opt.Engine.List(ctx)
	if err != nil {
		return nil, wire.Fail(wire.CodeNoEngine, err)
	}
	return slices.DeleteFunc(list, func(c Container) bool { return c.Server != id }), nil
}

// runningGame returns the game among the containers of a server, if it runs.
func runningGame(own []Container) (Container, bool) {
	i := slices.IndexFunc(own, func(c Container) bool { return c.Running && c.Role == roleGame })
	if i < 0 {
		return Container{}, false
	}
	return own[i], true
}

func (b *Broker) removeAll(ctx context.Context, own []Container) error {
	for _, c := range own {
		if err := b.opt.Engine.Remove(ctx, c.ID); err != nil {
			return err
		}
	}
	return nil
}

func (b *Broker) Runtime(ctx context.Context) (wire.Runtime, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	r := wire.Runtime{DiskMode: b.meter.Mode()}
	i, err := b.opt.Engine.Info(ctx)
	if err != nil {
		return r, wire.Fail(wire.CodeNoEngine, err)
	}
	r.Version, r.Arch, r.CPUs, r.MemoryMB = i.Version, i.Arch, i.CPUs, i.MemoryMB
	if free, ok := b.opt.DiskFree(b.folders.path); ok {
		r.DiskFree = &free
	}
	return r, nil
}

func (b *Broker) Games() []wire.Game {
	list := []wire.Game{}
	for _, t := range b.opt.Games {
		list = append(list, t.Game)
	}
	return list
}

// Install registers a server, makes its folder, then installs the game.
func (b *Broker) Install(ctx context.Context, id string, q wire.Install) error {
	if !wire.ValidID(id) {
		return wire.Failf(wire.CodeBadRequest, "id %.40q", id)
	}
	t := b.template(q.Template)
	if t == nil {
		return wire.Fail(wire.CodeUnknownGame, nil)
	}
	host, err := b.Runtime(ctx)
	if err != nil {
		return err
	}
	if err := t.Check(q, host); err != nil {
		return err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.servers[id] != nil {
		return wire.Failf(wire.CodeWrongState, "%s exists", id)
	}
	if err := b.room(t, q, host); err != nil {
		return err
	}
	slot, err := b.freeSlot()
	if err != nil {
		return err
	}
	s := newServer(Record{ID: id, Slot: slot, Install: q, Created: time.Now().UTC()})
	s.busy, s.progress.Step, s.installed = wire.Installing, "pull", make(chan struct{})
	b.servers[id] = s
	if err := b.save(); err != nil {
		delete(b.servers, id)
		return err
	}
	if err := errors.Join(b.folders.Make(id, b.opt.GameUID+slot, b.opt.GameGID+slot), b.meter.Limit(id, q.DiskMB)); err != nil {
		delete(b.servers, id)
		b.saveOrLog()
		return err
	}
	ictx, cancel := context.WithTimeout(b.ctx, installTimeout)
	s.cancel = cancel
	b.wg.Go(func() {
		defer close(s.installed)
		defer cancel()
		b.install(ictx, s, t, t.Images[host.Arch])
	})
	return nil
}

// freeSlot chooses the user of a new server: one that no other server has, and
// that owns no folder either, even one the registry forgot. It must be called with
// the lock.
func (b *Broker) freeSlot() (int, error) {
	owners, err := b.folders.owners()
	if err != nil {
		return 0, err
	}
	for slot := range MaxServers {
		used := owners[b.opt.GameUID+slot]
		for _, s := range b.servers {
			used = used || s.Slot == slot
		}
		if !used {
			return slot, nil
		}
	}
	return 0, wire.Failf(wire.CodeTooMany, "all the users have a folder in %s", b.folders.path)
}

// room compares what is promised to all the servers with the NAS. It must be
// called with the lock.
func (b *Broker) room(t *Template, q wire.Install, host wire.Runtime) error {
	if len(b.servers) >= MaxServers {
		return wire.Fail(wire.CodeTooMany, nil)
	}
	cpus, memory, disk := q.CPUs, q.MemoryMB, q.DiskMB
	now := installMemory(t, q.MemoryMB) // while this one and maybe others are being installed
	ours := t.bindings(q.Ports)
	for _, o := range b.servers {
		cpus += o.CPUs
		memory = addUp(memory, o.MemoryMB)
		if o.busy == wire.Installing {
			now = addUp(now, installMemory(b.template(o.Template), o.MemoryMB))
		} else {
			now = addUp(now, o.MemoryMB)
		}
		disk = addUp(disk, max(0, o.DiskMB-o.usage.DiskMB)) // the rest is not free any more
		for _, p := range o.Ports {
			if slices.ContainsFunc(ours, func(b PortBinding) bool { return b.Port == p }) {
				return wire.Failf(wire.CodePortTaken, "%d is the port of server %s", p, o.ID)
			}
		}
	}
	switch {
	case cpus > host.CPUs+1e-9:
		return wire.Failf(wire.CodeOverCPU, "%.2f of %.2f cores", cpus, host.CPUs)
	case memory > host.MemoryMB:
		return wire.Failf(wire.CodeOverMemory, "%d of %d MB", memory, host.MemoryMB)
	case now > host.MemoryMB:
		return wire.Failf(wire.CodeInstallMemory, "%d of %d MB with the installations", now, host.MemoryMB)
	case host.DiskFree != nil && disk > *host.DiskFree:
		return wire.Failf(wire.CodeOverDisk, "%d of %d MB", disk, *host.DiskFree)
	}
	for _, p := range ours {
		if !b.opt.PortFree(p) {
			return wire.Failf(wire.CodePortTaken, "%d/%s is in use on the host", p.Port, p.Proto)
		}
	}
	return nil
}

// installMemory is what a server may take while it is installed: the game itself
// does not run then.
func installMemory(t *Template, game int64) int64 {
	if t == nil || t.Install == nil {
		return game
	}
	return max(game, t.Install.MemoryMB)
}

func (b *Broker) install(ctx context.Context, s *server, t *Template, image string) {
	err := b.runInstall(ctx, s, t, image)
	used, merr := int64(0), error(nil)
	if err == nil {
		used, merr = b.meter.Used(ctx, s.ID)
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if s.over || (err == nil && (merr != nil || used > s.DiskMB<<20)) {
		err = wire.Fail(wire.CodeDiskFull, errors.Join(err, merr))
	}
	if b.ctx.Err() != nil {
		err = wire.Fail(wire.CodeInterrupted, err)
	}
	s.busy, s.Installed = "", err == nil
	if err != nil {
		log.Printf("server %s: installation: %v", s.ID, err)
		s.Failed = wire.CodeOf(err)
	} else {
		s.usage.DiskMB = used >> 20
	}
	b.saveOrLog()
}

func (b *Broker) runInstall(ctx context.Context, s *server, t *Template, image string) error {
	if err := b.pull(ctx, s, image); err != nil {
		return err
	}
	if t.Install == nil {
		return nil
	}
	b.mu.Lock()
	s.progress = wire.Progress{Step: "install"}
	b.mu.Unlock()
	id, err := b.launch(ctx, s, Spec{Name: "gsm.install." + s.ID, Server: s.ID, Template: t.ID, Role: roleInstall, Image: image,
		Script: strings.Join(t.Install.Script, "\n"), MemoryMB: t.Install.MemoryMB, CPUs: s.CPUs})
	if err != nil {
		return wire.Fail(wire.CodeInstall, err)
	}
	// The container stays until the first start or the deletion, for its log.
	code, err := b.opt.Engine.Wait(ctx, id)
	if err != nil {
		stop, cancel := context.WithTimeout(context.WithoutCancel(ctx), engineTimeout)
		defer cancel()
		return wire.Fail(wire.CodeInstall, errors.Join(err, b.opt.Engine.Stop(stop, id, 0)))
	}
	if code != 0 {
		return wire.Failf(wire.CodeInstall, "exit code %d", code)
	}
	return nil
}

func (b *Broker) pull(ctx context.Context, s *server, image string) error {
	has, err := b.opt.Engine.HasImage(ctx, image)
	if err != nil {
		return wire.Fail(wire.CodeNoEngine, err)
	}
	if has {
		return nil
	}
	err = b.opt.Engine.Pull(ctx, image, func(done, total int64) {
		b.mu.Lock()
		defer b.mu.Unlock()
		s.progress.Done, s.progress.Total = done, total
	})
	if err != nil {
		return wire.Fail(wire.CodePull, err)
	}
	return nil
}

// launch fills what is the same for every container of a server, makes it and
// starts it.
func (b *Broker) launch(ctx context.Context, s *server, c Spec) (id string, err error) {
	if c.Folder, err = b.folders.Path(c.Server); err != nil {
		return "", err
	}
	if c.Network, err = b.opt.Engine.Network(ctx, c.Server); err != nil {
		return "", fmt.Errorf("network: %w", err)
	}
	c.UID, c.GID = b.opt.GameUID+s.Slot, b.opt.GameGID+s.Slot
	if id, err = b.opt.Engine.Create(ctx, c); err != nil {
		return "", err
	}
	// Docker mounts the folder now, by its path.
	if _, err = b.folders.Path(c.Server); err == nil {
		err = b.opt.Engine.Start(ctx, id)
	}
	if err != nil {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), engineTimeout)
		defer cancel()
		return "", errors.Join(err, b.opt.Engine.Remove(ctx, id))
	}
	return id, nil
}

// Start makes a new container each time: a container only holds settings, the
// game is in the folder.
func (b *Broker) Start(_ context.Context, id string) error {
	s, err := b.claim(id, wire.Starting)
	if err != nil {
		return err
	}
	defer b.release(s)
	if !s.Installed || s.Deleting {
		return wire.Fail(wire.CodeWrongState, nil)
	}
	t := b.template(s.Template)
	if t == nil {
		return wire.Fail(wire.CodeUnknownGame, nil)
	}
	// Goes on if the caller leaves, not if the broker does.
	ctx, cancel := context.WithTimeout(b.ctx, installTimeout)
	defer cancel()
	old, err := b.containers(ctx, id)
	if err != nil {
		return err
	}
	if _, up := runningGame(old); up {
		return wire.Failf(wire.CodeWrongState, "it runs")
	}
	host, err := b.Runtime(ctx)
	if err != nil {
		return err
	}
	if used, err := b.meter.Used(ctx, id); err != nil || used > s.DiskMB<<20 {
		if errors.Is(err, fs.ErrNotExist) {
			return wire.Fail(wire.CodeStart, err)
		}
		return wire.Fail(wire.CodeDiskFull, errors.Join(err, b.change(s, func(r *Record) { r.DiskFull = true })))
	}
	if err := b.pull(ctx, s, t.Images[host.Arch]); err != nil { // it may have been removed since
		return err
	}
	if err := b.removeAll(ctx, old); err != nil {
		return wire.Fail(wire.CodeStart, err)
	}
	ports, env := t.bindings(s.Ports), map[string]string{}
	for _, p := range ports {
		if !b.opt.PortFree(p) {
			return wire.Failf(wire.CodePortTaken, "%d/%s", p.Port, p.Proto)
		}
	}
	for name, value := range s.Variables {
		env[name] = value
	}
	for name, port := range s.Ports {
		env[name] = fmt.Sprint(port)
	}
	if err := b.change(s, func(r *Record) { r.Wanted, r.DiskFull = true, false }); err != nil {
		return wire.Fail(wire.CodeStart, err)
	}
	if _, err = b.launch(ctx, s, Spec{Name: "gsm." + id, Server: id, Template: t.ID, Role: roleGame, Image: t.Images[host.Arch],
		Script: t.startScript(), Env: env, MemoryMB: s.MemoryMB, CPUs: s.CPUs, Ports: ports}); err != nil {
		code := wire.CodeStart
		if errors.Is(err, errPortInUse) {
			code = wire.CodePortTaken
		}
		return wire.Fail(code, errors.Join(err, b.change(s, func(r *Record) { r.Wanted = false })))
	}
	return nil
}

// Stop asks the game to stop, then insists. It returns once it has begun.
func (b *Broker) Stop(ctx context.Context, id string) error {
	return b.stop(ctx, id, func(r *Record) { r.Wanted = false }, 0)
}

// stop halts a server in the background. grace replaces the one of the game,
// and SIGKILL then follows at once; 0 keeps it.
func (b *Broker) stop(ctx context.Context, id string, why func(*Record), grace time.Duration) error {
	s, err := b.claim(id, wire.Stopping)
	if err != nil {
		return err
	}
	own, err := b.containers(ctx, id)
	c, up := runningGame(own)
	if err == nil && !up {
		err = wire.Failf(wire.CodeWrongState, "it does not run")
	}
	if err == nil {
		err = b.change(s, why)
	}
	if err != nil {
		b.release(s)
		return err
	}
	b.wg.Go(func() {
		defer b.release(s)
		t, kill := b.template(s.Template), time.Duration(0)
		if grace == 0 {
			kill = killGrace
			if t != nil {
				grace = time.Duration(t.Stop.GraceSeconds) * time.Second
			}
		}
		err := halt(b.ctx, b.opt.Engine, c.ID, t, grace, kill, func(ctx context.Context, line string) error { return b.send(ctx, s, c.ID, line) })
		if err == nil || b.ctx.Err() != nil { // closing: the next run goes on with it
			return
		}
		log.Printf("server %s: stop: %v", id, err)
		if err := b.change(s, func(r *Record) { r.Wanted, r.DiskFull = true, false }); err != nil {
			log.Printf("server %s: %v", id, err)
		}
	})
	return nil
}

// halt stops a container: the commands of the game, then SIGTERM, then SIGKILL.
func halt(ctx context.Context, e Engine, cid string, t *Template, grace, kill time.Duration, send func(context.Context, string) error) error {
	if t != nil && len(t.Stop.Commands) > 0 && grace > 0 {
		ctx, cancel := context.WithTimeout(ctx, grace)
		defer cancel()
		var err error
		for _, line := range t.Stop.Commands {
			if err == nil {
				err = send(ctx, line)
			}
		}
		if err == nil {
			_, err = e.Wait(ctx, cid)
		}
		if err == nil {
			return nil
		}
		log.Printf("container %.12s: did not stop on its own command (%v)", cid, err)
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	ctx, cancel := context.WithTimeout(ctx, kill+engineTimeout)
	defer cancel()
	stopped := e.Stop(ctx, cid, kill)
	c, err := e.Inspect(ctx, cid)
	if errors.Is(err, errNoContainer) || (err == nil && !c.Running) {
		return nil
	}
	return errors.Join(errors.New("still running"), stopped, err)
}

// Kill ends a game at once, also while it is being stopped.
func (b *Broker) Kill(ctx context.Context, id string) error {
	s, err := b.claim(id, wire.Stopping)
	if err == nil {
		defer b.release(s)
	} else {
		b.mu.Lock()
		s = b.servers[id]
		stopping := s != nil && s.busy == wire.Stopping
		b.mu.Unlock()
		if !stopping {
			return err
		}
	}
	own, err := b.containers(ctx, id)
	if err != nil {
		return err
	}
	c, up := runningGame(own)
	if !up {
		return wire.Failf(wire.CodeWrongState, "it does not run")
	}
	if err := b.change(s, func(r *Record) { r.Wanted = false }); err != nil {
		return wire.Fail(wire.CodeStop, err)
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), engineTimeout)
	defer cancel()
	if err := b.opt.Engine.Stop(ctx, c.ID, 0); err != nil {
		return wire.Fail(wire.CodeStop, err)
	}
	return nil
}

func (b *Broker) send(ctx context.Context, s *server, cid, line string) error {
	select {
	case s.input <- struct{}{}:
		defer func() { <-s.input }()
	case <-ctx.Done():
		return ctx.Err()
	}
	if err := b.opt.Engine.Stdin(ctx, cid, []byte(line+"\n")); err != nil {
		return err
	}
	select {
	case <-time.After(commandGap):
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Input writes one line to the console of a running game.
func (b *Broker) Input(ctx context.Context, id, line string) error {
	if !wire.ValidCommand(line) {
		return wire.Fail(wire.CodeBadCommand, nil)
	}
	b.mu.Lock()
	s := b.servers[id]
	b.mu.Unlock()
	if s == nil {
		return wire.Fail(wire.CodeNotFound, nil)
	}
	own, err := b.containers(ctx, id)
	if err != nil {
		return err
	}
	c, up := runningGame(own)
	if !up {
		return wire.Fail(wire.CodeWrongState, nil)
	}
	ctx, cancel := context.WithTimeout(ctx, engineTimeout)
	defer cancel()
	if err := b.send(ctx, s, c.ID, line); err != nil {
		return wire.Fail(wire.CodeCommandNotSent, err)
	}
	return nil
}

// Remove removes the containers and the network of a stopped server. An
// installation is cancelled. The files stay.
func (b *Broker) Remove(ctx context.Context, id string) error {
	b.mu.Lock()
	if s := b.servers[id]; s != nil && s.busy == wire.Installing {
		s.cancel()
		b.mu.Unlock()
		<-s.installed
	} else {
		b.mu.Unlock()
	}
	s, err := b.claim(id, wire.Removing)
	if err != nil {
		return err
	}
	defer b.release(s)
	own, err := b.containers(ctx, id)
	if err != nil {
		return err
	}
	if _, up := runningGame(own); up {
		return wire.Fail(wire.CodeMustStop, nil)
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*engineTimeout)
	defer cancel()
	if err := errors.Join(b.removeAll(ctx, own), b.opt.Engine.RemoveNetworks(ctx, id)); err != nil {
		return wire.Fail(wire.CodeDelete, err)
	}
	if s.Wanted { // it crashed: with no container left, it is only stopped
		return b.change(s, func(r *Record) { r.Wanted = false })
	}
	return nil
}

// DeleteFiles deletes the folder of a server and forgets it, once Docker says
// that no container is left.
func (b *Broker) DeleteFiles(ctx context.Context, id string) error {
	s, err := b.claim(id, wire.Removing)
	if err != nil {
		return err
	}
	defer b.release(s)
	own, err := b.containers(ctx, id)
	if err != nil {
		return err
	}
	if len(own) > 0 {
		return wire.Failf(wire.CodeMustStop, "%d containers left", len(own))
	}
	// Saved first: the broker may be stopped in the middle.
	if err := b.change(s, func(r *Record) { r.Deleting = true }); err != nil {
		return wire.Fail(wire.CodeDelete, err)
	}
	if err := b.folders.Remove(id); err != nil {
		return wire.Fail(wire.CodeDelete, err)
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	delete(b.servers, id)
	return b.save()
}

// Log gives the output of the last container of a server since a time. begin
// gets its id first.
func (b *Broker) Log(ctx context.Context, id string, since time.Time, begin func(container string), each func(wire.Chunk)) error {
	b.mu.Lock()
	known := b.servers[id] != nil
	b.mu.Unlock()
	if !known {
		return wire.Fail(wire.CodeNotFound, nil)
	}
	own, err := b.containers(ctx, id)
	if err != nil {
		return err
	}
	c, ok := last(own)
	if !ok {
		return wire.Failf(wire.CodeWrongState, "no container")
	}
	begin(c.ID)
	return b.opt.Engine.Logs(ctx, c.ID, since, each)
}

// last chooses the container that tells the state: the game, then the
// installation. There is only one, unless something went wrong.
func last(own []Container) (Container, bool) {
	if c, up := runningGame(own); up {
		return c, true
	}
	if i := slices.IndexFunc(own, func(c Container) bool { return c.Role == roleGame }); i >= 0 {
		return own[i], true
	}
	if len(own) > 0 {
		return own[0], true
	}
	return Container{}, false
}
