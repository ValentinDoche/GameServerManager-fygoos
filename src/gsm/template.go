package gsm

import (
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"regexp"
	"strings"
)

//go:embed templates/*.json
var templateFiles embed.FS

// Template is how to install, start and stop a game. Its fields follow those
// of a Pterodactyl egg, so that an import stays possible.
type Template struct {
	ID          string            `json:"id"`
	Name        string            `json:"name"`
	Description string            `json:"description"`
	License     string            `json:"license"`
	Source      string            `json:"source"`
	EULA        string            `json:"eula,omitempty"` // address of the EULA the user must accept
	Images      map[string]string `json:"images"`         // by architecture: those here are the supported ones
	Memory      Limit             `json:"memory_mb"`
	Disk        Limit             `json:"disk_mb"`
	CPUs        float64           `json:"cpu"` // by default
	Install     *struct {
		MemoryMB int64    `json:"memory_mb"`
		Script   []string `json:"script"`
	} `json:"install,omitempty"`
	Startup   []string   `json:"startup"` // lines of sh, with {{VAR}}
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

var (
	envName     = regexp.MustCompile(`^[A-Z][A-Z0-9_]*$`)
	placeholder = regexp.MustCompile(`\{\{([^{}]*)\}\}`)
)

// Templates reads the games shipped with the app.
func Templates() ([]*Template, error) {
	files, err := fs.Glob(templateFiles, "templates/*.json")
	if err != nil {
		return nil, err
	}
	var list []*Template
	for _, f := range files {
		b, err := templateFiles.ReadFile(f)
		if err != nil {
			return nil, err
		}
		t, err := parseTemplate(b)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", f, err)
		}
		list = append(list, t)
	}
	return list, nil
}

func parseTemplate(b []byte) (*Template, error) {
	var t Template
	err := json.Unmarshal(b, &t)
	if err != nil {
		return nil, err
	}
	if t.ID == "" || len(t.Images) == 0 || len(t.Startup) == 0 || t.Done == "" {
		return nil, fmt.Errorf("id, images, startup and done are required")
	}
	if t.done, err = regexp.Compile(t.Done); err != nil {
		return nil, err
	}
	known := map[string]bool{}
	for i := range t.Variables {
		v := &t.Variables[i]
		if v.pattern, err = regexp.Compile(`^(?:` + v.Pattern + `)$`); err != nil {
			return nil, err
		}
		if !v.accepts(v.Default) {
			return nil, fmt.Errorf("%s refuses its own default", v.Env)
		}
		known[v.Env] = true
	}
	for _, p := range t.Ports {
		for _, proto := range p.Protos {
			if proto != "tcp" && proto != "udp" {
				return nil, fmt.Errorf("unknown protocol %q", proto)
			}
		}
		known[p.Env] = true
	}
	for env := range known {
		if !envName.MatchString(env) {
			return nil, fmt.Errorf("bad variable name %q", env)
		}
	}
	for _, m := range placeholder.FindAllStringSubmatch(strings.Join(t.Startup, "\n"), -1) {
		if !known[m[1]] {
			return nil, fmt.Errorf("startup uses the unknown variable %q", m[1])
		}
	}
	return &t, nil
}

// accepts never lets a control character through, whatever the pattern says.
func (v *Variable) accepts(s string) bool {
	return len(s) <= 1024 && !hasControl(s) && v.pattern.MatchString(s)
}

// startScript turns {{VAR}} into ${VAR}. The value itself never becomes part of
// the script: the shell reads it from the environment and does not run it.
func (t *Template) startScript() string {
	return placeholder.ReplaceAllString(strings.Join(t.Startup, "\n"), "$${$1}")
}

// isStop reports whether a command typed in the console ends the server.
func (t *Template) isStop(command string) bool {
	n := len(t.Stop.Commands)
	return n > 0 && strings.TrimSpace(command) == t.Stop.Commands[n-1]
}
