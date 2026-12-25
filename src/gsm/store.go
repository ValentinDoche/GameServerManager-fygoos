package gsm

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"time"
)

// Record is what servers.json keeps of a server.
type Record struct {
	ID        string            `json:"id"`
	Name      string            `json:"name"`
	Template  string            `json:"template"`
	Variables map[string]string `json:"variables"`
	Ports     map[string]int    `json:"ports"` // by the env of the port
	MemoryMB  int64             `json:"memory_mb"`
	CPUs      float64           `json:"cpu"`
	DiskMB    int64             `json:"disk_mb"`
	Created   time.Time         `json:"created"`
	Installed bool              `json:"installed"`
	Deleting  bool              `json:"deleting,omitempty"` // its folder may be partly gone
	Failed    Code              `json:"failed,omitempty"`   // why the installation failed
	Wanted    bool              `json:"wanted"`             // the user wants it to run
	Ready     string            `json:"ready,omitempty"`    // container that said it was ready
	Crashed   bool              `json:"crashed,omitempty"`  // the last run ended by itself
	DiskFull  bool              `json:"diskFull,omitempty"` // stopped because it went over DiskMB
	ExitCode  *int              `json:"exitCode,omitempty"` // of the last run
}

var idPattern = regexp.MustCompile(`^[0-9a-f]{16}$`)

func newID() string {
	b := make([]byte, 8)
	rand.Read(b) //nolint:errcheck // never fails
	return hex.EncodeToString(b)
}

// Store keeps servers.json and the folder of each server. Folders are only
// named by our own ids, never by something the user typed.
type Store struct {
	dir     string // absolute, without symlinks
	servers string
}

func openStore(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	dir, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	if dir, err = filepath.EvalSymlinks(dir); err != nil {
		return nil, err
	}
	s := &Store{dir, filepath.Join(dir, "servers")}
	if err := os.Mkdir(s.servers, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
		return nil, err
	}
	return s, realDir(s.servers)
}

func realDir(path string) error {
	fi, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !fi.IsDir() {
		return fmt.Errorf("%s is not a real folder (%s)", path, fi.Mode().Type())
	}
	return nil
}

func (s *Store) load() ([]Record, error) {
	b, err := os.ReadFile(filepath.Join(s.dir, "servers.json"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var list []Record
	if err := json.Unmarshal(b, &list); err != nil {
		return nil, fmt.Errorf("servers.json: %w", err)
	}
	for _, r := range list {
		if !idPattern.MatchString(r.ID) {
			return nil, fmt.Errorf("servers.json: bad id %q", r.ID)
		}
	}
	return list, nil
}

func (s *Store) save(list []Record) error {
	b, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(s.dir, "servers-*.tmp") // created 0600
	if err != nil {
		return err
	}
	defer os.Remove(f.Name()) // gone after the rename
	_, err = f.Write(b)
	if err == nil {
		err = f.Sync()
	}
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), filepath.Join(s.dir, "servers.json"))
}

// folder returns the folder of a server, only if it is a real one under
// servers/.
func (s *Store) folder(id string) (string, error) {
	if !idPattern.MatchString(id) {
		return "", fmt.Errorf("bad id %q", id)
	}
	if err := realDir(s.servers); err != nil {
		return "", err
	}
	path := filepath.Join(s.servers, id)
	return path, realDir(path)
}

func (s *Store) makeFolder(id string, uid int) (string, error) {
	if !idPattern.MatchString(id) {
		return "", fmt.Errorf("bad id %q", id)
	}
	path := filepath.Join(s.servers, id)
	if err := os.Mkdir(path, 0o700); err != nil {
		return "", err
	}
	if os.Geteuid() == 0 {
		return path, os.Chown(path, uid, uid)
	}
	return path, nil
}

// removeFolder deletes the folder of a server. os.Root keeps the deletion
// inside servers/, even if the game left symlinks or something changes them
// meanwhile.
func (s *Store) removeFolder(id string) error {
	if _, err := s.folder(id); errors.Is(err, fs.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	root, err := os.OpenRoot(s.servers)
	if err != nil {
		return err
	}
	defer root.Close()
	if root.RemoveAll(id) == nil {
		return nil
	}
	// The game owns its files and may have taken the rights off its folders.
	if err := unlock(root, id); err != nil {
		return err
	}
	return root.RemoveAll(id)
}

// unlock gives the owner its rights back on a folder and those inside. Links are
// not followed: only what Lstat calls a folder is touched, and nothing changes
// it meanwhile, the containers of the server being gone.
func unlock(root *os.Root, dir string) error {
	fi, err := root.Lstat(dir)
	if err != nil || !fi.IsDir() {
		return err
	}
	if fi.Mode().Perm()&0o700 != 0o700 {
		if err := root.Chmod(dir, 0o700); err != nil {
			return err
		}
	}
	entries, err := fs.ReadDir(root.FS(), filepath.ToSlash(dir))
	if err != nil {
		return err
	}
	for _, e := range entries {
		if e.IsDir() {
			if err := unlock(root, filepath.Join(dir, e.Name())); err != nil {
				return err
			}
		}
	}
	return nil
}
