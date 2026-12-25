package gsm

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"time"
)

// Usage is what a server takes now. CPU and memory are only known while it runs.
type Usage struct {
	CPU      *float64 `json:"cpu,omitempty"` // cores
	MemoryMB *int64   `json:"memory_mb,omitempty"`
	DiskMB   int64    `json:"disk_mb"`
}

const fileBlock = 4 << 10

// size adds up the files of a server, each rounded up to a block so that many
// tiny files count too. Links are not followed, and os.Root keeps the walk
// inside servers/ whatever the game does meanwhile. What can't be read is
// skipped and reported.
func (s *Store) size(id string) (bytes int64, err error) {
	if _, err := s.folder(id); err != nil {
		return 0, err
	}
	root, err := os.OpenRoot(s.servers)
	if err != nil {
		return 0, err
	}
	defer root.Close()
	var skipped error
	err = fs.WalkDir(root.FS(), id, func(_ string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			var fi fs.FileInfo
			if fi, err = d.Info(); err == nil {
				bytes += (fi.Size() + fileBlock - 1) / fileBlock * fileBlock
			}
		}
		if err != nil && !errors.Is(err, fs.ErrNotExist) { // a file may go during the walk
			skipped = err
		}
		return nil
	})
	return bytes, errors.Join(err, skipped)
}

// measureLoop watches what the servers take. It is a check now and then, NOT a
// quota: between two checks a game can write more than its limit.
func (m *Manager) measureLoop() {
	for {
		m.mu.Lock()
		var list []*server
		for _, s := range m.servers {
			list = append(list, s)
		}
		m.mu.Unlock()
		for _, s := range list {
			if m.ctx.Err() == nil {
				m.measure(s)
			}
		}
		select {
		case <-m.ctx.Done():
			return
		case <-time.After(m.opt.Measure):
		}
	}
}

func (m *Manager) measure(s *server) {
	bytes, err := m.store.size(s.ID)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		m.mu.Lock()
		if !s.sizeLogged {
			log.Printf("server %s: size of its folder: %v", s.ID, err)
		}
		s.sizeLogged = true
		m.mu.Unlock()
	}
	m.mu.Lock()
	cid, running := s.container, s.state == Running || s.state == Starting
	m.mu.Unlock()
	usage := Usage{DiskMB: bytes >> 20}
	if running && cid != "" {
		ctx, cancel := context.WithTimeout(m.ctx, engineTimeout)
		cpu, memory, err := m.opt.Engine.Stats(ctx, cid)
		cancel()
		if err == nil {
			memory >>= 20
			usage.CPU, usage.MemoryMB = &cpu, &memory
		}
	}

	m.mu.Lock()
	s.usage = usage
	over := bytes > s.DiskMB<<20
	stop := false
	switch {
	case over && s.state == Installing:
		s.overDisk = true
		s.cancel()
	case over && (s.state == Running || s.state == Starting) && s.container != "":
		stop = !s.DiskFull
		s.DiskFull = true // exited turns it into the state
		if stop {
			s.console.Say("app", fmt.Sprintf("The server uses %d MB, over its limit of %d MB: stopping it.", usage.DiskMB, s.DiskMB))
		}
	}
	m.mu.Unlock()
	if stop {
		if err := m.Stop(s.ID, false); err != nil {
			log.Printf("server %s: over its disk limit: %v", s.ID, err)
			m.mu.Lock()
			s.DiskFull = false // tried again at the next check
			m.mu.Unlock()
		}
	}
}
