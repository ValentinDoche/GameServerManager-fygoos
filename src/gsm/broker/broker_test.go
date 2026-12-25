package broker

import (
	"context"
	"errors"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"gameservermanager-fygoos/gsm/wire"
)

func TestAServerIsInstalledStartedStoppedAndDeleted(t *testing.T) {
	f, dir := newFake(), t.TempDir()
	b, _ := startBroker(t, options(dir, f, &fakeMeter{}))
	id := installed(t, b, 3979)
	wantCode(t, b.Stop(t.Context(), id), wire.CodeWrongState)
	ok(t, b.Start(t.Context(), id))
	c := f.containers[f.game(t, id).ID].spec
	if c.UID != 64200 || c.GID != 64200 || c.MemoryMB != 512 || c.CPUs != 1 || f.networks[c.Network] != id ||
		filepath.Base(c.Folder) != id || c.Env["SERVER_NAME"] != "Test" || c.Env["SERVER_PORT"] != "3979" {
		t.Errorf("%+v", c)
	}
	wantCode(t, b.Start(t.Context(), id), wire.CodeWrongState)
	wantCode(t, b.Remove(t.Context(), id), wire.CodeMustStop)
	wantCode(t, b.DeleteFiles(t.Context(), id), wire.CodeMustStop)
	var log string
	ok(t, b.Input(t.Context(), id, "ping"))
	for deadline := time.Now().Add(10 * time.Second); b.Servers(t.Context())[0].Usage.CPU == nil; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("no figures of a running game")
		}
	}
	ok(t, b.Stop(t.Context(), id))
	if s := waitPhase(t, b, id, wire.Stopped); s.ExitCode == nil || *s.ExitCode != 0 || s.Usage.CPU != nil {
		t.Errorf("exit code %v, want 0", s.ExitCode)
	}
	ok(t, b.Log(t.Context(), id, time.Time{}, func(string) {}, func(c wire.Chunk) { log += string(c.Data) }))
	if log != "GSM: server ready\npong\n" {
		t.Errorf("log %q", log)
	}
	wantCode(t, b.DeleteFiles(t.Context(), id), wire.CodeMustStop) // a container is left
	ok(t, b.Remove(t.Context(), id))
	if _, err := os.Stat(filepath.Join(dir, "servers", id)); err != nil {
		t.Error("remove deleted the files")
	}
	ok(t, b.DeleteFiles(t.Context(), id))
	if _, err := os.Stat(filepath.Join(dir, "servers", id)); !os.IsNotExist(err) {
		t.Error("the folder is still there")
	}
	if f.left() != 0 || len(f.networks) != 0 || len(b.Servers(t.Context())) != 0 {
		t.Error("something is left")
	}
}

func TestAnExitNobodyAskedForIsACrashAlsoWhenTheBrokerWasNotThere(t *testing.T) {
	f := newFake()
	opt := options(t.TempDir(), f, &fakeMeter{})
	b, stop := startBroker(t, opt)
	id := running(t, b, 3979)
	stop()
	if !f.game(t, id).Running {
		t.Fatal("closing the broker stopped a game")
	}
	b, stop = startBroker(t, opt)
	waitPhase(t, b, id, wire.Running)
	stop()
	ok(t, f.Stdin(t.Context(), f.game(t, id).ID, []byte("die\n")))
	b, _ = startBroker(t, opt)
	if s := waitPhase(t, b, id, wire.Crashed); s.ExitCode == nil || *s.ExitCode != 3 {
		t.Errorf("exit code %v, want 3", s.ExitCode)
	}
	ok(t, b.Start(t.Context(), id))
	f.Remove(t.Context(), f.game(t, id).ID)
	waitPhase(t, b, id, wire.Crashed) // its container is gone
	ok(t, b.Start(t.Context(), id))
}

func TestAStopThatWasInterruptedGoesOnInTheNextRun(t *testing.T) {
	f := newFake()
	opt := options(t.TempDir(), f, &fakeMeter{})
	b, stop := startBroker(t, opt)
	id := running(t, b, 3979)
	s, _ := b.claim(id, wire.Stopping)
	ok(t, b.change(s, func(r *Record) { r.Wanted = false }))
	stop()
	b, _ = startBroker(t, opt)
	waitPhase(t, b, id, wire.Stopped)
}

func TestAGameThatIgnoresItsStopCommandIsKilled(t *testing.T) {
	f := newFake()
	f.deaf = true
	b, _ := startBroker(t, options(t.TempDir(), f, &fakeMeter{}))
	b.opt.Games[0].Stop.GraceSeconds = 1
	id := running(t, b, 3979)
	ok(t, b.Stop(t.Context(), id))
	if s := waitPhase(t, b, id, wire.Stopped); *s.ExitCode != 143 || f.stops[0] != killGrace {
		t.Errorf("exit code %d, grace %v", *s.ExitCode, f.stops)
	}
	b.opt.Games[0].Stop.GraceSeconds = 60
	ok(t, b.Start(t.Context(), id))
	ok(t, b.Stop(t.Context(), id))
	ok(t, b.Kill(t.Context(), id)) // while it is being stopped
	waitPhase(t, b, id, wire.Stopped)
}

func TestAContainerOutOfTheRegistryIsLeftAlone(t *testing.T) {
	f := newFake()
	net, _ := f.Network(t.Context(), testID)
	cid, err := f.Create(t.Context(), Spec{Name: "x", Server: testID, Role: roleGame, Folder: t.TempDir(), Network: net, UID: 1, GID: 1, MemoryMB: 1, CPUs: 1})
	ok(t, err)
	ok(t, f.Start(t.Context(), cid))
	b, _ := startBroker(t, options(t.TempDir(), f, &fakeMeter{}))
	id := running(t, b, 3979)
	for name, do := range map[string]func(context.Context, string) error{"start": b.Start, "stop": b.Stop, "kill": b.Kill, "remove": b.Remove, "delete": b.DeleteFiles,
		"input": func(ctx context.Context, id string) error { return b.Input(ctx, id, "die") },
		"log": func(ctx context.Context, id string) error {
			return b.Log(ctx, id, time.Time{}, func(string) {}, func(wire.Chunk) {})
		}} {
		if err := do(t.Context(), testID); wire.CodeOf(err) != wire.CodeNotFound {
			t.Errorf("%s: %v", name, err)
		}
	}
	ok(t, b.Stop(t.Context(), id))
	waitPhase(t, b, id, wire.Stopped)
	ok(t, b.Remove(t.Context(), id))
	if c, err := f.Inspect(t.Context(), cid); err != nil || !c.Running || f.networks[net] != testID {
		t.Error("it was touched")
	}
}

func TestAFailedInstallationSaysWhyKeepsItsLogAndCanBeDeleted(t *testing.T) {
	for want, breaks := range map[wire.Code]func(*fakeEngine){
		wire.CodePull:    func(f *fakeEngine) { f.pullErr = errors.New("no network") },
		wire.CodeInstall: func(f *fakeEngine) { f.installRC = 1 },
	} {
		f := newFake()
		breaks(f)
		opt := options(t.TempDir(), f, &fakeMeter{})
		b, stop := startBroker(t, opt)
		ok(t, b.Install(t.Context(), testID, request(3979)))
		for range 2 { // the second time after a restart
			if s := waitPhase(t, b, testID, wire.Failed); s.Failure != want {
				t.Errorf("code %s, want %s", s.Failure, want)
			}
			wantCode(t, b.Start(t.Context(), testID), wire.CodeWrongState)
			stop()
			b, stop = startBroker(t, opt)
		}
		if want == wire.CodeInstall {
			var log string
			ok(t, b.Log(t.Context(), testID, time.Time{}, func(string) {}, func(c wire.Chunk) { log += string(c.Data) }))
			if log != "unpacking\n" {
				t.Errorf("log %q", log)
			}
		}
		ok(t, b.Remove(t.Context(), testID))
		ok(t, b.DeleteFiles(t.Context(), testID))
	}
}

func TestAnInstallationIsCancelledByItsRemovalAndByTheEndOfTheBroker(t *testing.T) {
	f := newFake()
	f.installing = make(chan struct{})
	defer close(f.installing)
	opt := options(t.TempDir(), f, &fakeMeter{})
	b, stop := startBroker(t, opt)
	ok(t, b.Install(t.Context(), testID, request(3979)))
	waitFor(t, "the install container", func() bool { return f.left() == 1 })
	stop()
	b, _ = startBroker(t, opt)
	if s := waitPhase(t, b, testID, wire.Failed); s.Failure != wire.CodeInterrupted {
		t.Errorf("code %s", s.Failure)
	}
	other := wire.NewID()
	ok(t, b.Install(t.Context(), other, request(3980)))
	waitFor(t, "the install container", func() bool { return f.left() == 2 })
	for _, id := range []string{testID, other} {
		ok(t, b.Remove(t.Context(), id))
		ok(t, b.DeleteFiles(t.Context(), id))
	}
	if f.left() != 0 {
		t.Error("something is left")
	}
}

func TestAServerOverItsStorageLimitIsStoppedQuickly(t *testing.T) {
	f, m := newFake(), &fakeMeter{}
	f.deaf = true
	opt := options(t.TempDir(), f, m)
	b, stop := startBroker(t, opt)
	id := running(t, b, 3979)
	m.set(id, 1001)
	waitPhase(t, b, id, wire.Stopping)
	s := waitPhase(t, b, id, wire.DiskFull)
	if s.Failure != wire.CodeDiskFull || s.Usage.DiskMB != 1001 || f.stops[len(f.stops)-1] != 0 {
		t.Errorf("%+v, graces %v", s, f.stops)
	}
	wantCode(t, b.Start(t.Context(), id), wire.CodeDiskFull)
	stop()
	b, _ = startBroker(t, opt)
	waitPhase(t, b, id, wire.DiskFull)
	m.set(id, 1)
	ok(t, b.Start(t.Context(), id))
	m.mu.Lock()
	m.err = errBounds // can't be measured: over the limit
	m.mu.Unlock()
	waitPhase(t, b, id, wire.DiskFull)
}

func TestAServerOverItsStorageLimitIsStoppedEvenIfDockerGivesNoFigures(t *testing.T) {
	f, m := newFake(), &fakeMeter{}
	f.noStats = true
	b, _ := startBroker(t, options(t.TempDir(), f, m))
	id := running(t, b, 3979)
	m.set(id, 1001)
	if s := waitPhase(t, b, id, wire.DiskFull); s.Usage.DiskMB != 1001 {
		t.Errorf("%+v", s.Usage)
	}
}

func TestASlowMeasureDoesNotHoldTheOtherServers(t *testing.T) {
	f, slow, fast := newFake(), &fakeMeter{}, &fakeMeter{}
	opt := options(t.TempDir(), f, slow)
	both := &twoMeters{fakeMeter: slow, fast: fast}
	opt.Meter = func(*Folders) Meter { return both }
	b, _ := startBroker(t, opt)
	running(t, b, 3979)
	id := running(t, b, 3980)
	hold := make(chan struct{})
	defer close(hold)
	slow.mu.Lock()
	slow.hold = hold
	slow.mu.Unlock()
	both.id.Store(&id)
	time.Sleep(50 * time.Millisecond)
	fast.set(id, 1001)
	waitPhase(t, b, id, wire.DiskFull)
}

func TestAnInstallationOverTheStorageLimitIsCancelled(t *testing.T) {
	f, m := newFake(), &fakeMeter{}
	f.installing = make(chan struct{})
	defer close(f.installing)
	b, _ := startBroker(t, options(t.TempDir(), f, m))
	ok(t, b.Install(t.Context(), testID, request(3979)))
	waitFor(t, "the install container", func() bool { return f.left() == 1 })
	m.set(testID, 1001)
	if s := waitPhase(t, b, testID, wire.Failed); s.Failure != wire.CodeDiskFull {
		t.Errorf("code %s", s.Failure)
	}
}

func TestABadInstallIsRefused(t *testing.T) {
	b, _ := startBroker(t, options(t.TempDir(), newFake(), &fakeMeter{}))
	first := installed(t, b, 3979)
	for name, c := range map[string]struct {
		want   wire.Code
		change func(*wire.Install)
	}{
		"unknown game":        {wire.CodeUnknownGame, func(q *wire.Install) { q.Template = "../x" }},
		"shell in a variable": {wire.CodeBadVariable, func(q *wire.Install) { q.Variables["SERVER_NAME"] = "$(id)" }},
		"newline":             {wire.CodeBadVariable, func(q *wire.Install) { q.Variables["SERVER_NAME"] = "a\n" }},
		"unknown variable":    {wire.CodeBadVariable, func(q *wire.Install) { q.Variables["LD_PRELOAD"] = "x" }},
		"missing variable":    {wire.CodeBadVariable, func(q *wire.Install) { delete(q.Variables, "SERVER_NAME") }},
		"low port":            {wire.CodeBadPort, func(q *wire.Install) { q.Ports["SERVER_PORT"] = 80 }},
		"unknown port":        {wire.CodeBadPort, func(q *wire.Install) { q.Ports["OTHER"] = 5000 }},
		"no port":             {wire.CodeBadPort, func(q *wire.Install) { q.Ports = nil }},
		"port of another":     {wire.CodePortTaken, func(q *wire.Install) { q.Ports["SERVER_PORT"] = 3979 }},
		"CPU over the host":   {wire.CodeBadCPU, func(q *wire.Install) { q.CPUs = 4.1 }},
		"CPU zero":            {wire.CodeBadCPU, func(q *wire.Install) { q.CPUs = 0 }},
		"CPU not a number":    {wire.CodeBadCPU, func(q *wire.Install) { q.CPUs = math.NaN() }},
		"CPU of all":          {wire.CodeOverCPU, func(q *wire.Install) { q.CPUs = 3.5 }},
		"memory over":         {wire.CodeBadMemory, func(q *wire.Install) { q.MemoryMB = 4097 }},
		"memory under":        {wire.CodeBadMemory, func(q *wire.Install) { q.MemoryMB = 127 }},
		"memory of all":       {wire.CodeOverMemory, func(q *wire.Install) { q.MemoryMB = 3585 }},
		"disk over":           {wire.CodeBadDisk, func(q *wire.Install) { q.DiskMB = 10001 }},
		"disk under":          {wire.CodeBadDisk, func(q *wire.Install) { q.DiskMB = 767 }},
		"disk overflow":       {wire.CodeBadDisk, func(q *wire.Install) { q.DiskMB = math.MaxInt64 }},
		"disk of all":         {wire.CodeOverDisk, func(q *wire.Install) { q.DiskMB = 9001 }},
	} {
		t.Run(name, func(t *testing.T) {
			q := request(4000)
			c.change(&q)
			wantCode(t, b.Install(t.Context(), testID, q), c.want)
		})
	}
	for _, id := range []string{"", "..", "../../etc", "0123456789ABCDEF", "0123456789abcdef0"} {
		wantCode(t, b.Install(t.Context(), id, request(4000)), wire.CodeBadRequest)
	}
	wantCode(t, b.Install(t.Context(), first, request(4000)), wire.CodeWrongState)
	b.opt.PortFree = func(p PortBinding) bool { return p.Proto != "udp" }
	wantCode(t, b.Install(t.Context(), testID, request(4000)), wire.CodePortTaken)
	if n := len(b.Servers(t.Context())); n != 1 {
		t.Errorf("%d servers, want 1", n)
	}
}

func TestNothingIsDoneWhileTheEngineIsDown(t *testing.T) {
	f, dir := newFake(), t.TempDir()
	opt := options(dir, f, &fakeMeter{})
	b, stop := startBroker(t, opt)
	id := running(t, b, 3979)
	stop()
	f.mu.Lock()
	f.down = errors.New("connection refused")
	f.mu.Unlock()
	b, _ = startBroker(t, opt)
	if s := state(t, b, id); s.Phase != wire.Unknown {
		t.Errorf("phase %s", s.Phase)
	}
	wantCode(t, b.Install(t.Context(), testID, request(4000)), wire.CodeNoEngine)
	for _, do := range []func(context.Context, string) error{b.Start, b.Stop, b.Kill, b.Remove, b.DeleteFiles} {
		wantCode(t, do(t.Context(), id), wire.CodeNoEngine)
	}
	if _, err := os.Stat(filepath.Join(dir, "servers", id)); err != nil {
		t.Error("the folder of a running server was deleted")
	}
	f.mu.Lock()
	f.down = nil
	f.mu.Unlock()
	waitPhase(t, b, id, wire.Running)
}

func TestARunningContainerTheRegistryForgotIsFoundBeforeTheFilesAreDeleted(t *testing.T) {
	f, dir := newFake(), t.TempDir()
	b, _ := startBroker(t, options(dir, f, &fakeMeter{}))
	id := installed(t, b, 3979)
	ok(t, b.Start(t.Context(), id))
	b.mu.Lock()
	b.servers[id].Wanted = true
	b.seen = map[string]Container{}
	b.mu.Unlock()
	wantCode(t, b.Remove(t.Context(), id), wire.CodeMustStop)
	wantCode(t, b.DeleteFiles(t.Context(), id), wire.CodeMustStop)
	if _, err := os.Stat(filepath.Join(dir, "servers", id)); err != nil {
		t.Error("the folder of a running server was deleted")
	}
}

func TestABrokenRegistryIsNotOverwritten(t *testing.T) {
	opt := options(t.TempDir(), newFake(), &fakeMeter{})
	os.Mkdir(opt.State, 0o700)
	path := filepath.Join(opt.State, "servers.json")
	for _, content := range []string{"{", `[{"id":"../../etc"}]`} {
		os.WriteFile(path, []byte(content), 0o600)
		if _, err := New(opt); err == nil {
			t.Error("accepted")
		}
		if b, _ := os.ReadFile(path); string(b) != content {
			t.Error("overwritten")
		}
	}
}

func TestCleanupStopsAndRemovesEverythingButTheFiles(t *testing.T) {
	f, dir := newFake(), t.TempDir()
	opt := options(dir, f, &fakeMeter{})
	b, stop := startBroker(t, opt)
	id := running(t, b, 3979)
	installed(t, b, 3980)
	stop()
	game := f.containers[f.game(t, id).ID]
	ok(t, Cleanup(t.Context(), f, b.opt.Games, 10*time.Second))
	if f.left() != 0 || len(f.networks) != 0 {
		t.Error("something is left")
	}
	if len(f.stops) != 0 || !slices.ContainsFunc(game.out, func(c wire.Chunk) bool { return strings.Contains(string(c.Data), "ready") }) {
		t.Errorf("the game was not stopped its own way: %v", f.stops)
	}
	if _, err := os.Stat(filepath.Join(dir, "servers", id)); err != nil {
		t.Error("the files are gone")
	}
}

// stuck is Docker when it fails to remove, or goes away in the middle.
type stuck struct {
	*fakeEngine
	containers, networks, goes bool
}

func (s stuck) Remove(ctx context.Context, id string) error {
	if s.goes {
		s.fakeEngine.mu.Lock()
		s.down = errors.New("gone")
		s.fakeEngine.mu.Unlock()
	}
	if s.containers {
		return errors.New("device busy")
	}
	return s.fakeEngine.Remove(ctx, id)
}

func (s stuck) RemoveNetworks(ctx context.Context, server string) error {
	if s.networks {
		return errors.New("has active endpoints")
	}
	return s.fakeEngine.RemoveNetworks(ctx, server)
}

func TestCleanupOnlySucceedsWhenDockerSaysThatNothingIsLeft(t *testing.T) {
	for name, c := range map[string]struct {
		stuck
		unknown bool
		want    string
	}{
		"container left":        {stuck{containers: true}, false, "container "},
		"network left":          {stuck{networks: true}, false, "network gsm-"},
		"Docker goes meanwhile": {stuck{goes: true}, true, ""},
	} {
		f := newFake()
		b, stop := startBroker(t, options(t.TempDir(), f, &fakeMeter{}))
		id := running(t, b, 3979)
		stop()
		c.fakeEngine = f
		err := Cleanup(t.Context(), c.stuck, b.opt.Games, 2*time.Second)
		if err == nil || errors.Is(err, ErrNoAnswer) != c.unknown || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v", name, err)
		}
		if !c.unknown && !strings.Contains(err.Error(), id) {
			t.Errorf("%s: %v does not say which server", name, err)
		}
	}
	f := newFake()
	f.down = errors.New("no Docker")
	if err := Cleanup(t.Context(), f, nil, time.Second); !errors.Is(err, ErrNoAnswer) {
		t.Errorf("without Docker: %v", err)
	}
}

func TestAFolderReplacedOnTheWayIsNeverMounted(t *testing.T) {
	for _, when := range []string{"before", "while the game is made", "while the installation is made"} {
		f, dir := newFake(), t.TempDir()
		b, _ := startBroker(t, options(dir, f, &fakeMeter{}))
		id, path := testID, b.folders.path
		replace := func() {
			if err := os.Rename(path, path+".old"); err != nil {
				t.Skip(err) // Windows
			}
			ok(t, os.MkdirAll(filepath.Join(path, id), 0o700))
		}
		if when == "while the installation is made" {
			f.onCreate = replace
			ok(t, b.Install(t.Context(), id, request(3979)))
			waitPhase(t, b, id, wire.Failed)
		} else {
			ok(t, b.Install(t.Context(), id, request(3979)))
			waitPhase(t, b, id, wire.Stopped)
			if when == "before" {
				replace()
			} else {
				f.onCreate = replace
			}
			wantCode(t, b.Start(t.Context(), id), wire.CodeStart)
		}
		if f.left() != 0 {
			t.Errorf("%s: a container was left", when)
		}
	}
}

func TestEachServerHasAUserOfItsOwnThatIsKeptUntilItsFolderIsGone(t *testing.T) {
	f := newFake()
	opt := options(t.TempDir(), f, &fakeMeter{})
	b, stop := startBroker(t, opt)
	ids := []string{installed(t, b, 3979), installed(t, b, 3980), installed(t, b, 3981)}
	users := func() (list []int) {
		for _, id := range ids {
			ok(t, b.Start(t.Context(), id))
			c := f.containers[f.game(t, id).ID].spec
			if c.UID != c.GID {
				t.Errorf("%d:%d", c.UID, c.GID)
			}
			list = append(list, c.UID)
			ok(t, b.Kill(t.Context(), id))
			waitPhase(t, b, id, wire.Stopped)
		}
		return list
	}
	if u := users(); !slices.Equal(u, []int{64200, 64201, 64202}) {
		t.Errorf("users %v", u)
	}
	ok(t, b.Remove(t.Context(), ids[1]))
	ids[1] = installed(t, b, 3982) // the folder of the one before is still there
	stop()
	b, stop = startBroker(t, opt)
	if u := users(); !slices.Equal(u, []int{64200, 64203, 64202}) {
		t.Errorf("users %v after a removal and a new run", u)
	}
	ok(t, b.Remove(t.Context(), ids[0]))
	ok(t, b.DeleteFiles(t.Context(), ids[0]))
	ids[0] = installed(t, b, 3983)
	if u := users(); !slices.Equal(u, []int{64200, 64203, 64202}) {
		t.Errorf("users %v after a deletion", u)
	}
	stop()
	data, err := os.ReadFile(b.registry)
	ok(t, err)
	for _, bad := range []string{`"slot": 20`, `"slot": -1`, `"slot": 2`} {
		text := strings.Replace(string(data), `"slot": 0`, bad, 1)
		if text == string(data) {
			t.Fatalf("no slot in %s", data)
		}
		ok(t, os.WriteFile(b.registry, []byte(text), 0o600))
		if _, err := New(opt); err == nil || !strings.Contains(err.Error(), "slot") {
			t.Errorf("%s: %v", bad, err)
		}
	}
}

func TestTheMemoryOfInstallationsIsCountedWhileTheyLast(t *testing.T) {
	f := newFake() // 4096 MB, and an installation takes 1024
	f.installing = make(chan struct{})
	b, _ := startBroker(t, options(t.TempDir(), f, &fakeMeter{}))
	small := func(port int) wire.Install { q := request(port); q.MemoryMB, q.CPUs = 128, 0.1; return q }
	var ids []string
	for i := range 4 {
		ids = append(ids, wire.NewID())
		ok(t, b.Install(t.Context(), ids[i], small(4000+i)))
	}
	wantCode(t, b.Install(t.Context(), testID, small(4010)), wire.CodeInstallMemory)
	close(f.installing)
	for _, id := range ids {
		waitPhase(t, b, id, wire.Stopped)
	}
	ok(t, b.Install(t.Context(), testID, small(4010))) // 4 x 128 + 1024
	waitPhase(t, b, testID, wire.Stopped)
	big := small(4011)
	big.MemoryMB = 4096 - 5*128
	ok(t, b.Install(t.Context(), wire.NewID(), big)) // more than its installation
}
