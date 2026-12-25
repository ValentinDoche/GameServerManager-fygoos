package wire

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
)

// Game is what a caller may know of a game: what to ask the user and how to read
// its console. How it is installed and run stays in the broker.
type Game struct {
	ID        string     `json:"id"`
	Name      string     `json:"name"`
	License   string     `json:"license"`
	Source    string     `json:"source"`
	EULA      string     `json:"eula,omitempty"` // address of the EULA the user must accept
	Archs     []string   `json:"archs"`          // Go names
	Memory    Limit      `json:"memory_mb"`
	Disk      Limit      `json:"disk_mb"`
	CPUs      float64    `json:"cpu"` // by default
	Variables []Variable `json:"variables"`
	Ports     []Port     `json:"ports"`
	Done      string     `json:"done"` // regexp of the line that says "ready"
	Stop      struct {
		Commands     []string `json:"commands"` // empty: SIGTERM
		GraceSeconds int      `json:"graceSeconds"`
	} `json:"stop"`

	done *regexp.Regexp
}

type Limit struct {
	Min     int64 `json:"min"`
	Default int64 `json:"default"`
}

type Variable struct {
	Env     string `json:"env"`
	Name    string `json:"name"`
	Default string `json:"default"`
	Pattern string `json:"pattern"` // the whole value must match

	pattern *regexp.Regexp
}

type Port struct {
	Env     string   `json:"env"`
	Name    string   `json:"name"`
	Protos  []string `json:"protos"`
	Default int      `json:"default"`
}

var envName = regexp.MustCompile(`^[A-Z][A-Z0-9_]*$`)

// Compile checks a game that was just read and must come before its other
// methods.
func (g *Game) Compile() (err error) {
	if g.ID == "" || g.Done == "" {
		return fmt.Errorf("id and done are required")
	}
	if g.done, err = regexp.Compile(g.Done); err != nil {
		return err
	}
	if g.Stop.GraceSeconds < 0 || g.Stop.GraceSeconds > 120 {
		return fmt.Errorf("grace of %d seconds", g.Stop.GraceSeconds)
	}
	for _, c := range g.Stop.Commands {
		if !ValidCommand(c) {
			return fmt.Errorf("bad stop command %.40q", c)
		}
	}
	seen := map[string]bool{}
	name := func(env string) error {
		if !envName.MatchString(env) || seen[env] {
			return fmt.Errorf("bad variable name %.40q", env)
		}
		seen[env] = true
		return nil
	}
	for i := range g.Variables {
		v := &g.Variables[i]
		if err := name(v.Env); err != nil {
			return err
		}
		if v.pattern, err = regexp.Compile(`^(?:` + v.Pattern + `)$`); err != nil {
			return err
		}
		if !v.accepts(v.Default) {
			return fmt.Errorf("%s refuses its own default", v.Env)
		}
	}
	for _, p := range g.Ports {
		if err := name(p.Env); err != nil {
			return err
		}
		if len(p.Protos) == 0 || !validPort(p.Default) {
			return fmt.Errorf("bad port %s", p.Env)
		}
		for _, proto := range p.Protos {
			if proto != "tcp" && proto != "udp" {
				return fmt.Errorf("unknown protocol %.40q", proto)
			}
		}
	}
	return nil
}

// accepts never lets a control character through, whatever the pattern says.
func (v *Variable) accepts(s string) bool {
	return len(s) <= 1024 && !HasControl(s) && v.pattern.MatchString(s)
}

func validPort(p int) bool { return p >= 1024 && p <= 65535 }

// Ready reports whether a line of the console says that the game is ready.
func (g *Game) Ready(line string) bool { return g.done.MatchString(line) }

// IsStop reports whether a command typed in the console ends the server.
func (g *Game) IsStop(command string) bool {
	n := len(g.Stop.Commands)
	return n > 0 && strings.TrimSpace(command) == g.Stop.Commands[n-1]
}

// Check refuses what the game or the NAS does not allow, whatever the other
// servers are. Every variable and every port must be there, and nothing else.
func (g *Game) Check(q Install, host Runtime) error {
	if q.Template != g.ID {
		return Fail(CodeUnknownGame, nil)
	}
	if !slices.Contains(g.Archs, host.Arch) {
		return Failf(CodeArch, "%s", host.Arch)
	}
	for _, v := range g.Variables {
		if value, given := q.Variables[v.Env]; !given || !v.accepts(value) {
			return Failf(CodeBadVariable, "%s", v.Env)
		}
	}
	if len(q.Variables) != len(g.Variables) {
		return Failf(CodeBadVariable, "unknown variable among %.200q", slices.Sorted(maps.Keys(q.Variables)))
	}
	used := map[int]bool{}
	for _, p := range g.Ports {
		port := q.Ports[p.Env]
		if !validPort(port) || used[port] {
			return Failf(CodeBadPort, "%s=%d", p.Env, port)
		}
		used[port] = true
	}
	if len(q.Ports) != len(g.Ports) {
		return Failf(CodeBadPort, "unknown port")
	}
	if !(q.CPUs >= 0.1 && q.CPUs <= host.CPUs) { // written so that NaN is refused
		return Failf(CodeBadCPU, "%v of %v cores", q.CPUs, host.CPUs)
	}
	if q.MemoryMB < max(1, g.Memory.Min) || q.MemoryMB > host.MemoryMB {
		return Failf(CodeBadMemory, "%d MB of %d", q.MemoryMB, host.MemoryMB)
	}
	if q.DiskMB < max(1, g.Disk.Min) || q.DiskMB > 1<<40 || (host.DiskFree != nil && q.DiskMB > *host.DiskFree) {
		return Failf(CodeBadDisk, "%d MB", q.DiskMB)
	}
	return nil
}

// Defaults fills what the request leaves out.
func (g *Game) Defaults(q *Install, host Runtime) {
	q.Variables, q.Ports = maps.Clone(q.Variables), maps.Clone(q.Ports)
	if q.Variables == nil {
		q.Variables = map[string]string{}
	}
	if q.Ports == nil {
		q.Ports = map[string]int{}
	}
	for _, v := range g.Variables {
		if _, given := q.Variables[v.Env]; !given {
			q.Variables[v.Env] = v.Default
		}
	}
	for _, p := range g.Ports {
		if _, given := q.Ports[p.Env]; !given {
			q.Ports[p.Env] = p.Default
		}
	}
	if q.CPUs == 0 {
		q.CPUs = min(g.CPUs, host.CPUs)
	}
	if q.MemoryMB == 0 {
		q.MemoryMB = g.Memory.Default
	}
	if q.DiskMB == 0 {
		q.DiskMB = g.Disk.Default
	}
}
