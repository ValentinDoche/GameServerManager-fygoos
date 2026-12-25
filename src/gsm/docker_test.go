package gsm

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func dockerAt(t *testing.T, h http.HandlerFunc) *Docker {
	t.Helper()
	s := httptest.NewServer(h)
	t.Cleanup(s.Close)
	return newDocker(func(ctx context.Context) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, "tcp", s.Listener.Addr().String())
	})
}

func TestEveryContainerIsHardenedInTheRequestToDocker(t *testing.T) {
	folder := t.TempDir()
	for _, role := range []string{roleGame, roleInstall} {
		var sent map[string]any
		d := dockerAt(t, func(w http.ResponseWriter, r *http.Request) {
			if r.Method != "POST" || r.URL.Path != "/containers/create" || r.URL.Query().Get("name") != "gsm.x" {
				t.Errorf("unexpected %s %s", r.Method, r.URL)
			}
			json.NewDecoder(r.Body).Decode(&sent)
			w.WriteHeader(http.StatusCreated)
			io.WriteString(w, `{"Id":"abc","Warnings":[]}`)
		})
		id, err := d.Create(t.Context(), Spec{Name: "gsm.x", Server: "s1", Role: role, Image: "img", Script: "true", Env: map[string]string{"A": "1"},
			Folder: folder, UID: 64200, MemoryMB: 512, CPUs: 1.5, Ports: []PortBinding{{3979, "tcp"}, {3979, "udp"}}})
		if err != nil || id != "abc" {
			t.Fatalf("%q, %v", id, err)
		}
		port := []any{map[string]any{"HostIp": "", "HostPort": "3979"}}
		// The whole request: a new field has to be written here on purpose.
		want := map[string]any{
			"Image": "img", "Entrypoint": []any{"/bin/sh", "-c", "true"}, "Cmd": []any{}, "Env": []any{"A=1"},
			"User": "64200:64200", "WorkingDir": "/data",
			"Labels":       map[string]any{"gsm.managed": "true", "gsm.server": "s1", "gsm.role": role},
			"ExposedPorts": map[string]any{"3979/tcp": map[string]any{}, "3979/udp": map[string]any{}},
			"OpenStdin":    true, "StdinOnce": false, "Tty": false,
			"HostConfig": map[string]any{
				"CapDrop": []any{"ALL"}, "SecurityOpt": []any{"no-new-privileges"}, "Privileged": false, "ReadonlyRootfs": true, "Init": true,
				"PidsLimit": 256., "Memory": 512. * 1024 * 1024, "MemorySwap": 512. * 1024 * 1024, "NanoCpus": 1.5e9,
				"NetworkMode": "bridge", "IpcMode": "private",
				"Mounts":        []any{map[string]any{"Type": "bind", "Source": folder, "Target": "/data", "ReadOnly": false}},
				"Tmpfs":         map[string]any{"/tmp": "rw,noexec,nosuid,nodev,size=64m,mode=1777"},
				"PortBindings":  map[string]any{"3979/tcp": port, "3979/udp": port},
				"RestartPolicy": map[string]any{"Name": "no"},
				"LogConfig":     map[string]any{"Type": "json-file", "Config": map[string]any{"max-size": "10m", "max-file": "2"}},
			},
		}
		if !reflect.DeepEqual(sent, want) {
			a, _ := json.MarshalIndent(sent, "", " ")
			b, _ := json.MarshalIndent(want, "", " ")
			t.Errorf("%s: sent\n%s\nwant\n%s", role, a, b)
		}
	}
}

func TestAContainerAsRootOrWithTheWholeDiskOrWithoutLimitsIsNeverAskedFor(t *testing.T) {
	ok := Spec{Folder: t.TempDir(), UID: 1, MemoryMB: 1, CPUs: 1}
	if _, err := createBody(ok); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(*Spec){
		"root":      func(c *Spec) { c.UID = 0 },
		"no uid":    func(c *Spec) { c.UID = -1 },
		"relative":  func(c *Spec) { c.Folder = "servers/x" },
		"disk":      func(c *Spec) { c.Folder = filepath.VolumeName(ok.Folder) + string(filepath.Separator) },
		"no memory": func(c *Spec) { c.MemoryMB = 0 },
		"no CPU":    func(c *Spec) { c.CPUs = 0 },
	} {
		c := ok
		change(&c)
		if _, err := createBody(c); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
}

func TestAPullReportsItsProgressAndTheErrorInItsStream(t *testing.T) {
	d := dockerAt(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("fromImage") != "debian:trixie-slim" {
			t.Errorf("unexpected %s", r.URL)
		}
		io.WriteString(w, `{"status":"Downloading","id":"a","progressDetail":{"current":10,"total":100}}
{"status":"Downloading","id":"b","progressDetail":{"current":5,"total":50}}
{"status":"Extracting","id":"a","progressDetail":{"current":1,"total":999}}
{"status":"Pull complete","id":"a","progressDetail":{}}
{"error":"no space left"}`)
	})
	var got [][2]int64
	err := d.Pull(t.Context(), "debian:trixie-slim", func(done, total int64) { got = append(got, [2]int64{done, total}) })
	if err == nil || err.Error() != "no space left" {
		t.Errorf("error %v", err)
	}
	if want := [][2]int64{{10, 100}, {15, 150}, {105, 150}}; !reflect.DeepEqual(got, want) {
		t.Errorf("progress %v, want %v", got, want)
	}
}

func TestStatsGiveCoresAndMemoryWithoutThePageCache(t *testing.T) {
	d := dockerAt(t, func(w http.ResponseWriter, _ *http.Request) {
		io.WriteString(w, `{"cpu_stats":{"cpu_usage":{"total_usage":300},"system_cpu_usage":2000,"online_cpus":8},
"precpu_stats":{"cpu_usage":{"total_usage":100},"system_cpu_usage":1000},"memory_stats":{"usage":1000,"stats":{"inactive_file":400}}}`)
	})
	if cpu, memory, err := d.Stats(t.Context(), "x"); cpu != 1.6 || memory != 600 || err != nil {
		t.Errorf("%v cores, %d bytes, %v", cpu, memory, err)
	}
}

func frame(stream byte, data string) []byte {
	return append(binary.BigEndian.AppendUint32([]byte{stream, 0, 0, 0}, uint32(len(data))), data...)
}

func TestTheTwoOutputsOfAContainerAreTakenApart(t *testing.T) {
	var b bytes.Buffer
	b.Write(frame(1, "2026-01-02T03:04:05.6Z hello "))
	b.Write(frame(2, "2026-01-02T03:04:06Z oops\n"))
	b.Write(frame(1, "world\n"))
	c := NewConsole()
	if err := demux(&b, func(ch Chunk) { c.Write(ch) }); err != nil {
		t.Fatal(err)
	}
	if got := texts(c); got != "stderr:oops\nstdout:hello world\n" {
		t.Errorf("%q", got)
	}
}

func TestABrokenOutputIsAnErrorAndNotAHugeAllocation(t *testing.T) {
	for _, in := range [][]byte{[]byte("plain text, no header"), {1, 0, 0, 0, 255, 255, 255, 255, 'x'}, {1, 0}} {
		if err := demux(bytes.NewReader(in), func(Chunk) {}); err == nil {
			t.Errorf("%q accepted", in)
		}
	}
}

// TestDockerForReal needs GSM_LIVE=1, a Docker socket and a user who may use it.
func TestDockerForReal(t *testing.T) {
	if os.Getenv("GSM_LIVE") != "1" {
		t.Skip("GSM_LIVE=1 not set")
	}
	d := NewDocker("/var/run/docker.sock")
	const image = "debian:trixie-slim"
	if err := d.Pull(t.Context(), image, func(int64, int64) {}); err != nil {
		t.Fatal(err)
	}
	id, err := d.Create(t.Context(), Spec{Name: "gsm.test." + newID(), Server: "test", Role: "test", Image: image, UID: 64200, MemoryMB: 64, CPUs: 0.5, Folder: t.TempDir(),
		Script: `id -u; grep CapEff /proc/self/status; touch /x 2>&1; while read l; do echo "got $l" >&2; [ "$l" = end ] && exit 7; done`})
	if err != nil {
		t.Fatal(err)
	}
	defer d.Remove(context.Background(), id)
	if err := d.Start(t.Context(), id); err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"one\n", "two\nend\n"} { // two attaches: the input survives the first
		if err := d.Stdin(t.Context(), id, []byte(s)); err != nil {
			t.Fatal(err)
		}
	}
	c := NewConsole()
	if err := d.Logs(t.Context(), id, time.Time{}, func(ch Chunk) { c.Write(ch) }); err != nil {
		t.Fatal(err)
	}
	if code, err := d.Wait(t.Context(), id); code != 7 || err != nil {
		t.Errorf("exit %d, %v", code, err)
	}
	got := texts(c)
	for _, want := range []string{"stdout:64200\n", "CapEff:\t0000000000000000\n", "Read-only file system", "stderr:got one\nstderr:got two\nstderr:got end\n"} {
		if !strings.Contains(got, want) {
			t.Errorf("%q missing in\n%s", want, got)
		}
	}
}
