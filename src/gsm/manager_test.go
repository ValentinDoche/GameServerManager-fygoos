package gsm

import (
	"errors"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestAServerIsInstalledStartedStoppedAndDeleted(t *testing.T) {
	f, dir := newFake(), t.TempDir()
	m := startManager(t, dir, f)
	id := newServer(t, m, 3979)
	if f.left() != 0 {
		t.Fatal("the install container is still there")
	}
	start(t, m, id)
	wantCode(t, m.Start(t.Context(), id), CodeWrongState)
	wantCode(t, m.Delete(t.Context(), id), CodeMustStop)
	if err := m.Command(t.Context(), id, "ping"); err != nil {
		t.Fatal(err)
	}
	if err := m.Stop(id, true); err != nil {
		t.Fatal(err)
	}
	if v := waitState(t, m, id, Stopped); v.ExitCode == nil || *v.ExitCode != 0 {
		t.Errorf("exit code %v, want 0", v.ExitCode)
	}
	c, _ := m.console(id)
	if got := texts(c); !strings.Contains(got, "input:ping\nstdout:pong\n") {
		t.Errorf("console:\n%s", got)
	}
	if err := m.Delete(t.Context(), id); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "servers", id)); !os.IsNotExist(err) {
		t.Error("the folder is still there")
	}
	if f.left() != 0 {
		t.Error("the container is still there")
	}
}

func TestAnExitNobodyAskedForIsACrashAndKeepsItsCode(t *testing.T) {
	f, dir := newFake(), t.TempDir()
	m := startManager(t, dir, f)
	id := newServer(t, m, 3979)
	for range 2 { // the second time after a restart of the app
		start(t, m, id)
		m.Command(t.Context(), id, "die")
		if v := waitState(t, m, id, Crashed); v.ExitCode == nil || *v.ExitCode != 3 {
			t.Errorf("exit code %v, want 3", v.ExitCode)
		}
		m.Close()
		m = startManager(t, dir, f)
		waitState(t, m, id, Crashed)
	}
}

func TestTheStopCommandTypedInTheConsoleIsNotACrash(t *testing.T) {
	m := startManager(t, t.TempDir(), newFake())
	id := newServer(t, m, 3979)
	start(t, m, id)
	if err := m.Command(t.Context(), id, "quit"); err != nil {
		t.Fatal(err)
	}
	waitState(t, m, id, Stopped)
}

func TestAGameThatIgnoresItsStopCommandIsKilled(t *testing.T) {
	f := newFake()
	f.deaf = true
	m := startManager(t, t.TempDir(), f)
	m.opt.Templates[0].Stop.GraceSeconds = 0
	id := newServer(t, m, 3979)
	start(t, m, id)
	if err := m.Stop(id, true); err != nil {
		t.Fatal(err)
	}
	if v := waitState(t, m, id, Stopped); *v.ExitCode != 143 {
		t.Errorf("exit code %d, want 143", *v.ExitCode)
	}
}

func TestARestartGetsANewContainer(t *testing.T) {
	f := newFake()
	m := startManager(t, t.TempDir(), f)
	id := newServer(t, m, 3979)
	start(t, m, id)
	old := f.game(t, id).ID
	if err := m.Restart(id); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool {
		c, err := f.Inspect(t.Context(), old)
		v, _ := m.Server(id)
		return err != nil && !c.Running && v.State == Running
	})
}

func TestAnotherRunOfTheAppFindsItsServers(t *testing.T) {
	f, dir := newFake(), t.TempDir()
	m := startManager(t, dir, f)
	running, stopped, lost := newServer(t, m, 4001), newServer(t, m, 4002), newServer(t, m, 4003)
	start(t, m, running)
	start(t, m, lost)
	m.Close()
	if !f.game(t, running).Running {
		t.Fatal("closing the app stopped a game")
	}
	f.Remove(t.Context(), f.game(t, lost).ID)

	m = startManager(t, dir, f)
	waitState(t, m, running, Running)
	waitState(t, m, stopped, Stopped)
	waitState(t, m, lost, Crashed)
	if err := m.Command(t.Context(), running, "ping"); err != nil {
		t.Fatal(err)
	}
	c, _ := m.console(running)
	waitFor(t, func() bool {
		got := texts(c)
		return strings.Contains(got, "GSM: server ready") && strings.Contains(got, "pong")
	})
	if err := m.Stop(running, true); err != nil {
		t.Fatal(err)
	}
}

func TestAContainerOfNoKnownServerIsLeftAlone(t *testing.T) {
	f := newFake()
	if _, err := f.Create(t.Context(), Spec{Name: "x", Server: newID(), Role: roleGame, Folder: t.TempDir(), UID: 1, MemoryMB: 1, CPUs: 1}); err != nil {
		t.Fatal(err)
	}
	startManager(t, t.TempDir(), f)
	if f.left() != 1 {
		t.Error("it was removed")
	}
}

func TestAFailedInstallationSaysWhyAndCanBeDeleted(t *testing.T) {
	for want, breaks := range map[Code]func(*fakeEngine){
		CodePull:    func(f *fakeEngine) { f.pullErr = errors.New("no network") },
		CodeInstall: func(f *fakeEngine) { f.installRC = 1 },
	} {
		f, dir := newFake(), t.TempDir()
		breaks(f)
		m := startManager(t, dir, f)
		id := create(t, m, CreateRequest{})
		for range 2 { // the second time after a restart of the app
			if v := waitState(t, m, id, Failed); v.Error.Code != want {
				t.Errorf("code %s, want %s", v.Error.Code, want)
			}
			wantCode(t, m.Start(t.Context(), id), CodeWrongState)
			m.Close()
			m = startManager(t, dir, f)
		}
		if err := m.Delete(t.Context(), id); err != nil {
			t.Error(err)
		}
	}
}

func TestDeletingDuringTheInstallationCancelsIt(t *testing.T) {
	f := newFake()
	f.installing = make(chan struct{})
	defer close(f.installing)
	m := startManager(t, t.TempDir(), f)
	id := create(t, m, CreateRequest{})
	waitFor(t, func() bool { return f.left() == 1 })
	if err := m.Delete(t.Context(), id); err != nil {
		t.Fatal(err)
	}
	if f.left() != 0 || len(m.Servers()) != 0 {
		t.Error("something is left")
	}
}

func TestTheLimitsChosenByTheUserReachTheContainer(t *testing.T) {
	f := newFake()
	m := startManager(t, t.TempDir(), f)
	id := create(t, m, CreateRequest{CPUs: new(1.5), MemoryMB: new(int64(300)), DiskMB: new(int64(900))})
	waitState(t, m, id, Stopped)
	start(t, m, id)
	f.mu.Lock()
	for _, c := range f.containers {
		if c.spec.CPUs != 1.5 || c.spec.MemoryMB != 300 {
			t.Errorf("%+v", c.spec)
		}
	}
	f.mu.Unlock()
	waitFor(t, func() bool {
		v, _ := m.Server(id)
		return v.DiskMB == 900 && v.Usage.CPU != nil && *v.Usage.CPU == 0.5 && *v.Usage.MemoryMB == 100
	})
}

// fill writes a sparse file: its size counts, not what it takes on the disk.
func fill(t *testing.T, dir, id string, mb int64) string {
	t.Helper()
	path := filepath.Join(dir, "servers", id, "big")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(path, mb<<20); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestAServerOverItsStorageLimitIsStoppedAndSaysSo(t *testing.T) {
	f, dir := newFake(), t.TempDir()
	m := startManager(t, dir, f)
	id := create(t, m, CreateRequest{DiskMB: new(int64(800))})
	waitState(t, m, id, Stopped)
	start(t, m, id)
	big := fill(t, dir, id, 801)
	v := waitState(t, m, id, DiskFull)
	if v.Error == nil || v.Error.Code != CodeDiskFull || *v.ExitCode != 0 {
		t.Errorf("%+v, exit code %v", v.Error, v.ExitCode)
	}
	wantCode(t, m.Start(t.Context(), id), CodeDiskFull)
	m.Close()
	m = startManager(t, dir, f)
	waitState(t, m, id, DiskFull)
	os.Remove(big)
	start(t, m, id)
}

func TestAnInstallationOverTheStorageLimitIsCancelled(t *testing.T) {
	f, dir := newFake(), t.TempDir()
	f.installing = make(chan struct{})
	defer close(f.installing)
	m := startManager(t, dir, f)
	id := create(t, m, CreateRequest{DiskMB: new(int64(800))})
	waitFor(t, func() bool { return f.left() == 1 })
	fill(t, dir, id, 801)
	if v := waitState(t, m, id, Failed); v.Error.Code != CodeDiskFull {
		t.Errorf("code %s", v.Error.Code)
	}
	if f.left() != 0 {
		t.Error("the install container is still there")
	}
}

func TestABadNewServerIsRefused(t *testing.T) {
	m := startManager(t, t.TempDir(), newFake())
	newServer(t, m, 3979)
	mb := func(n int64) *int64 { return &n }
	ok := func() CreateRequest {
		return CreateRequest{Name: "Test", Template: "openttd", Ports: map[string]int{"SERVER_PORT": 4000}}
	}
	for name, c := range map[string]struct {
		want   Code
		change func(*CreateRequest)
	}{
		"unknown game":        {CodeUnknownGame, func(q *CreateRequest) { q.Template = "../x" }},
		"no name":             {CodeBadName, func(q *CreateRequest) { q.Name = "" }},
		"markup in the name":  {CodeBadName, func(q *CreateRequest) { q.Name = "<b>x" }},
		"long name":           {CodeBadName, func(q *CreateRequest) { q.Name = strings.Repeat("x", 41) }},
		"shell in a variable": {CodeBadVariable, func(q *CreateRequest) { q.Variables = map[string]string{"SERVER_NAME": "$(id)"} }},
		"newline":             {CodeBadVariable, func(q *CreateRequest) { q.Variables = map[string]string{"SERVER_NAME": "a\n"} }},
		"unknown variable":    {CodeBadVariable, func(q *CreateRequest) { q.Variables = map[string]string{"LD_PRELOAD": "x"} }},
		"low port":            {CodeBadPort, func(q *CreateRequest) { q.Ports["SERVER_PORT"] = 80 }},
		"unknown port":        {CodeBadPort, func(q *CreateRequest) { q.Ports["OTHER"] = 5000 }},
		"port of another":     {CodePortTaken, func(q *CreateRequest) { q.Ports = nil }},
		"CPU over the host":   {CodeBadCPU, func(q *CreateRequest) { q.CPUs = new(4.1) }},
		"CPU zero":            {CodeBadCPU, func(q *CreateRequest) { q.CPUs = new(0.0) }},
		"CPU not a number":    {CodeBadCPU, func(q *CreateRequest) { q.CPUs = new(math.NaN()) }},
		"memory over":         {CodeBadMemory, func(q *CreateRequest) { q.MemoryMB = mb(4097) }},
		"memory under":        {CodeBadMemory, func(q *CreateRequest) { q.MemoryMB = mb(127) }},
		"memory negative":     {CodeBadMemory, func(q *CreateRequest) { q.MemoryMB = mb(-1) }},
		"disk over":           {CodeBadDisk, func(q *CreateRequest) { q.DiskMB = mb(10001) }},
		"disk under":          {CodeBadDisk, func(q *CreateRequest) { q.DiskMB = mb(767) }},
		"disk overflow":       {CodeBadDisk, func(q *CreateRequest) { q.DiskMB = mb(math.MaxInt64) }},
	} {
		t.Run(name, func(t *testing.T) {
			q := ok()
			c.change(&q)
			_, err := m.Create(t.Context(), q)
			wantCode(t, err, c.want)
		})
	}
	m.opt.PortFree = func(b PortBinding) bool { return b.Proto != "udp" }
	_, err := m.Create(t.Context(), ok())
	wantCode(t, err, CodePortTaken)
	if n := len(m.Servers()); n != 1 {
		t.Errorf("%d servers, want 1", n)
	}
}

func TestNothingIsCreatedWithoutTheEngine(t *testing.T) {
	f := newFake()
	m := startManager(t, t.TempDir(), f)
	f.mu.Lock()
	f.down = errors.New("connection refused")
	f.mu.Unlock()
	_, err := m.Create(t.Context(), CreateRequest{Name: "Test", Template: "openttd"})
	wantCode(t, err, CodeNoEngine)
}

func TestABadCommandIsRefused(t *testing.T) {
	m := startManager(t, t.TempDir(), newFake())
	id := newServer(t, m, 3979)
	wantCode(t, m.Command(t.Context(), id, "ping"), CodeWrongState)
	for _, text := range []string{"", "  ", "a\nquit", "a\x00", "\x1b[2J", strings.Repeat("x", 513)} {
		wantCode(t, m.Command(t.Context(), id, text), CodeBadCommand)
	}
}

func TestASymlinkInsteadOfTheFolderIsNeverFollowed(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks need rights on Windows")
	}
	dir, outside := t.TempDir(), t.TempDir()
	keep := filepath.Join(outside, "keep")
	if err := os.WriteFile(keep, make([]byte, 2<<20), 0o600); err != nil {
		t.Fatal(err)
	}
	m := startManager(t, dir, newFake())
	id := newServer(t, m, 3979)
	folder := filepath.Join(dir, "servers", id)

	// A link inside the folder does not count and goes; its target stays.
	os.Symlink(outside, filepath.Join(folder, "link"))
	other := newID()
	os.Rename(folder, filepath.Join(dir, "servers", other))
	if n, err := m.store.size(other); n != 0 || err != nil {
		t.Errorf("size %d, %v", n, err)
	}
	if err := m.store.removeFolder(other); err != nil {
		t.Fatal(err)
	}
	// The folder itself is a link: refused, to start and to delete.
	os.Symlink(outside, folder)
	wantCode(t, m.Start(t.Context(), id), CodeStart)
	wantCode(t, m.Delete(t.Context(), id), CodeDelete)
	wantCode(t, m.Start(t.Context(), id), CodeWrongState)
	if _, err := os.Stat(keep); err != nil {
		t.Error("a file outside was deleted")
	}
}

func TestOnlyOurIDsNameAFolder(t *testing.T) {
	s, err := openStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"", ".", "..", "../x", "/etc", "0123456789ABCDEF", "0123456789abcdef/.."} {
		if _, err := s.folder(id); err == nil {
			t.Errorf("%q accepted", id)
		}
		if err := s.removeFolder(id); err == nil {
			t.Errorf("%q deleted", id)
		}
	}
}

func TestABrokenListOfServersIsNotOverwritten(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "servers.json")
	for _, content := range []string{"{", `[{"id":"../../etc"}]`} {
		os.WriteFile(path, []byte(content), 0o600)
		if _, err := New(Options{DataDir: dir, Engine: newFake(), GameUID: 1}); err == nil {
			t.Error("accepted")
		}
		if b, _ := os.ReadFile(path); string(b) != content {
			t.Error("overwritten")
		}
	}
}

func TestNothingIsDeletedBeforeTheRunningServersAreKnown(t *testing.T) {
	f, dir := newFake(), t.TempDir()
	m := startManager(t, dir, f)
	id := newServer(t, m, 3979)
	start(t, m, id)
	m.Close()

	// The app starts while Docker does not answer: the server looks stopped.
	m, err := New(Options{DataDir: dir, Engine: f, GameUID: 64200, Retry: 5 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Close)
	wantCode(t, m.Delete(t.Context(), id), CodeNoEngine)
	if _, err := os.Stat(filepath.Join(dir, "servers", id)); err != nil {
		t.Error("the folder of a running server was deleted")
	}
	m.Run(t.Context())
	waitState(t, m, id, Running)
	wantCode(t, m.Delete(t.Context(), id), CodeMustStop)
}

func TestARunningContainerTheAppLostIsFoundBeforeTheFolderIsDeleted(t *testing.T) {
	f, dir := newFake(), t.TempDir()
	m := startManager(t, dir, f)
	id := newServer(t, m, 3979)
	folder := filepath.Join(dir, "servers", id)
	lost, _ := f.Create(t.Context(), Spec{Name: "gsm." + id, Server: id, Role: roleGame, Folder: folder, UID: 1, MemoryMB: 1, CPUs: 1})
	f.Start(t.Context(), lost)
	wantCode(t, m.Delete(t.Context(), id), CodeMustStop)
	if _, err := os.Stat(folder); err != nil {
		t.Error("the folder of a running server was deleted")
	}
	waitState(t, m, id, Running) // so that the user can stop it
	if err := m.Stop(id, true); err != nil {
		t.Fatal(err)
	}
	if err := m.Delete(t.Context(), id); err != nil {
		t.Fatal(err)
	}
	if f.left() != 0 {
		t.Error("a container is left")
	}
}

func TestNothingIsDeletedWhileTheEngineIsDown(t *testing.T) {
	f, dir := newFake(), t.TempDir()
	m := startManager(t, dir, f)
	id := newServer(t, m, 3979)
	f.mu.Lock()
	f.down = errors.New("connection refused")
	f.mu.Unlock()
	wantCode(t, m.Delete(t.Context(), id), CodeNoEngine)
	if _, err := os.Stat(filepath.Join(dir, "servers", id)); err != nil {
		t.Error("the folder was deleted")
	}
	waitState(t, m, id, Stopped)
}

// ordinary skips a test about file rights: they don't stop root, nor Windows.
func ordinary(t *testing.T) {
	if os.Geteuid() <= 0 {
		t.Skip("needs an ordinary user on Linux")
	}
}

func TestAGameCannotPreventItsDeletionWithFileRights(t *testing.T) {
	ordinary(t)
	dir, outside := t.TempDir(), t.TempDir()
	m := startManager(t, dir, newFake())
	id := newServer(t, m, 3979)
	folder := filepath.Join(dir, "servers", id)
	deep := filepath.Join(folder, "a", "b", "c")
	if err := errors.Join(os.MkdirAll(deep, 0o700), os.WriteFile(filepath.Join(deep, "x"), nil, 0), os.Chmod(outside, 0o500),
		os.Symlink(outside, filepath.Join(folder, "a", "link")), os.Symlink(outside, filepath.Join(folder, "link"))); err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{deep, filepath.Dir(deep), filepath.Join(folder, "a"), folder} {
		if err := os.Chmod(d, 0); err != nil {
			t.Fatal(err)
		}
	}
	if err := m.Delete(t.Context(), id); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(folder); !os.IsNotExist(err) {
		t.Errorf("the folder is still there: %v", err)
	}
	if fi, err := os.Stat(outside); err != nil || fi.Mode().Perm() != 0o500 {
		t.Errorf("the target of a link was changed: %v, %v", fi, err)
	}
}

func TestAServerHalfDeletedCannotBeStartedButCanBeDeletedAgain(t *testing.T) {
	ordinary(t)
	f, dir := newFake(), t.TempDir()
	m := startManager(t, dir, f)
	id := newServer(t, m, 3979)
	servers := filepath.Join(dir, "servers")
	os.Chmod(servers, 0o500) // the content goes, the folder can't
	defer os.Chmod(servers, 0o700)
	wantCode(t, m.Delete(t.Context(), id), CodeDelete)
	for range 2 { // the second time after a restart of the app
		if v, _ := m.Server(id); v.State != "delete_failed" || v.Error == nil || v.Error.Code != CodeDelete {
			t.Errorf("state %s, %+v", v.State, v.Error)
		}
		wantCode(t, m.Start(t.Context(), id), CodeWrongState)
		m.Close()
		m = startManager(t, dir, f)
	}
	os.Chmod(servers, 0o700)
	if err := m.Delete(t.Context(), id); err != nil {
		t.Fatal(err)
	}
}

func TestALockedFolderDoesNotHideAServerOverItsStorageLimit(t *testing.T) {
	ordinary(t)
	dir := t.TempDir()
	m := startManager(t, dir, newFake())
	id := create(t, m, CreateRequest{DiskMB: new(int64(800))})
	waitState(t, m, id, Stopped)
	fill(t, dir, id, 801)
	if err := os.Mkdir(filepath.Join(dir, "servers", id, "locked"), 0); err != nil {
		t.Fatal(err)
	}
	wantCode(t, m.Start(t.Context(), id), CodeDiskFull)
}
