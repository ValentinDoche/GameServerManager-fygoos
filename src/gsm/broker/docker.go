package broker

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/url"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"gameservermanager-fygoos/gsm/wire"
)

const (
	dataPath  = "/data" // where the server's folder is mounted
	pidsLimit = 256
	logTail   = 2000 // lines of a log given at first
)

// Docker talks to the Docker Engine API on its Unix socket. Routes carry no
// version: only old, stable fields are used, and the engine of a NAS may be
// much older than the one of a PC.
type Docker struct{ http *http.Client }

func NewDocker(socket string) *Docker {
	return newDocker(func(ctx context.Context) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, "unix", socket)
	})
}

func newDocker(dial func(context.Context) (net.Conn, error)) *Docker {
	return &Docker{&http.Client{Transport: &http.Transport{
		DialContext:     func(ctx context.Context, _, _ string) (net.Conn, error) { return dial(ctx) },
		MaxIdleConns:    4,
		IdleConnTimeout: 30 * time.Second,
	}}}
}

type dockerError struct {
	status  int
	message string
}

func (e *dockerError) Error() string { return fmt.Sprintf("docker: %d %s", e.status, e.message) }

func isStatus(err error, status int) bool {
	var e *dockerError
	return errors.As(err, &e) && e.status == status
}

// open sends a request; the caller closes the body.
func (d *Docker) open(ctx context.Context, method, path string, query url.Values, body any, header http.Header) (*http.Response, error) {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		rd = bytes.NewReader(b)
	}
	u := url.URL{Scheme: "http", Host: "docker", Path: path, RawQuery: query.Encode()}
	req, err := http.NewRequestWithContext(ctx, method, u.String(), rd)
	if err != nil {
		return nil, err
	}
	if header != nil {
		req.Header = header
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := d.http.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 400 {
		defer resp.Body.Close()
		b, _ := readAllLimited(resp.Body)
		var m struct{ Message string }
		json.Unmarshal(b, &m) //nolint:errcheck // an empty message is fine
		return nil, &dockerError{resp.StatusCode, m.Message}
	}
	return resp, nil
}

// call sends a request and decodes the answer into out, unless nil.
func (d *Docker) call(ctx context.Context, method, path string, query url.Values, body, out any) error {
	resp, err := d.open(ctx, method, path, query, body, nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	b, err := readAllLimited(resp.Body)
	if err != nil || out == nil {
		return err
	}
	return json.Unmarshal(b, out)
}

func containerPath(id, action string) string {
	p := "/containers/" + id
	if action != "" {
		p += "/" + action
	}
	return p
}

func (d *Docker) Info(ctx context.Context) (EngineInfo, error) {
	var v struct{ Version, Arch string }
	if err := d.call(ctx, "GET", "/version", nil, nil, &v); err != nil {
		return EngineInfo{}, err
	}
	var i struct {
		NCPU     int
		MemTotal int64
	}
	if err := d.call(ctx, "GET", "/info", nil, nil, &i); err != nil {
		return EngineInfo{}, err
	}
	return EngineInfo{Version: v.Version, Arch: v.Arch, CPUs: float64(i.NCPU), MemoryMB: i.MemTotal >> 20}, nil
}

func (d *Docker) HasImage(ctx context.Context, image string) (bool, error) {
	err := d.call(ctx, "GET", "/images/"+image+"/json", nil, nil, nil)
	if isStatus(err, http.StatusNotFound) {
		return false, nil
	}
	return err == nil, err
}

func (d *Docker) Pull(ctx context.Context, image string, progress func(done, total int64)) error {
	resp, err := d.open(ctx, "POST", "/images/create", url.Values{"fromImage": {image}}, nil, nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if err := readPull(resp.Body, progress); err != nil {
		return err
	}
	// Docker checks what it downloads against the digest. This checks Docker.
	var got struct{ RepoDigests []string }
	if err := d.call(ctx, "GET", "/images/"+image+"/json", nil, nil, &got); err != nil {
		return err
	}
	if _, digest, ok := strings.Cut(image, "@"); !ok || !slices.ContainsFunc(got.RepoDigests, func(s string) bool { return strings.HasSuffix(s, "@"+digest) }) {
		return fmt.Errorf("pulled %s, got %q", image, got.RepoDigests)
	}
	return nil
}

// readPull follows the messages of a pull. A failure comes in the stream, after
// a 200.
func readPull(r io.Reader, progress func(done, total int64)) error {
	type layer struct{ done, total int64 }
	layers := map[string]layer{}
	dec := json.NewDecoder(r)
	for {
		var m struct {
			ID, Status, Error string
			ProgressDetail    struct{ Current, Total int64 }
		}
		if err := dec.Decode(&m); err == io.EOF {
			return nil
		} else if err != nil {
			return err
		}
		if m.Error != "" {
			return errors.New(m.Error)
		}
		l := layers[m.ID]
		switch {
		case m.Status == "Downloading" && m.ProgressDetail.Total > 0:
			l = layer{m.ProgressDetail.Current, m.ProgressDetail.Total}
		case m.Status == "Download complete" || m.Status == "Pull complete":
			l.done = l.total
		default:
			continue
		}
		layers[m.ID] = l
		var sum layer
		for _, l := range layers {
			sum.done += l.done
			sum.total += l.total
		}
		progress(sum.done, sum.total)
	}
}

type (
	createRequest struct {
		Image        string
		Entrypoint   []string
		Cmd          []string
		Env          []string
		User         string
		WorkingDir   string
		Labels       map[string]string
		ExposedPorts map[string]struct{}
		OpenStdin    bool
		StdinOnce    bool
		Tty          bool
		HostConfig   hostConfig
	}
	hostConfig struct {
		CapDrop        []string
		SecurityOpt    []string
		Privileged     bool
		ReadonlyRootfs bool
		Init           bool
		PidsLimit      int64
		Memory         int64
		MemorySwap     int64 // the same as Memory: no swap
		NanoCpus       int64
		NetworkMode    string
		IpcMode        string
		Mounts         []mount
		Tmpfs          map[string]string
		PortBindings   map[string][]hostPort
		RestartPolicy  restartPolicy
		LogConfig      logConfig
	}
	mount struct {
		Type, Source, Target string
		ReadOnly             bool
	}
	hostPort      struct{ HostIp, HostPort string } //nolint:revive // Docker's spelling
	restartPolicy struct{ Name string }
	logConfig     struct {
		Type   string
		Config map[string]string
	}
)

// createBody writes the request of a container. The hardening is the same for
// every container, install included, and depends on nothing a game asks for.
func createBody(c Spec) (createRequest, error) {
	if c.UID <= 0 || c.GID <= 0 {
		return createRequest{}, fmt.Errorf("refused: container as %d:%d", c.UID, c.GID)
	}
	if !networkID.MatchString(c.Network) { // not "host", "bridge" or "container:x"
		return createRequest{}, fmt.Errorf("refused: network %q", c.Network)
	}
	if !filepath.IsAbs(c.Folder) || filepath.Dir(c.Folder) == c.Folder {
		return createRequest{}, fmt.Errorf("refused: mount of %q", c.Folder)
	}
	if c.MemoryMB <= 0 || c.CPUs <= 0 {
		return createRequest{}, errors.New("refused: container without limits")
	}
	r := createRequest{
		Image:        c.Image,
		Entrypoint:   []string{"/bin/sh", "-c", c.Script},
		Cmd:          []string{},
		User:         fmt.Sprintf("%d:%d", c.UID, c.GID),
		WorkingDir:   dataPath,
		Labels:       map[string]string{labelManaged: "true", labelServer: c.Server, labelTemplate: c.Template, labelRole: c.Role},
		ExposedPorts: map[string]struct{}{},
		OpenStdin:    true,
		HostConfig: hostConfig{
			CapDrop:        []string{"ALL"},
			SecurityOpt:    []string{"no-new-privileges"},
			ReadonlyRootfs: true,
			Init:           true, // a game that ignores SIGTERM as PID 1 still stops
			PidsLimit:      pidsLimit,
			Memory:         c.MemoryMB << 20,
			MemorySwap:     c.MemoryMB << 20,
			NanoCpus:       int64(c.CPUs * 1e9),
			NetworkMode:    c.Network,
			IpcMode:        "private",
			Mounts:         []mount{{Type: "bind", Source: c.Folder, Target: dataPath}},
			Tmpfs:          map[string]string{"/tmp": "rw,noexec,nosuid,nodev,size=64m,mode=1777"},
			PortBindings:   map[string][]hostPort{},
			RestartPolicy:  restartPolicy{"no"},
			LogConfig:      logConfig{"json-file", map[string]string{"max-size": "10m", "max-file": "2"}},
		},
	}
	for k, v := range c.Env {
		r.Env = append(r.Env, k+"="+v)
	}
	slices.Sort(r.Env)
	for _, p := range c.Ports {
		key := strconv.Itoa(p.Port) + "/" + p.Proto
		r.ExposedPorts[key] = struct{}{}
		r.HostConfig.PortBindings[key] = []hostPort{{HostPort: strconv.Itoa(p.Port)}}
	}
	return r, nil
}

func (d *Docker) Create(ctx context.Context, c Spec) (string, error) {
	body, err := createBody(c)
	if err != nil {
		return "", err
	}
	var out struct{ ID string }
	err = d.call(ctx, "POST", "/containers/create", url.Values{"name": {c.Name}}, body, &out)
	return out.ID, err
}

func (d *Docker) Start(ctx context.Context, id string) error {
	err := d.call(ctx, "POST", containerPath(id, "start"), nil, nil, nil)
	var e *dockerError
	if errors.As(err, &e) && (strings.Contains(e.message, "port is already allocated") || strings.Contains(e.message, "address already in use")) {
		return fmt.Errorf("%w: %w", errPortInUse, err)
	}
	return err
}

func (d *Docker) Stop(ctx context.Context, id string, grace time.Duration) error {
	return d.call(ctx, "POST", containerPath(id, "stop"), url.Values{"t": {strconv.Itoa(int(grace.Seconds()))}}, nil, nil)
}

func (d *Docker) Remove(ctx context.Context, id string) error {
	err := d.call(ctx, "DELETE", containerPath(id, ""), url.Values{"force": {"1"}, "v": {"1"}}, nil, nil)
	if isStatus(err, http.StatusNotFound) {
		return nil
	}
	return err
}

func (d *Docker) Inspect(ctx context.Context, id string) (Container, error) {
	var c struct {
		ID     string
		Config struct{ Labels map[string]string }
		State  struct {
			Running, OOMKilled bool
			ExitCode           int
			StartedAt          time.Time
		}
	}
	err := d.call(ctx, "GET", containerPath(id, "json"), nil, nil, &c)
	if isStatus(err, http.StatusNotFound) {
		return Container{}, errNoContainer
	}
	return Container{ID: c.ID, Server: c.Config.Labels[labelServer], Template: c.Config.Labels[labelTemplate], Role: c.Config.Labels[labelRole], Running: c.State.Running,
		ExitCode: c.State.ExitCode, OOMKilled: c.State.OOMKilled, StartedAt: c.State.StartedAt}, err
}

func (d *Docker) List(ctx context.Context) ([]Container, error) {
	var found []struct {
		ID, State string
		Labels    map[string]string
	}
	q := url.Values{"all": {"1"}, "filters": {`{"label":["` + labelManaged + `=true"]}`}}
	if err := d.call(ctx, "GET", "/containers/json", q, nil, &found); err != nil {
		return nil, err
	}
	var list []Container
	for _, c := range found {
		if c.Labels[labelManaged] != "true" {
			continue // the filter already said so: nothing else is ever touched
		}
		up := c.State == "running" || c.State == "paused" || c.State == "restarting"
		list = append(list, Container{ID: c.ID, Server: c.Labels[labelServer], Template: c.Labels[labelTemplate], Role: c.Labels[labelRole], Running: up})
	}
	return list, nil
}

var networkID = regexp.MustCompile(`^[0-9a-f]{64}$`)

type network struct {
	ID, Name string `json:",omitempty"`
	Labels   map[string]string
}

func (d *Docker) networks(ctx context.Context, server string) ([]network, error) {
	var found, ours []network
	q := url.Values{"filters": {`{"label":["` + labelManaged + `=true"]}`}}
	if err := d.call(ctx, "GET", "/networks", q, nil, &found); err != nil {
		return nil, err
	}
	for _, n := range found {
		if n.Labels[labelManaged] == "true" && (server == "" || n.Labels[labelServer] == server) {
			ours = append(ours, n)
		}
	}
	return ours, nil
}

// Network makes a bridge for one server, without traffic between containers. Its
// name on the host starts with "gsm-": filtering rules would match on it.
func (d *Docker) Network(ctx context.Context, server string) (string, error) {
	list, err := d.networks(ctx, server)
	if err != nil {
		return "", err
	}
	if len(list) > 0 {
		return list[0].ID, nil
	}
	if !wire.ValidID(server) {
		return "", fmt.Errorf("bad id %q", server)
	}
	var out struct{ ID string }
	err = d.call(ctx, "POST", "/networks/create", nil, map[string]any{
		"Name":   "gsm-" + server,
		"Driver": "bridge",
		"Labels": map[string]string{labelManaged: "true", labelServer: server},
		"Options": map[string]string{
			"com.docker.network.bridge.enable_icc": "false",
			"com.docker.network.bridge.name":       "gsm-" + server[:11], // 15 characters at most
		},
	}, &out)
	return out.ID, err
}

func (d *Docker) Networks(ctx context.Context) ([]string, error) {
	list, err := d.networks(ctx, "")
	var names []string
	for _, n := range list {
		names = append(names, "gsm-"+n.Labels[labelServer])
	}
	return names, err
}

func (d *Docker) RemoveNetworks(ctx context.Context, server string) error {
	list, err := d.networks(ctx, server)
	for _, n := range list {
		if e := d.call(ctx, "DELETE", "/networks/"+n.ID, nil, nil, nil); !isStatus(e, http.StatusNotFound) {
			err = errors.Join(err, e)
		}
	}
	return err
}

func (d *Docker) Logs(ctx context.Context, id string, since time.Time, each func(wire.Chunk)) error {
	q := url.Values{"follow": {"1"}, "stdout": {"1"}, "stderr": {"1"}, "timestamps": {"1"}}
	if since.IsZero() {
		q.Set("tail", strconv.Itoa(logTail))
	} else {
		q.Set("since", fmt.Sprintf("%d.%09d", since.Unix(), since.Nanosecond()))
	}
	resp, err := d.open(ctx, "GET", containerPath(id, "logs"), q, nil, nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	return demux(resp.Body, each)
}

func (d *Docker) Wait(ctx context.Context, id string) (int, error) {
	var out struct{ StatusCode int }
	err := d.call(ctx, "POST", containerPath(id, "wait"), nil, nil, &out)
	return out.StatusCode, err
}

// Stats takes a second or two: Docker compares two samples.
func (d *Docker) Stats(ctx context.Context, id string) (cpu float64, memory int64, err error) {
	type sample struct {
		CPUUsage struct {
			Total uint64 `json:"total_usage"`
		} `json:"cpu_usage"`
		System uint64 `json:"system_cpu_usage"`
		Online int    `json:"online_cpus"`
	}
	var s struct {
		CPU    sample `json:"cpu_stats"`
		Before sample `json:"precpu_stats"`
		Memory struct {
			Usage int64            `json:"usage"`
			Stats map[string]int64 `json:"stats"`
		} `json:"memory_stats"`
	}
	if err := d.call(ctx, "GET", containerPath(id, "stats"), url.Values{"stream": {"0"}}, nil, &s); err != nil {
		return 0, 0, err
	}
	if used, all := float64(s.CPU.CPUUsage.Total)-float64(s.Before.CPUUsage.Total), float64(s.CPU.System)-float64(s.Before.System); used > 0 && all > 0 {
		cpu = math.Round(used/all*float64(s.CPU.Online)*100) / 100
	}
	cache, ok := s.Memory.Stats["inactive_file"] // cgroup v2
	if !ok {
		cache = s.Memory.Stats["total_inactive_file"] // cgroup v1
	}
	return cpu, max(0, s.Memory.Usage-cache), nil
}

// Stdin attaches to the input only, writes and leaves. The input of the
// container stays open (StdinOnce is off).
func (d *Docker) Stdin(ctx context.Context, id string, data []byte) error {
	h := http.Header{"Connection": {"Upgrade"}, "Upgrade": {"tcp"}}
	resp, err := d.open(ctx, "POST", containerPath(id, "attach"), url.Values{"stream": {"1"}, "stdin": {"1"}}, nil, h)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	w, ok := resp.Body.(io.Writer)
	if resp.StatusCode != http.StatusSwitchingProtocols || !ok {
		return fmt.Errorf("docker: attach answered %s", resp.Status)
	}
	_, err = w.Write(data)
	return err
}
