// Package jsonfile keeps a small value in a JSON file: written at once or not at
// all, the version before kept next to it as <name>.prev.
package jsonfile

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// Load reads path into v. A missing file leaves v as it is. A broken one is an
// error and stays there: the caller must not start from nothing and overwrite it.
func Load(path string, v any) error {
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := json.Unmarshal(b, v); err != nil {
		return fmt.Errorf("%s: %w (the version before is %s.prev)", path, err, filepath.Base(path))
	}
	return nil
}

func Save(path string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+"-*.tmp") // created 0600
	if err != nil {
		return err
	}
	defer os.Remove(f.Name()) // gone after the rename
	_, err = f.Write(append(b, '\n'))
	if err == nil {
		err = f.Sync()
	}
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	// A second name for the current version, so that path exists all the time.
	link := f.Name() + ".prev"
	if err := os.Link(path, link); err == nil {
		if err := os.Rename(link, path+".prev"); err != nil {
			return err
		}
		os.Remove(link) // still there when both names were already the same file
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err := os.Rename(f.Name(), path); err != nil {
		return err
	}
	if dir, err := os.Open(filepath.Dir(path)); err == nil {
		dir.Sync() //nolint:errcheck // not possible everywhere
		dir.Close()
	}
	return nil
}
