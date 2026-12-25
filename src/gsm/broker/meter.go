package broker

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"os"
	"time"
)

// Meter knows what a server takes on the disk. Watch is the only one so far. A
// real quota (ext4 project quota, btrfs qgroup) would be another: Limit sets it
// when the folder is made, Used reads it.
type Meter interface {
	Mode() string // watched: a server may go over between two measures; strict: it can't
	Limit(id string, mb int64) error
	// Used returns the bytes taken by a server. A failure other than the end of
	// ctx or a missing folder counts as over the limit.
	Used(ctx context.Context, id string) (int64, error)
}

// Watch adds up the files of a server, within bounds: a game must not be able to
// keep the broker busy, or hide what it writes, with the shape of its folder.
type Watch struct {
	folders *Folders
	depth   int
	files   int
	time    time.Duration
}

func NewWatch(f *Folders) *Watch {
	return &Watch{folders: f, depth: 64, files: 1_000_000, time: 20 * time.Second}
}

var errBounds = errors.New("the folder can't be measured")

func (*Watch) Mode() string              { return "watched" }
func (*Watch) Limit(string, int64) error { return nil }

func (w *Watch) Used(ctx context.Context, id string) (int64, error) {
	ctx, cancel := context.WithTimeoutCause(ctx, w.time, fmt.Errorf("%w in %s", errBounds, w.time))
	defer cancel()
	dir, err := w.folders.open(id)
	if err != nil {
		return 0, err
	}
	defer dir.Close()
	n := walk{ctx: ctx, left: w.files}
	err = n.add(dir, w.depth)
	return n.bytes, err
}

type walk struct {
	ctx   context.Context
	left  int
	bytes int64
}

// add counts a folder and what is in it. Links are counted, not followed: each
// folder is opened from the one above, and os.Root never leaves it. A file with
// several names counts once for each.
func (w *walk) add(dir *os.Root, depth int) error {
	if depth == 0 {
		return fmt.Errorf("%w: too deep", errBounds)
	}
	f, err := dir.OpenFile(".", os.O_RDONLY|openDir, 0)
	if err != nil {
		return err
	}
	defer f.Close()
	for {
		entries, err := f.ReadDir(256)
		if err == io.EOF {
			return nil
		} else if err != nil {
			return err
		}
		for _, e := range entries {
			if w.ctx.Err() != nil {
				return context.Cause(w.ctx)
			}
			if w.left--; w.left < 0 {
				return fmt.Errorf("%w: too many files", errBounds)
			}
			fi, err := dir.Lstat(e.Name())
			if errors.Is(err, fs.ErrNotExist) {
				continue // gone during the walk
			} else if err != nil {
				return err
			}
			w.bytes = addUp(w.bytes, allocated(fi))
			if !fi.IsDir() {
				continue
			}
			sub, err := dir.OpenRoot(e.Name())
			if err == nil {
				err = w.add(sub, depth-1)
				sub.Close()
			}
			if err != nil && !errors.Is(err, fs.ErrNotExist) {
				return err
			}
		}
	}
}

// addUp stops at the largest number instead of turning negative.
func addUp(a, b int64) int64 {
	if b < 0 || a > math.MaxInt64-b {
		return math.MaxInt64
	}
	return a + b
}
