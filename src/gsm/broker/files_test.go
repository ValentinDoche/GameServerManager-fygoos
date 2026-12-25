package broker

import (
	"context"
	"errors"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"gameservermanager-fygoos/gsm/wire"
)

func testFolders(t *testing.T) (*Folders, string) {
	t.Helper()
	f, err := openFolders(filepath.Join(t.TempDir(), "servers"))
	ok(t, err)
	t.Cleanup(func() { f.root.Close() })
	ok(t, f.Make(testID, 64200, 64200))
	return f, filepath.Join(f.path, testID)
}

func TestOnlyOurIDsNameAFolder(t *testing.T) {
	f, _ := testFolders(t)
	for _, id := range []string{"", ".", "..", "../x", "/etc", "0123456789ABCDEF", testID + "/.."} {
		if _, err := f.Path(id); err == nil {
			t.Errorf("%q accepted", id)
		}
		if f.Remove(id) == nil || f.Make(id, 64200, 64200) == nil {
			t.Errorf("%q changed", id)
		}
	}
	if f.Make(testID, 64200, 64200) == nil {
		t.Error("made twice")
	}
}

func TestAFolderIsMeasuredWithinBounds(t *testing.T) {
	f, folder := testFolders(t)
	ok(t, os.MkdirAll(filepath.Join(folder, "a", "b"), 0o700))
	ok(t, os.WriteFile(filepath.Join(folder, "a", "b", "x"), make([]byte, 1<<20), 0o600))
	ok(t, os.WriteFile(filepath.Join(folder, "y"), []byte{1}, 0o600))
	w := NewWatch(f)
	if n, err := w.Used(t.Context(), testID); err != nil || n < 1<<20 || n > 1<<20+64<<10 {
		t.Errorf("%d bytes, %v", n, err)
	}
	for name, change := range map[string]func(*Watch){
		"depth": func(w *Watch) { w.depth = 2 }, "files": func(w *Watch) { w.files = 3 }, "time": func(w *Watch) { w.time = 1 },
	} {
		w := NewWatch(f)
		change(w)
		if _, err := w.Used(t.Context(), testID); !errors.Is(err, errBounds) {
			t.Errorf("%s: %v", name, err)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := w.Used(ctx, testID); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled: %v", err)
	}
	if _, err := w.Used(t.Context(), wire.NewID()); !os.IsNotExist(err) {
		t.Errorf("no folder: %v", err)
	}
}

func TestSizesNeverTurnNegative(t *testing.T) {
	for _, c := range [][3]int64{{1, 2, 3}, {math.MaxInt64, 1, math.MaxInt64}, {1, math.MaxInt64, math.MaxInt64}, {0, -1, math.MaxInt64}} {
		if got := addUp(c[0], c[1]); got != c[2] {
			t.Errorf("%d + %d = %d", c[0], c[1], got)
		}
	}
}

func TestALinkIsNeverFollowed(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("links need rights on Windows")
	}
	f, folder := testFolders(t)
	outside := t.TempDir()
	keep := filepath.Join(outside, "keep")
	ok(t, os.WriteFile(keep, make([]byte, 2<<20), 0o600))
	ok(t, os.Symlink(outside, filepath.Join(folder, "link")))
	if n, err := NewWatch(f).Used(t.Context(), testID); n > 64<<10 || err != nil {
		t.Errorf("%d bytes, %v", n, err)
	}
	ok(t, f.Remove(testID))
	ok(t, os.Symlink(outside, folder))
	if _, err := f.Path(testID); err == nil {
		t.Error("a link was accepted as a folder")
	}
	if f.Remove(testID) == nil {
		t.Error("a link was deleted as a folder")
	}
	if _, err := os.Stat(keep); err != nil {
		t.Error("a file outside was deleted")
	}
}
