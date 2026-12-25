package gsm

import (
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode"

	"gameservermanager-fygoos/gsm/wire"
)

const (
	historyLines = 2000
	maxLine      = 4 << 10
	watchBuffer  = 512
	maxWatchers  = 32 // per server
	adminPlaces  = 8  // of them, that only admins get
)

// Line is one line of a console.
type Line struct {
	N      uint64    `json:"n"`
	Time   time.Time `json:"time"`
	Stream string    `json:"stream"` // stdout | stderr | app (written by the app) | input (sent command)
	Text   string    `json:"text"`
}

// Console keeps the last lines of a server and sends the new ones to those who
// watch. It never waits for them: who is too slow is cut and comes back.
type Console struct {
	mu       sync.Mutex
	lines    []Line // ring once full
	first    int
	next     uint64
	partial  [2][]byte
	watchers map[chan Line]struct{}
}

func NewConsole() *Console { return &Console{next: 1, watchers: map[chan Line]struct{}{}} }

// Write adds a piece of output and returns the lines it completed.
func (c *Console) Write(ch wire.Chunk) []string {
	i, stream := 0, "stdout"
	if ch.Stderr {
		i, stream = 1, "stderr"
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	var done []string
	for _, b := range ch.Data {
		if b != '\n' {
			if len(c.partial[i]) < maxLine { // the rest of a very long line is dropped
				c.partial[i] = append(c.partial[i], b)
			}
			continue
		}
		text := clean(string(c.partial[i]))
		c.partial[i] = c.partial[i][:0]
		c.add(ch.Time, stream, text)
		done = append(done, text)
	}
	return done
}

// Flush ends the last lines, for a container that stopped without a newline.
func (c *Console) Flush() {
	c.mu.Lock()
	defer c.mu.Unlock()
	for i, stream := range []string{"stdout", "stderr"} {
		if len(c.partial[i]) > 0 {
			c.add(time.Now(), stream, clean(string(c.partial[i])))
			c.partial[i] = nil
		}
	}
}

// Say adds a line that does not come from the container.
func (c *Console) Say(stream, text string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.add(time.Now(), stream, clean(text))
}

func (c *Console) add(at time.Time, stream, text string) {
	l := Line{c.next, at, stream, text}
	c.next++
	if len(c.lines) < historyLines {
		c.lines = append(c.lines, l)
	} else {
		c.lines[c.first] = l
		c.first = (c.first + 1) % historyLines
	}
	for w := range c.watchers {
		select {
		case w <- l:
		default:
			delete(c.watchers, w)
			close(w)
		}
	}
}

// Watch returns the lines after n and a channel with the next ones, closed when
// the watcher is too slow. ok is false when there are too many watchers.
func (c *Console) Watch(after uint64, admin bool) (history []Line, next <-chan Line, stop func(), ok bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	places := maxWatchers
	if !admin {
		places -= adminPlaces
	}
	if len(c.watchers) >= places {
		return nil, nil, nil, false
	}
	for i := range c.lines {
		if l := c.lines[(c.first+i)%len(c.lines)]; l.N > after {
			history = append(history, l)
		}
	}
	w := make(chan Line, watchBuffer)
	c.watchers[w] = struct{}{}
	return history, w, func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		if _, on := c.watchers[w]; on {
			delete(c.watchers, w)
			close(w)
		}
	}, true
}

var escapes = regexp.MustCompile(`\x1b(\[[0-?]*[ -/]*[@-~]|\][^\x07\x1b]*(\x07|\x1b\\)?|[@-Z\\-_])`)

// clean drops terminal escapes, control characters and the marks that reorder
// text on screen: a console line comes from players too.
func clean(s string) string {
	s = escapes.ReplaceAllString(strings.ToValidUTF8(s, "\uFFFD"), "")
	return strings.Map(func(r rune) rune {
		if r != '\t' && (unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r)) {
			return -1
		}
		return r
	}, s)
}
