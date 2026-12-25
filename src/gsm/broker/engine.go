package broker

import (
	"context"
	"errors"
	"io"
	"time"

	"gameservermanager-fygoos/gsm/wire"
)

// Labels put on every container and network of the app.
const (
	labelManaged  = "gsm.managed"
	labelServer   = "gsm.server"
	labelTemplate = "gsm.template" // to stop the game its own way
	labelRole     = "gsm.role"     // game | install
	roleGame      = "game"
	roleInstall   = "install"
)

var (
	errNoContainer = errors.New("no such container")
	errPortInUse   = errors.New("port already allocated")
)

// Engine runs containers. Docker is the real one; tests use a fake.
type Engine interface {
	Info(ctx context.Context) (EngineInfo, error)
	HasImage(ctx context.Context, image string) (bool, error)
	// Pull downloads an image named by its digest; progress gets the bytes of the
	// layers known so far.
	Pull(ctx context.Context, image string, progress func(done, total int64)) error
	Create(ctx context.Context, c Spec) (id string, err error)
	Start(ctx context.Context, id string) error
	// Stop sends SIGTERM, then SIGKILL after grace (at once when it is 0).
	Stop(ctx context.Context, id string, grace time.Duration) error
	Remove(ctx context.Context, id string) error // nil when already gone
	Inspect(ctx context.Context, id string) (Container, error)
	List(ctx context.Context) ([]Container, error) // only those with our label
	// Network returns the network of a server, made if needed.
	Network(ctx context.Context, server string) (id string, err error)
	// Networks names the networks of ours.
	Networks(ctx context.Context) ([]string, error)
	// RemoveNetworks removes the network of a server, or of all when it is "".
	RemoveNetworks(ctx context.Context, server string) error
	// Logs calls each with the output since a time, until the container stops,
	// the connection ends or ctx is done.
	Logs(ctx context.Context, id string, since time.Time, each func(wire.Chunk)) error
	// Wait returns the exit code once the container has stopped.
	Wait(ctx context.Context, id string) (int, error)
	// Stats returns the cores in use and the memory in bytes, page cache left out.
	Stats(ctx context.Context, id string) (cpu float64, memory int64, err error)
	Stdin(ctx context.Context, id string, data []byte) error
}

type EngineInfo struct {
	Version  string
	Arch     string // Go names: amd64, arm64
	CPUs     float64
	MemoryMB int64
}

type Container struct {
	ID        string
	Server    string
	Template  string
	Role      string
	Running   bool
	ExitCode  int
	OOMKilled bool
	StartedAt time.Time
}

// Spec is all that the broker decides about a container. What never changes
// (capabilities, privileges, mounts besides Folder) has no field here: see
// createBody.
type Spec struct {
	Name     string
	Server   string
	Template string
	Role     string
	Image    string
	Script   string // run by sh -c; values come as environment variables
	Env      map[string]string
	Folder   string // the server's folder on the host, the only mount
	Network  string // the server's own network
	UID, GID int
	MemoryMB int64
	CPUs     float64
	Ports    []PortBinding
}

type PortBinding struct {
	Port  int    // the same inside and outside
	Proto string // tcp | udp
}

// readAllLimited keeps a broken peer from filling the memory.
func readAllLimited(r io.Reader) ([]byte, error) { return io.ReadAll(io.LimitReader(r, 4<<20)) }
