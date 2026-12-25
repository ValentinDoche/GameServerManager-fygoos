package logs

import (
	"bytes"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func TestALogFileKeepsItsLastLinesAndNeverGrowsOverItsLimit(t *testing.T) {
	const max = 4000
	for name, flags := range map[string]int{"opened with >>": os.O_APPEND, "opened with >": 0} {
		if runtime.GOOS == "windows" && flags != 0 {
			continue // it can't truncate a file opened that way
		}
		path := filepath.Join(t.TempDir(), "x.log")
		if err := os.WriteFile(path, []byte(strings.Repeat("old\n", 900)), 0o600); err != nil {
			t.Fatal(err)
		}
		f, err := os.OpenFile(path, os.O_WRONLY|flags, 0)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if flags == 0 {
			f.Seek(0, io.SeekEnd) //nolint:errcheck
		}
		w := Limited(f, max)
		for i := range 5000 {
			line := fmt.Sprintf("line %d\n", i)
			if n, err := io.WriteString(w, line); n != len(line) || err != nil {
				t.Fatal(n, err)
			}
			if fi, _ := f.Stat(); fi.Size() > max {
				t.Fatalf("%s: %d bytes after line %d", name, fi.Size(), i)
			}
		}
		got, _ := os.ReadFile(path)
		if !bytes.HasSuffix(got, []byte("line 4997\nline 4998\nline 4999\n")) || !bytes.HasPrefix(got, []byte(again)) || bytes.Contains(got, []byte{0}) {
			t.Errorf("%s: %q", name, got)
		}
		if n, err := w.Write(bytes.Repeat([]byte("x"), 3*max)); n != 3*max || err != nil { // one huge line
			t.Error(n, err)
		}
		if fi, _ := f.Stat(); fi.Size() > max {
			t.Errorf("%s: %d bytes after a huge line", name, fi.Size())
		}
	}
}

func TestWhatIsNotAFileIsNotLimited(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()
	if Limited(w, 10) != io.Writer(w) {
		t.Error("a pipe was wrapped")
	}
}

func TestAReasonIsLoggedAFewTimesThenCounted(t *testing.T) {
	var out bytes.Buffer
	log.SetOutput(&out)
	defer log.SetOutput(os.Stderr)
	synctest.Test(t, func(t *testing.T) {
		l := NewLimiter(2, time.Minute)
		for i := range 1000 {
			l.Printf("a", "a%d.", i)
		}
		l.Printf("b", "b.")
		time.Sleep(time.Minute)
		l.Printf("a", "again.")
		for i := range 10000 {
			l.Printf(fmt.Sprint("made up ", i), "many.")
		}
	})
	text := out.String()
	for want, n := range map[string]int{"a0.": 1, "a1.": 1, "a2.": 0, "b.\n": 1, `again. (and 998 more "a" before, not logged)`: 1, "many.": maxReasons} {
		if got := strings.Count(text, want); got != n {
			t.Errorf("%q: %d times, want %d", want, got, n)
		}
	}
}
