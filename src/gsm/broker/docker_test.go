package broker

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"gameservermanager-fygoos/gsm/wire"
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

const testDigest = "sha256:0123456789012345678901234567890123456789012345678901234567890123"

var testNet = strings.Repeat("ab", 32)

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
			Template: "g", Network: testNet,
			Folder: folder, UID: 64200, GID: 64201, MemoryMB: 512, CPUs: 1.5, Ports: []PortBinding{{3979, "tcp"}, {3979, "udp"}}})
		if err != nil || id != "abc" {
			t.Fatalf("%q, %v", id, err)
		}
		port := []any{map[string]any{"HostIp": "", "HostPort": "3979"}}
		// The whole request: a new field has to be written here on purpose.
		want := map[string]any{
			"Image": "img", "Entrypoint": []any{"/bin/sh", "-c", "true"}, "Cmd": []any{}, "Env": []any{"A=1"},
			"User": "64200:64201", "WorkingDir": "/data",
			"Labels":       map[string]any{"gsm.managed": "true", "gsm.server": "s1", "gsm.template": "g", "gsm.role": role},
			"ExposedPorts": map[string]any{"3979/tcp": map[string]any{}, "3979/udp": map[string]any{}},
			"OpenStdin":    true, "StdinOnce": false, "Tty": false,
			"HostConfig": map[string]any{
				"CapDrop": []any{"ALL"}, "SecurityOpt": []any{"no-new-privileges"}, "Privileged": false, "ReadonlyRootfs": true, "Init": true,
				"PidsLimit": 256., "Memory": 512. * 1024 * 1024, "MemorySwap": 512. * 1024 * 1024, "NanoCpus": 1.5e9,
				"NetworkMode": testNet, "IpcMode": "private",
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
	ok := Spec{Folder: t.TempDir(), UID: 1, GID: 1, Network: testNet, MemoryMB: 1, CPUs: 1}
	if _, err := createBody(ok); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(*Spec){
		"root":                        func(c *Spec) { c.UID = 0 },
		"root group":                  func(c *Spec) { c.GID = 0 },
		"no network":                  func(c *Spec) { c.Network = "" },
		"host network":                func(c *Spec) { c.Network = "host" },
		"another container's network": func(c *Spec) { c.Network = "container:" + testNet },
		"no uid":                      func(c *Spec) { c.UID = -1 },
		"relative":                    func(c *Spec) { c.Folder = "servers/x" },
		"disk":                        func(c *Spec) { c.Folder = filepath.VolumeName(ok.Folder) + string(filepath.Separator) },
		"no memory":                   func(c *Spec) { c.MemoryMB = 0 },
		"no CPU":                      func(c *Spec) { c.CPUs = 0 },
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
		if r.URL.Query().Get("fromImage") != "debian@"+testDigest {
			t.Errorf("unexpected %s", r.URL)
		}
		io.WriteString(w, `{"status":"Downloading","id":"a","progressDetail":{"current":10,"total":100}}
{"status":"Downloading","id":"b","progressDetail":{"current":5,"total":50}}
{"status":"Extracting","id":"a","progressDetail":{"current":1,"total":999}}
{"status":"Pull complete","id":"a","progressDetail":{}}
{"error":"no space left"}`)
	})
	var got [][2]int64
	err := d.Pull(t.Context(), "debian@"+testDigest, func(done, total int64) { got = append(got, [2]int64{done, total}) })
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
	var got string
	if err := demux(&b, func(c wire.Chunk) { got += fmt.Sprintf("%t:%s", c.Stderr, c.Data) }); err != nil {
		t.Fatal(err)
	}
	if got != "false:hello true:oops\nfalse:world\n" {
		t.Errorf("%q", got)
	}
}

func TestABrokenOutputIsAnErrorAndNotAHugeAllocation(t *testing.T) {
	for _, in := range [][]byte{[]byte("plain text, no header"), {1, 0, 0, 0, 255, 255, 255, 255, 'x'}, {1, 0}} {
		if err := demux(bytes.NewReader(in), func(wire.Chunk) {}); err == nil {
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
	games, err := Templates()
	if err != nil {
		t.Fatal(err)
	}
	image, server := games[0].Images["amd64"], wire.NewID()
	defer d.RemoveNetworks(context.Background(), server)
	network, err := d.Network(t.Context(), server)
	if again, _ := d.Network(t.Context(), server); err != nil || again != network {
		t.Fatal(network, again, err)
	}
	if err := d.Pull(t.Context(), image, func(int64, int64) {}); err != nil {
		t.Fatal(err)
	}
	id, err := d.Create(t.Context(), Spec{Name: "gsm.test." + server, Server: server, Role: "test", Image: image, Network: network, UID: 64200, GID: 64200, MemoryMB: 64, CPUs: 0.5, Folder: t.TempDir(),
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
	var out, errs string
	if err := d.Logs(t.Context(), id, time.Time{}, func(c wire.Chunk) {
		if c.Stderr {
			errs += string(c.Data)
		} else {
			out += string(c.Data)
		}
	}); err != nil {
		t.Fatal(err)
	}
	if code, err := d.Wait(t.Context(), id); code != 7 || err != nil {
		t.Errorf("exit %d, %v", code, err)
	}
	for _, want := range []string{"64200\n", "CapEff:\t0000000000000000\n", "Read-only file system"} {
		if !strings.Contains(out, want) {
			t.Errorf("%q missing in\n%s", want, out)
		}
	}
	if errs != "got one\ngot two\ngot end\n" {
		t.Errorf("%q", errs)
	}
}

func TestAPullMustGiveTheImageOfTheDigest(t *testing.T) {
	for got, good := range map[string]bool{testDigest: true, strings.Replace(testDigest, "0", "1", 1): false} {
		d := dockerAt(t, func(w http.ResponseWriter, r *http.Request) {
			if r.Method == "GET" {
				io.WriteString(w, `{"RepoDigests":["debian@`+got+`"]}`)
			}
		})
		if err := d.Pull(t.Context(), "debian@"+testDigest, func(int64, int64) {}); (err == nil) != good {
			t.Errorf("%s: %v", got, err)
		}
	}
}

func TestContainersAndNetworksWithoutOurLabelAreNeverSeen(t *testing.T) {
	var deleted []string
	d := dockerAt(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "DELETE" {
			deleted = append(deleted, r.URL.Path)
			return
		}
		if f, _ := url.QueryUnescape(r.URL.RawQuery); !strings.Contains(f, `"label":["gsm.managed=true"]`) {
			t.Errorf("no filter in %s", r.URL)
		}
		// An engine that ignores the filter.
		io.WriteString(w, `[{"Id":"other","Name":"other","State":"running","Labels":{"gsm.server":"a"}},
{"Id":"ours","Name":"ours","State":"running","Labels":{"gsm.managed":"true","gsm.server":"a","gsm.role":"game"}}]`)
	})
	list, err := d.List(t.Context())
	if err != nil || len(list) != 1 || list[0].ID != "ours" {
		t.Errorf("%+v, %v", list, err)
	}
	if err := d.RemoveNetworks(t.Context(), ""); err != nil || !reflect.DeepEqual(deleted, []string{"/networks/ours"}) {
		t.Errorf("deleted %q, %v", deleted, err)
	}
}
