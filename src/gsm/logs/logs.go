// Package logs keeps the logs of the two processes small while they run: whoever
// can make them write a line must not be able to fill the disk.
package logs

import (
	"fmt"
	"io"
	"log"
	"os"
	"sync"
	"time"
)

// MaxSize is the most that a log file takes, in bytes.
const MaxSize = 1 << 20

// Limited writes to a log file that the shell opened (>>), and never lets it grow
// over max. When it is full it starts again from the last quarter. The process may
// have no right to make a second file next to it, or to read this one, so that
// quarter is kept in memory. What is not a file is returned as it is.
func Limited(f *os.File, max int) io.Writer {
	if fi, err := f.Stat(); err != nil || !fi.Mode().IsRegular() {
		return f
	}
	return &limited{f: f, max: max}
}

type limited struct {
	mu   sync.Mutex
	f    *os.File
	max  int
	last []byte // what was written last, up to a quarter of max
}

const again = "(the log was full: older lines were removed)\n"

func (l *limited) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	n := len(p)
	if keep := l.max / 4; n > keep {
		p = append(p[:keep-1:keep-1], '\n')
	}
	fi, err := l.f.Stat()
	if err != nil {
		return 0, err
	}
	if fi.Size()+int64(len(p)) > int64(l.max) {
		if err := l.f.Truncate(0); err != nil {
			return 0, err // better no line than no limit
		}
		if _, err := l.f.Seek(0, io.SeekStart); err != nil { // not opened with >>
			return 0, err
		}
		if _, err := l.f.Write(append([]byte(again), l.last...)); err != nil {
			return 0, err
		}
	}
	l.last = append(l.last, p...)
	if over := len(l.last) - l.max/4; over > 0 {
		l.last = append(l.last[:0], l.last[over:]...)
	}
	if _, err := l.f.Write(p); err != nil {
		return 0, err
	}
	return n, nil
}

// Limiter logs at most a few lines for the same reason in a while.
type Limiter struct {
	most  int
	every time.Duration

	mu      sync.Mutex
	reasons map[string]*reason
}

type reason struct {
	since   time.Time
	said    int
	skipped int
}

// maxReasons is for reasons that would come from the outside: they are not
// supposed to, and share one place after that.
const maxReasons = 100

func NewLimiter(most int, every time.Duration) *Limiter {
	return &Limiter{most: most, every: every, reasons: map[string]*reason{}}
}

// Printf logs a line, unless its reason had its share. The next one that passes
// says how many were left out.
func (l *Limiter) Printf(why, format string, args ...any) {
	skipped, ok := l.take(why)
	if !ok {
		return
	}
	line := fmt.Sprintf(format, args...)
	if skipped > 0 {
		line += fmt.Sprintf(" (and %d more %q before, not logged)", skipped, why)
	}
	log.Print(line)
}

func (l *Limiter) take(why string) (skipped int, ok bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	r := l.reasons[why]
	if r == nil {
		if len(l.reasons) >= maxReasons {
			why = ""
		}
		if r = l.reasons[why]; r == nil {
			r = &reason{since: time.Now()}
			l.reasons[why] = r
		}
	}
	if time.Since(r.since) >= l.every {
		skipped = r.skipped
		*r = reason{since: time.Now()}
	}
	if r.said >= l.most {
		r.skipped++
		return 0, false
	}
	r.said++
	return skipped, true
}
