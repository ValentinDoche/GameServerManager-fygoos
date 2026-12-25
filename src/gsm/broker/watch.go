package broker

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"slices"
	"strings"
	"time"

	"gameservermanager-fygoos/gsm/wire"
)

// Servers returns the state of all the servers. Without Docker, it is unknown.
func (b *Broker) Servers(ctx context.Context) []wire.Server {
	found, err := b.snapshot(ctx)
	b.mu.Lock()
	defer b.mu.Unlock()
	list := []wire.Server{}
	for _, s := range b.servers {
		c, ok := found[s.ID]
		v := b.view(s, c, ok)
		if err != nil && s.busy == "" {
			v.Phase = wire.Unknown
		}
		list = append(list, v)
	}
	slices.SortFunc(list, func(x, y wire.Server) int { return x.Created.Compare(y.Created) })
	return list
}

// snapshot returns the container of each server that tells its state.
func (b *Broker) snapshot(ctx context.Context) (map[string]Container, error) {
	ctx, cancel := context.WithTimeout(ctx, engineTimeout)
	defer cancel()
	list, err := b.opt.Engine.List(ctx)
	if err != nil {
		return nil, err
	}
	own := map[string][]Container{}
	for _, c := range list {
		own[c.Server] = append(own[c.Server], c)
	}
	b.mu.Lock()
	known, before := map[string]bool{}, b.seen
	for id := range b.servers {
		known[id] = true
	}
	b.mu.Unlock()
	found, seen := map[string]Container{}, map[string]Container{}
	for id := range known {
		c, ok := last(own[id])
		if !ok {
			continue
		}
		// Docker is only asked again once a container has stopped.
		if d, ok := before[c.ID]; ok && d.Running == c.Running {
			c = d
		} else if d, err := b.opt.Engine.Inspect(ctx, c.ID); err == nil {
			c = d
		} else if errors.Is(err, errNoContainer) {
			continue
		} else {
			return nil, err
		}
		found[id], seen[c.ID] = c, c
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.seen = seen
	return found, nil
}

// view must be called with the lock.
func (b *Broker) view(s *server, c Container, has bool) wire.Server {
	v := wire.Server{ID: s.ID, Install: s.Install, Created: s.Created, Installed: s.Installed, Usage: s.usage, Container: c.ID}
	game := has && c.Role == roleGame
	if game && !c.StartedAt.IsZero() {
		at := c.StartedAt
		v.Started = &at
	}
	if !game || !c.Running {
		v.Usage.CPU, v.Usage.MemoryMB = nil, nil // of its last run
	}
	if game && !c.Running {
		v.ExitCode, v.OutOfMemory = &c.ExitCode, c.OOMKilled
	}
	switch {
	case s.busy != "":
		v.Phase = s.busy
		if s.busy == wire.Installing {
			p := s.progress
			v.Progress = &p
		}
	case s.Deleting:
		v.Phase, v.Failure = wire.DeleteFailed, wire.CodeDelete
	case !s.Installed:
		v.Phase, v.Failure = wire.Failed, s.Failed
	case game && c.Running:
		v.Phase = wire.Running
	case s.DiskFull:
		v.Phase, v.Failure = wire.DiskFull, wire.CodeDiskFull
	case s.Wanted: // its container is gone, or ended by itself
		v.Phase = wire.Crashed
	default:
		v.Phase = wire.Stopped
	}
	return v
}

// check brings what a previous run left to its end, then measures each server on
// its own: a slow one does not hold the others.
func (b *Broker) check(ctx context.Context) error {
	found, err := b.snapshot(ctx)
	if err != nil {
		return err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, s := range b.servers {
		c := found[s.ID]
		idle := s.busy == ""
		if c.Running && idle && c.Role == roleInstall {
			b.wg.Go(func() { b.endInstall(c.ID) })
		}
		if c.Running && idle && c.Role == roleGame && !s.Wanted {
			log.Printf("server %s: still running after it was asked to stop", s.ID)
			b.wg.Go(func() { b.Stop(b.ctx, s.ID) }) //nolint:errcheck // looked at again
		}
		if c.Running && c.Role == roleGame && !s.asking {
			s.asking = true
			b.wg.Go(func() { b.stats(s, c.ID) })
		}
		active := c.Running || s.busy == wire.Installing
		if s.measuring || s.busy == wire.Removing || (s.measured && !active) {
			continue // a stopped server does not wake the disk
		}
		s.measuring = true
		b.wg.Go(func() { b.measure(s, c, active) })
	}
	return nil
}

func (b *Broker) endInstall(cid string) {
	ctx, cancel := context.WithTimeout(b.ctx, engineTimeout)
	defer cancel()
	if err := b.opt.Engine.Stop(ctx, cid, 0); err != nil {
		log.Printf("installation of a previous run, container %.12s: %v", cid, err)
	}
}

// measure looks at the storage of a server, and stops it over its limit. It asks
// Docker nothing before that: an engine that is slow to give its figures must not
// leave a game more time to fill the disk.
func (b *Broker) measure(s *server, c Container, active bool) {
	bytes, err := b.meter.Used(b.ctx, s.ID)
	gone := err != nil && (b.ctx.Err() != nil || errors.Is(err, fs.ErrNotExist)) // closing, or being deleted
	b.mu.Lock()
	s.measuring = false
	if gone {
		b.mu.Unlock()
		return
	}
	s.usage.DiskMB, s.measured = bytes>>20, !active
	over := err != nil || bytes > s.DiskMB<<20
	if over && s.busy == wire.Installing {
		s.over = true
		s.cancel()
	}
	stop := over && s.busy == "" && c.Running && c.Role == roleGame
	b.mu.Unlock()
	if !stop {
		return
	}
	log.Printf("server %s: %d MB of %d (%v): stopping it", s.ID, bytes>>20, s.DiskMB, err)
	if err := b.stop(b.ctx, s.ID, func(r *Record) { r.Wanted, r.DiskFull = false, true }, overGrace); err != nil {
		log.Printf("server %s: over its storage limit: %v", s.ID, err)
	}
}

// stats reads the processor and the memory of a running game.
func (b *Broker) stats(s *server, cid string) {
	ctx, cancel := context.WithTimeout(b.ctx, engineTimeout)
	defer cancel()
	cpu, memory, err := b.opt.Engine.Stats(ctx, cid)
	memory >>= 20
	b.mu.Lock()
	defer b.mu.Unlock()
	s.asking, s.usage.CPU, s.usage.MemoryMB = false, nil, nil
	if err == nil {
		s.usage.CPU, s.usage.MemoryMB = &cpu, &memory
	}
}

// ErrNoAnswer says that Docker did not tell what is there: servers may still run.
var ErrNoAnswer = errors.New("Docker does not answer, nobody knows if servers are left")

// Cleanup stops and removes every container and network with our label, for the
// real removal of the app. It touches no folder. The caller may delete the files
// after it, so no error means only one thing: Docker was asked again at the end,
// and nothing of ours is left. An error is ErrNoAnswer, or names what is left.
func Cleanup(ctx context.Context, e Engine, games []*Template, timeout time.Duration) error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	list, err := e.List(ctx)
	if err != nil {
		return errors.Join(ErrNoAnswer, err)
	}
	errs := make(chan error)
	for _, c := range list {
		go func() {
			var err error
			if c.Running {
				t := find(games, c.Template)
				grace := time.Duration(0)
				if t != nil && c.Role == roleGame {
					// What follows needs time too.
					grace = min(time.Duration(t.Stop.GraceSeconds)*time.Second, timeout/2)
				}
				err = halt(ctx, e, c.ID, t, grace, min(killGrace, timeout/4), func(ctx context.Context, line string) error {
					defer time.Sleep(commandGap)
					return e.Stdin(ctx, c.ID, []byte(line+"\n"))
				})
			}
			// Even late: nothing may be left behind.
			rctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), engineTimeout)
			defer cancel()
			if rerr := e.Remove(rctx, c.ID); rerr != nil {
				err = errors.Join(err, rerr)
			} else {
				log.Printf("container %.12s of server %s removed", c.ID, c.Server)
				err = nil
			}
			errs <- err
		}()
	}
	var all error
	for range list {
		all = errors.Join(all, <-errs)
	}
	rctx, cancel2 := context.WithTimeout(context.WithoutCancel(ctx), engineTimeout)
	defer cancel2()
	all = errors.Join(all, e.RemoveNetworks(rctx, ""))
	left, err := leftovers(rctx, e)
	if err != nil {
		return errors.Join(ErrNoAnswer, err, all)
	}
	if len(left) > 0 {
		return errors.Join(fmt.Errorf("still there: %s", strings.Join(left, ", ")), all)
	}
	return nil
}

// leftovers names the containers and networks of ours that Docker still has.
func leftovers(ctx context.Context, e Engine) ([]string, error) {
	var left []string
	list, err := e.List(ctx)
	if err != nil {
		return nil, err
	}
	for _, c := range list {
		left = append(left, fmt.Sprintf("container %.12s of server %s", c.ID, c.Server))
	}
	networks, err := e.Networks(ctx)
	if err != nil {
		return nil, err
	}
	for _, n := range networks {
		left = append(left, "network "+n)
	}
	return left, nil
}
