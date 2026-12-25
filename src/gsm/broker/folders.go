package broker

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"gameservermanager-fygoos/gsm/wire"
)

// Folders keeps the folder of each server. They are only named by ids, and
// reached from the parent folder opened once at the start: nothing that changes
// on the disk later can lead out of it.
type Folders struct {
	path string // absolute, without symlinks
	root *os.Root
}

func openFolders(dir string) (*Folders, error) {
	dir, err := makeReal(dir)
	if err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	return &Folders{dir, root}, nil
}

// makeReal makes a folder if needed, for its owner only, in a folder that must
// exist, and returns it without symlinks.
func makeReal(dir string) (string, error) {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	if err := os.Mkdir(dir, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
		return "", err
	}
	return filepath.EvalSymlinks(dir)
}

func (f *Folders) check(id string) error {
	if !wire.ValidID(id) {
		return fmt.Errorf("bad id %q", id)
	}
	fi, err := f.root.Lstat(id)
	if err != nil {
		return err
	}
	if !fi.IsDir() {
		return fmt.Errorf("%s is not a real folder (%s)", id, fi.Mode().Type())
	}
	return nil
}

// Path is the folder to mount. Docker only takes a path, and looks it up again
// when it makes and when it starts a container: Path says that it leads, now, to
// the folder this broker opened, and that only root could change that.
func (f *Folders) Path(id string) (string, error) {
	if err := f.check(id); err != nil {
		return "", err
	}
	if os.Geteuid() == 0 { // not in tests
		if err := Trusted(f.path); err != nil {
			return "", err
		}
	}
	path := filepath.Join(f.path, id)
	ours, err := f.root.Lstat(id)
	if err != nil {
		return "", err
	}
	found, err := os.Lstat(path)
	if err != nil {
		return "", err
	}
	if real, err := filepath.EvalSymlinks(path); err != nil || real != path || !os.SameFile(ours, found) {
		return "", fmt.Errorf("%s was replaced (it leads to %q, %v)", path, real, err)
	}
	return path, nil
}

func (f *Folders) open(id string) (*os.Root, error) {
	if err := f.check(id); err != nil {
		return nil, err
	}
	return f.root.OpenRoot(id)
}

// owners returns the users that own a folder in the servers folder, also one that
// is not in the registry.
func (f *Folders) owners() (map[int]bool, error) {
	dir, err := f.root.Open(".")
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	list, err := dir.Readdir(-1)
	if err != nil {
		return nil, err
	}
	uids := map[int]bool{}
	for _, fi := range list {
		if uid, ok := ownerOf(fi); ok {
			uids[uid] = true
		}
	}
	return uids, nil
}

// Make makes the folder of a new server, for its own user only.
func (f *Folders) Make(id string, uid, gid int) error {
	if !wire.ValidID(id) {
		return fmt.Errorf("bad id %q", id)
	}
	if err := f.root.Mkdir(id, 0o700); err != nil {
		return err
	}
	if os.Geteuid() != 0 {
		return nil // tests
	}
	return f.root.Lchown(id, uid, gid)
}

// Remove deletes the folder of a server, whatever the game left in it.
func (f *Folders) Remove(id string) error {
	if err := f.check(id); errors.Is(err, fs.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	return f.root.RemoveAll(id)
}
