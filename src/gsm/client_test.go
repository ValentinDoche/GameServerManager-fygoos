package gsm

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"gameservermanager-fygoos/gsm/wire"
)

func clientOf(t *testing.T, h http.HandlerFunc) *Client {
	t.Helper()
	s := httptest.NewServer(h)
	t.Cleanup(s.Close)
	return newClient(func(ctx context.Context) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, "tcp", s.Listener.Addr().String())
	})
}

func TestTheCodesOfTheBrokerComeThroughAndNothingElse(t *testing.T) {
	for body, want := range map[string]wire.Code{`{"code":"port_taken"}`: wire.CodePortTaken, `{"code":"<b>"}`: wire.CodeInternal, `oops`: wire.CodeInternal} {
		c := clientOf(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(409); io.WriteString(w, body) })
		wantCode(t, c.Do(t.Context(), "0123456789abcdef", "start"), want)
	}
	gone := newClient(func(context.Context) (net.Conn, error) { return nil, net.ErrClosed })
	_, err := gone.Servers(t.Context())
	wantCode(t, err, CodeNoBroker)
}

func TestABadIDIsNeverSentToTheBroker(t *testing.T) {
	c := clientOf(t, func(_ http.ResponseWriter, r *http.Request) { t.Errorf("sent %s", r.URL) })
	for _, id := range []string{"", "..", "../runtime", "0123456789ABCDEF"} {
		if c.Do(t.Context(), id, "remove") == nil || c.Input(t.Context(), id, "x") == nil || c.Install(t.Context(), id, wire.Install{}) == nil ||
			c.Logs(t.Context(), id, time.Time{}, nil) == nil {
			t.Errorf("%q accepted", id)
		}
	}
}

func TestALogIsReadUntilItsEndOrUntilTheReaderHasEnough(t *testing.T) {
	c := clientOf(t, func(w http.ResponseWriter, r *http.Request) {
		if got := r.URL.RawQuery; got != "since=2026-01-02T03%3A04%3A05.6Z" {
			t.Errorf("query %q", got)
		}
		w.Header().Set(wire.HeaderContainer, "abc")
		io.WriteString(w, `{"time":"2026-01-02T03:04:06Z","data":"b25l"}`+"\n"+`{"time":"2026-01-02T03:04:07Z","stderr":true,"data":"dHdv"}`+"\n")
	})
	for most, want := range map[int]string{5: "abc one false,abc two true,", 1: "abc one false,"} {
		got, n := "", 0
		err := c.Logs(t.Context(), "0123456789abcdef", time.Date(2026, 1, 2, 3, 4, 5, 6e8, time.UTC), func(from string, ch wire.Chunk) bool {
			got += from + " " + string(ch.Data)
			if ch.Stderr {
				got += " true,"
			} else {
				got += " false,"
			}
			n++
			return n < most
		})
		if err != nil || got != want {
			t.Errorf("%q, %v", got, err)
		}
	}
}
