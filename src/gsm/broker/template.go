package broker

import (
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"maps"
	"regexp"
	"slices"
	"strings"

	"gameservermanager-fygoos/gsm/wire"
)

//go:embed templates/*.json
var templateFiles embed.FS

// Template is how to install, start and stop a game. Its fields follow those
// of a Pterodactyl egg, so that an import stays possible.
type Template struct {
	wire.Game
	Images  map[string]string `json:"images"` // by architecture, pinned by digest: those here are the supported ones
	Install *struct {
		MemoryMB int64    `json:"memory_mb"`
		Script   []string `json:"script"`
	} `json:"install,omitempty"`
	Startup []string `json:"startup"` // lines of sh, with {{VAR}}
}

var (
	placeholder = regexp.MustCompile(`\{\{([^{}]*)\}\}`)
	pinnedImage = regexp.MustCompile(`^[a-z0-9]+([._/-][a-z0-9]+)*@sha256:[0-9a-f]{64}$`)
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
	if err := json.Unmarshal(b, &t); err != nil {
		return nil, err
	}
	if err := t.Compile(); err != nil {
		return nil, err
	}
	if len(t.Images) == 0 || len(t.Startup) == 0 {
		return nil, fmt.Errorf("images and startup are required")
	}
	for arch, image := range t.Images {
		if !pinnedImage.MatchString(image) {
			return nil, fmt.Errorf("%.20q: the image %.100q is not pinned by digest", arch, image)
		}
	}
	if t.Install != nil && t.Install.MemoryMB <= 0 {
		return nil, fmt.Errorf("the installation has no memory limit")
	}
	t.Archs = slices.Sorted(maps.Keys(t.Images))
	known := map[string]bool{}
	for _, v := range t.Variables {
		known[v.Env] = true
	}
	for _, p := range t.Ports {
		known[p.Env] = true
	}
	for _, m := range placeholder.FindAllStringSubmatch(strings.Join(t.Startup, "\n"), -1) {
		if !known[m[1]] {
			return nil, fmt.Errorf("startup uses the unknown variable %.40q", m[1])
		}
	}
	return &t, nil
}

// startScript turns {{VAR}} into ${VAR}. The value itself never becomes part of
// the script: the shell reads it from the environment and does not run it.
func (t *Template) startScript() string {
	return placeholder.ReplaceAllString(strings.Join(t.Startup, "\n"), "$${$1}")
}

func (t *Template) bindings(ports map[string]int) []PortBinding {
	var list []PortBinding
	for _, p := range t.Ports {
		for _, proto := range p.Protos {
			list = append(list, PortBinding{ports[p.Env], proto})
		}
	}
	return list
}
