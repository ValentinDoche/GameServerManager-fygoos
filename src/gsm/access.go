package gsm

import (
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
)

const (
	adminHeader    = "X-Trim-Isadmin"
	maxRefusalLogs = 20 // distinct refusals logged, so a local process can't fill the log
)

// Access decides who may change anything. The socket is open to
// every local user, so what a request says about itself (X-Trim-Isadmin) only
// counts when the process that sent it is the FygoOS gateway, known by its UID.
type Access struct {
	peerUID func(*http.Request) (uid uint32, ok bool)
	uids    []uint32
	dev     bool

	mu     sync.Mutex
	logged map[string]bool
}

// NewAccess allows root and the users in uids. peerUID returns the UID of the
// process connected to the socket, ok only when it is known
// (gateway.PeerUID): never on the port.
func NewAccess(peerUID func(*http.Request) (uint32, bool), uids []uint32) *Access {
	return &Access{peerUID: peerUID, uids: append([]uint32{0}, uids...), logged: map[string]bool{}}
}

// AllowDev lets the port on 127.0.0.1 make changes, for local trials without a
// FygoOS window. It refuses to do so as root.
func (a *Access) AllowDev(euid int) error {
	if euid == 0 {
		return errors.New("refused as root")
	}
	a.dev = true
	return nil
}

// isLocal wants a loopback peer and a loopback Host: without the second check,
// a web page whose name resolves to 127.0.0.1 would count as local.
func isLocal(r *http.Request) bool {
	peer, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil || !peer.Addr().Unmap().IsLoopback() {
		return false
	}
	host := r.Host
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	return host == "127.0.0.1" || host == "localhost"
}

// ParseUIDs reads a comma-separated list of UIDs; empty means none.
func ParseUIDs(list string) ([]uint32, error) {
	if strings.TrimSpace(list) == "" {
		return nil, nil
	}
	var uids []uint32
	for s := range strings.SplitSeq(list, ",") {
		uid, err := strconv.ParseUint(strings.TrimSpace(s), 10, 32)
		if err != nil {
			return nil, fmt.Errorf("bad UID %q in %q", s, list)
		}
		uids = append(uids, uint32(uid))
	}
	return uids, nil
}

// Right is what somebody may do with a server.
type Right string

const (
	RightView    Right = "view"
	RightConsole Right = "console"
	RightFiles   Right = "files"
	RightPower   Right = "power"
	RightAdmin   Right = "admin" // its settings, its deletion, and adding servers
)

// User is who sends a request, as FygoOS says.
type User struct {
	UID   int64 // unknownUID when FygoOS did not say
	Name  string
	Admin bool
}

const unknownUID = -1

// who identifies the sender of r. ok is false when r does not come from the FygoOS
// window: nothing it says about itself counts then.
func (a *Access) who(r *http.Request) (u User, ok bool) {
	uid, known := a.peerUID(r)
	if !known {
		if a.dev && isLocal(r) {
			return User{UID: unknownUID, Name: "dev", Admin: true}, true
		}
		a.logOnce("refused: request from the port, or from a socket peer that is unknown")
		return User{UID: unknownUID}, false
	}
	values := r.Header.Values(adminHeader)
	if !slices.Contains(a.uids, uid) {
		a.logOnce(fmt.Sprintf("refused: socket peer uid=%d is not allowed, %s", uid, describe(values)))
		return User{UID: unknownUID}, false
	}
	u = User{UID: unknownUID, Admin: isAdmin(values)}
	if ids := r.Header.Values("X-Trim-Userid"); len(ids) == 1 {
		if n, err := strconv.ParseUint(ids[0], 10, 32); err == nil {
			u.UID = int64(n)
		}
	}
	if names := r.Header.Values("X-Trim-Username"); len(names) == 1 && len(names[0]) <= 256 {
		u.Name = clean(names[0])
	}
	if !u.Admin {
		a.logOnce(fmt.Sprintf("refused: socket peer uid=%d is allowed, but not as an admin: %s", uid, describe(values)))
	}
	return u, true
}

// may is the only place that decides. s is nil for what is about no server. In
// V1 only the admins of FygoOS pass; the owner and the grants of a server are
// kept (see Record) and will be read here, and nowhere else.
func (a *Access) may(u User, _ Right, _ *Record) bool { return u.Admin }

// sameOrigin refuses a change that a browser says comes from another site. The
// port is only compared when both sides give one: FygoOS passes the Host without
// the port of its web UI. A request without these headers is not from a page.
func sameOrigin(r *http.Request) bool {
	if site := r.Header.Values("Sec-Fetch-Site"); len(site) > 1 || (len(site) == 1 && site[0] != "same-origin") {
		return false
	}
	origin := r.Header.Values("Origin")
	if len(origin) == 0 {
		return true
	}
	u, err := url.Parse(origin[0])
	if len(origin) > 1 || err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return false
	}
	host := url.URL{Host: r.Host}
	return strings.EqualFold(u.Hostname(), host.Hostname()) && (host.Port() == "" || u.Port() == "" || u.Port() == host.Port())
}

func describe(values []string) string {
	return fmt.Sprintf("%d %s header(s) %.60q", len(values), adminHeader, strings.Join(values, "|"))
}

// isAdmin wants exactly one header with exactly the value "true", the one the
// FygoOS documentation gives. Anything else is a no: a list of the values that
// say no is never complete. TO CHECK on a NAS: the value that FygoOS really sends.
// If it is another one, admins are refused and the log shows the value.
func isAdmin(values []string) bool {
	return len(values) == 1 && values[0] == "true"
}

// logOnce logs each distinct message once, up to maxRefusalLogs of them.
func (a *Access) logOnce(msg string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.logged[msg] || len(a.logged) >= maxRefusalLogs {
		return
	}
	a.logged[msg] = true
	log.Print(msg)
}
