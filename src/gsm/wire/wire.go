// Package wire is what the web server and the broker say to each other: ids,
// requests, answers and codes. Both sides check requests with the same code, each
// for itself: the broker does not trust the web server. See ../BROKER.md.
package wire

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
	"time"
	"unicode"
)

const (
	MaxBody    = 16 << 10 // of a request
	MaxCommand = 512      // bytes of a console line
	// HeaderContainer names the container of a log.
	HeaderContainer = "Gsm-Container"
)

var idPattern = regexp.MustCompile(`^[0-9a-f]{16}$`)

func ValidID(id string) bool { return idPattern.MatchString(id) }

func NewID() string {
	b := make([]byte, 8)
	rand.Read(b) //nolint:errcheck // never fails
	return hex.EncodeToString(b)
}

// Install is all that a caller chooses about a server. Images, scripts, paths,
// mounts, networks and Docker options have no field, and an unknown field is an
// error.
type Install struct {
	Template  string            `json:"template"`
	Variables map[string]string `json:"variables"`
	Ports     map[string]int    `json:"ports"` // by the env of the port
	CPUs      float64           `json:"cpu"`   // cores
	MemoryMB  int64             `json:"memory_mb"`
	DiskMB    int64             `json:"disk_mb"`
}

// Input is a line for the console of a game.
type Input struct {
	Line string `json:"line"`
}

// Runtime is Docker and the NAS.
type Runtime struct {
	Version  string  `json:"version"`
	Arch     string  `json:"arch"` // Go names: amd64, arm64
	CPUs     float64 `json:"cpus"`
	MemoryMB int64   `json:"memory_mb"`
	DiskFree *int64  `json:"disk_free_mb,omitempty"` // where the servers are
	DiskMode string  `json:"disk_mode"`              // watched: measured now and then; strict: a quota
}

type Phase string

const (
	Installing   Phase = "installing"
	Stopped      Phase = "stopped"
	Starting     Phase = "starting"
	Running      Phase = "running" // the container runs; whether the game is ready is in its log
	Stopping     Phase = "stopping"
	Removing     Phase = "removing"
	Crashed      Phase = "crashed"
	DiskFull     Phase = "disk_full"
	Failed       Phase = "error"         // the installation failed
	DeleteFailed Phase = "delete_failed" // part of the files may be gone
	Unknown      Phase = "unknown"       // Docker does not answer
)

// Server is the state of a server.
type Server struct {
	ID string `json:"id"`
	Install
	Created     time.Time  `json:"created"`
	Phase       Phase      `json:"phase"`
	Installed   bool       `json:"installed"`
	Failure     Code       `json:"failure,omitempty"`
	Progress    *Progress  `json:"progress,omitempty"`
	Container   string     `json:"container,omitempty"` // the last one, that logs gives
	Started     *time.Time `json:"started,omitempty"`
	ExitCode    *int       `json:"exit_code,omitempty"`
	OutOfMemory bool       `json:"out_of_memory,omitempty"`
	Usage       Usage      `json:"usage"`
}

// Progress is how far an installation is. Total is 0 when it is not known.
type Progress struct {
	Step  string `json:"step"` // pull | install
	Done  int64  `json:"done"`
	Total int64  `json:"total"`
}

// Usage is what a server takes. CPU and memory are only known while it runs.
type Usage struct {
	CPU      *float64 `json:"cpu,omitempty"` // cores
	MemoryMB *int64   `json:"memory_mb,omitempty"`
	DiskMB   int64    `json:"disk_mb"`
}

// Chunk is a piece of output, not always a full line. A log is one JSON object
// per chunk.
type Chunk struct {
	Time   time.Time `json:"time"`
	Stderr bool      `json:"stderr,omitempty"`
	Data   []byte    `json:"data"`
}

// Decode reads one JSON value and nothing else: no unknown field, nothing after.
func Decode(r io.Reader, v any) error {
	dec := json.NewDecoder(r)
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return Fail(CodeBadRequest, err)
	}
	if _, err := dec.Token(); err != io.EOF {
		return Fail(CodeBadRequest, errors.New("something after the JSON"))
	}
	return nil
}

// ValidCommand accepts one line of text.
func ValidCommand(text string) bool {
	return strings.TrimSpace(text) != "" && len(text) <= MaxCommand && !HasControl(text)
}

func HasControl(s string) bool { return strings.ContainsFunc(s, unicode.IsControl) }

// Code names an error. What Go says about it only goes to the log.
type Code string

const (
	CodeBadRequest     Code = "bad_request"
	CodeNotFound       Code = "not_found"
	CodeUnknownGame    Code = "unknown_template"
	CodeBadVariable    Code = "bad_variable"
	CodeBadPort        Code = "bad_port"
	CodePortTaken      Code = "port_taken"
	CodeBadCPU         Code = "bad_cpu"
	CodeBadMemory      Code = "bad_memory"
	CodeBadDisk        Code = "bad_disk"
	CodeOverCPU        Code = "over_cpu" // with what the other servers were promised
	CodeOverMemory     Code = "over_memory"
	CodeInstallMemory  Code = "install_memory" // enough to run it, not to install it now
	CodeOverDisk       Code = "over_disk"
	CodeTooMany        Code = "too_many_servers"
	CodeDiskFull       Code = "disk_full"
	CodeBadCommand     Code = "bad_command"
	CodeWrongState     Code = "wrong_state"
	CodeMustStop       Code = "must_stop"
	CodeNoEngine       Code = "engine_unavailable"
	CodeArch           Code = "unsupported_arch"
	CodePull           Code = "pull_failed"
	CodeInstall        Code = "install_failed"
	CodeInterrupted    Code = "install_interrupted"
	CodeStart          Code = "start_failed"
	CodeStop           Code = "stop_failed"
	CodeDelete         Code = "delete_failed"
	CodeCommandNotSent Code = "command_failed"
	CodeBusy           Code = "busy"
	CodeInternal       Code = "internal"
)

// Error is a failure with a code for the UI and a cause for the log.
type Error struct {
	Code  Code
	Cause error
}

func (e *Error) Error() string {
	if e.Cause != nil {
		return string(e.Code) + ": " + e.Cause.Error()
	}
	return string(e.Code)
}

func (e *Error) Unwrap() error { return e.Cause }

func Fail(code Code, cause error) *Error { return &Error{code, cause} }

func Failf(code Code, format string, args ...any) *Error {
	return &Error{code, fmt.Errorf(format, args...)}
}

// CodeOf returns the code of err; anything without one is internal.
func CodeOf(err error) Code {
	var e *Error
	if errors.As(err, &e) {
		return e.Code
	}
	return CodeInternal
}
