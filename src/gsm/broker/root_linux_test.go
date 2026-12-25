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

func TestAFolderThatAnUntrustedUserCouldReplaceIsRefused(t *testing.T) {
	asRoot(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "servers")
	ids := []int{64200, 64201}
	ok(t, Trusted(path, ids, ids)) // not made yet
	ok(t, os.Mkdir(path, 0o700))
	ok(t, Trusted(path, ids, ids))
	for name, change := range map[string]func() error{
		"owner of the folder": func() error { return os.Chown(path, 64201, 0) },
		"owner of the parent": func() error { return os.Chown(dir, 64200, 0) },
		"group of the parent": func() error { ok(t, os.Chown(dir, 0, 64201)); return os.Chmod(dir, 0o770) },
		"open to all":         func() error { return os.Chmod(dir, 0o777) },
	} {
		ok(t, change())
		if Trusted(path, ids, ids) == nil {
			t.Errorf("%s accepted", name)
		}
		ok(t, os.Chown(path, 0, 0))
		ok(t, os.Chown(dir, 0, 0))
		ok(t, os.Chmod(dir, 0o700))
	}
	link := filepath.Join(dir, "link")
	ok(t, os.Symlink(path, link))
	if Trusted(link, ids, ids) == nil {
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
