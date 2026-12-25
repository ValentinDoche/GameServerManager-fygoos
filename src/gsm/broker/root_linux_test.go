package broker

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// These need root, as the broker: run in WSL.
func asRoot(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("needs root")
	}
}

func TestAFolderThatOthersThanRootCouldReplaceIsRefused(t *testing.T) {
	asRoot(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "servers")
	ok(t, Trusted(path)) // not made yet
	ok(t, os.Mkdir(path, 0o700))
	ok(t, Trusted(path))
	for name, c := range map[string]struct {
		path     string
		uid, gid int
		mode     os.FileMode
	}{
		"folder of another user":             {path, 1000, 0, 0o700},
		"parent of another user":             {dir, 990, 0, 0o700},
		"parent of another user, sticky":     {dir, 990, 0, 0o777 | os.ModeSticky},
		"parent open to any group":           {dir, 0, 64999, 0o770},
		"parent open to the group of root":   {dir, 0, 0, 0o770},
		"parent open to all":                 {dir, 0, 0, 0o707},
		"last folder open to all but sticky": {path, 0, 0, 0o777 | os.ModeSticky},
	} {
		ok(t, os.Chown(c.path, c.uid, c.gid))
		ok(t, os.Chmod(c.path, c.mode))
		if err := Trusted(path); err == nil || !strings.Contains(err.Error(), "the folder "+c.path+" can be changed") {
			t.Errorf("%s: %v", name, err)
		}
		ok(t, os.Chown(c.path, 0, 0))
		ok(t, os.Chmod(c.path, 0o700))
	}
	ok(t, os.Chmod(dir, 0o777|os.ModeSticky))
	ok(t, Trusted(path)) // as in /tmp
	link := filepath.Join(dir, "link")
	ok(t, os.Symlink(path, link))
	if Trusted(link) == nil {
		t.Error("a link was accepted")
	}
}

func TestTheSocketIsPrivateAndNeverReplacesAFile(t *testing.T) {
	asRoot(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "broker.sock")
	l, err := Listen(path, 64201, 64202)
	ok(t, err)
	fi, _ := os.Lstat(path)
	st := fi.Sys().(*syscall.Stat_t)
	if fi.Mode().Perm() != 0o600 || st.Uid != 64201 || st.Gid != 64202 {
		t.Errorf("%s %d:%d", fi.Mode(), st.Uid, st.Gid)
	}
	l.Close()
	ok(t, os.WriteFile(path, []byte("x"), 0o600))
	if _, err := Listen(path, 64201, 64202); err == nil {
		t.Error("a file was replaced")
	}
}

func TestAFolderBelongsToTheGamesAndGoesWhateverTheyLeft(t *testing.T) {
	asRoot(t)
	f, folder := testFolders(t)
	fi, _ := os.Lstat(folder)
	if st := fi.Sys().(*syscall.Stat_t); st.Uid != 64200 || st.Gid != 64200 {
		t.Errorf("%d:%d", st.Uid, st.Gid)
	}
	deep := folder
	for range 30 { // deeper than the measure goes, with folders closed to all
		deep = filepath.Join(deep, strings.Repeat("d", 100))
		ok(t, os.Mkdir(deep, 0o700))
	}
	ok(t, os.Chmod(deep, 0))
	ok(t, syscall.Mkfifo(filepath.Join(folder, "pipe"), 0o600))
	if _, err := NewWatch(f).Used(t.Context(), testID); err != nil {
		t.Error(err)
	}
	ok(t, f.Remove(testID))
	if _, err := os.Lstat(folder); !os.IsNotExist(err) {
		t.Error("still there")
	}
}

func TestTheUserOfAForgottenFolderIsNotGivenAgain(t *testing.T) {
	asRoot(t)
	dir := t.TempDir()
	b, _ := startBroker(t, options(dir, newFake(), &fakeMeter{}))
	lost := filepath.Join(b.folders.path, "lost")
	ok(t, os.Mkdir(lost, 0o700))
	ok(t, os.Chown(lost, 64200, 64200))
	fi, err := os.Lstat(filepath.Join(b.folders.path, installed(t, b, 3979)))
	ok(t, err)
	if st := fi.Sys().(*syscall.Stat_t); st.Uid != 64201 || st.Gid != 64201 || fi.Mode().Perm() != 0o700 {
		t.Errorf("%d:%d %s", st.Uid, st.Gid, fi.Mode())
	}
}
