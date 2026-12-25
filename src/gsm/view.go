package gsm

import (
	"slices"
	"time"
)

// Problem is an error as the UI gets it.
type Problem struct {
	Code    Code   `json:"code"`
	Message string `json:"message"`
}

func problem(c Code) Problem { return Problem{c, messages[c].text} }

// Progress is how far an installation is. Total is 0 when it is not known.
type Progress struct {
	Step  string `json:"step"` // pull | install
	Done  int64  `json:"done"`
	Total int64  `json:"total"`
}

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
	State       State             `json:"state"`
	Progress    *Progress         `json:"progress,omitempty"`
	Error       *Problem          `json:"error,omitempty"`
	ExitCode    *int              `json:"exitCode,omitempty"`
	OutOfMemory bool              `json:"outOfMemory,omitempty"`
	Installed   bool              `json:"installed"`
	Ports       []PortView        `json:"ports"`
	Variables   map[string]string `json:"variables,omitempty"` // admins only: may hold a password
	CPUs        float64           `json:"cpu"`
	MemoryMB    int64             `json:"memory_mb"`
	DiskMB      int64             `json:"disk_mb"` // watched, not a quota
	Usage       Usage             `json:"usage"`
	Created     time.Time         `json:"created"`
	Started     *time.Time        `json:"started,omitempty"`
}

// view must be called with the lock.
func (m *Manager) view(s *server) ServerView {
	v := ServerView{ID: s.ID, Name: s.Name, Template: s.Template, Game: s.Template, State: s.state, ExitCode: s.ExitCode,
		OutOfMemory: s.oom, Installed: s.Installed, Ports: []PortView{}, Variables: s.Variables, MemoryMB: s.MemoryMB, CPUs: s.CPUs, DiskMB: s.DiskMB, Usage: s.usage, Created: s.Created}
	if t := m.template(s.Template); t != nil {
		v.Game = t.Name
		for _, p := range t.Ports {
			v.Ports = append(v.Ports, PortView{p.Name, s.Ports[p.Env], p.Protos})
		}
	}
	switch s.state {
	case Installing:
		v.Progress = &Progress{s.step, s.done, s.total}
	case Failed:
		p := problem(s.failure)
		v.Error = &p
	case DeleteFailed:
		p := problem(CodeDelete)
		v.Error = &p
	case DiskFull:
		p := problem(CodeDiskFull)
		v.Error = &p
	case Starting, Running, Stopping:
		if !s.started.IsZero() {
			at := s.started
			v.Started = &at
		}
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
	slices.SortFunc(list, func(a, b ServerView) int { return a.Created.Compare(b.Created) })
	return list
}

func (m *Manager) Server(id string) (ServerView, error) {
	s, err := m.get(id)
	if err != nil {
		return ServerView{}, err
	}
	defer m.mu.Unlock()
	return m.view(s), nil
}

func (m *Manager) console(id string) (*Console, error) {
	s, err := m.get(id)
	if err != nil {
		return nil, err
	}
	defer m.mu.Unlock()
	return s.console, nil
}
