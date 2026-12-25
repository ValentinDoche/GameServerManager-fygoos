package jsonfile

import (
	"os"
	"path/filepath"
	"testing"
)

func TestTheVersionBeforeIsKeptAndNothingElse(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "x.json")
	for i := 1; i <= 3; i++ {
		if err := Save(path, i); err != nil {
			t.Fatal(err)
		}
	}
	var now, before int
	if err := Load(path, &now); err != nil || now != 3 {
		t.Errorf("%d, %v", now, err)
	}
	if err := Load(path+".prev", &before); err != nil || before != 2 {
		t.Errorf("previous %d, %v", before, err)
	}
	if list, _ := os.ReadDir(dir); len(list) != 2 {
		t.Errorf("%d files, want 2", len(list))
	}
}

func TestABrokenFileIsAnErrorAndStays(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.json")
	v := 7
	if err := Load(path, &v); err != nil || v != 7 {
		t.Errorf("missing file: %d, %v", v, err)
	}
	os.WriteFile(path, []byte("{"), 0o600)
	if Load(path, &v) == nil {
		t.Error("accepted")
	}
	if b, _ := os.ReadFile(path); string(b) != "{" {
		t.Error("changed")
	}
}
