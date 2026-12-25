package gsm

import (
	"fmt"
	"strings"
	"testing"

	"gameservermanager-fygoos/gsm/wire"
)

func TestTheHistoryKeepsTheLastLinesInOrder(t *testing.T) {
	c := NewConsole()
	for i := range historyLines + 10 {
		c.Say("stdout", fmt.Sprint(i))
	}
	h, _, stop, _ := c.Watch(0, true)
	defer stop()
	if len(h) != historyLines || h[0].Text != "10" || h[historyLines-1].Text != fmt.Sprint(historyLines+9) {
		t.Errorf("%d lines, from %q", len(h), h[0].Text)
	}
	h, _, stop2, _ := c.Watch(h[len(h)-1].N-1, true)
	defer stop2()
	if len(h) != 1 {
		t.Errorf("%d lines after the one before last, want 1", len(h))
	}
}

func TestAVeryLongLineIsCut(t *testing.T) {
	c := NewConsole()
	for range 100 {
		c.Write(wire.Chunk{Data: []byte(strings.Repeat("x", maxLine))})
	}
	got := c.Write(wire.Chunk{Data: []byte("\nnext\n")})
	if len(got) != 2 || len(got[0]) != maxLine || got[1] != "next" {
		t.Errorf("%d lines, the first of %d bytes", len(got), len(got[0]))
	}
}

func TestASlowWatcherIsCut(t *testing.T) {
	c := NewConsole()
	_, slow, stop, _ := c.Watch(0, true)
	defer stop()
	for range watchBuffer + 1 {
		c.Say("stdout", "x")
	}
	n := 0
	for range slow { // ends: the channel is closed
		n++
	}
	if n != watchBuffer {
		t.Errorf("%d lines, want %d", n, watchBuffer)
	}
}

func TestALineCannotDriveATerminalOrReorderText(t *testing.T) {
	for in, want := range map[string]string{
		"\x1b[31mred\x1b[0m":        "red",
		"\x1b]0;title\x07text":      "text",
		"a\rb\x00c\x08":             "abc",
		"tab\tkept":                 "tab\tkept",
		"\u200e[All] \u202egnp.exe": "[All] gnp.exe",
		"bad \xff utf-8":            "bad \uFFFD utf-8",
		"<img onerror=x>":           "<img onerror=x>", // the UI only uses textContent
	} {
		if got := clean(in); got != want {
			t.Errorf("clean(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestPlacesAreKeptForAdmins(t *testing.T) {
	c := NewConsole()
	count := func(admin bool) (n int) {
		for {
			if _, _, _, ok := c.Watch(0, admin); !ok {
				return n
			}
			n++
		}
	}
	if n := count(false); n != maxWatchers-adminPlaces {
		t.Errorf("%d places for the others", n)
	}
	if n := count(true); n != adminPlaces {
		t.Errorf("%d places left for admins", n)
	}
}
