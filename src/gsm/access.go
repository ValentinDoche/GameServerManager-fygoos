package gsm

import (
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/netip"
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

// canRead reports whether r comes from the FygoOS window, whoever the user is. The
// console and the settings of a server may hold passwords: the port, and the other
// processes of the NAS, only get names, ports and states.
func (a *Access) canRead(r *http.Request) bool {
	uid, ok := a.peerUID(r)
	if !ok {
		return a.dev && isLocal(r)
	}
	return slices.Contains(a.uids, uid)
}

// canEdit reports whether r comes from the FygoOS window of an admin. The
// reason of a refusal goes to the log.
func (a *Access) canEdit(r *http.Request) bool {
	uid, ok := a.peerUID(r)
	if !ok {
		if a.dev && isLocal(r) {
			return true
		}
		a.logOnce("view only: request from the port, or from a socket peer that is unknown")
		return false
	}
	values := r.Header.Values(adminHeader)
	if !slices.Contains(a.uids, uid) {
		a.logOnce(fmt.Sprintf("view only: socket peer uid=%d is not allowed, %s", uid, describe(values)))
		return false
	}
	if !isAdmin(values) {
		a.logOnce(fmt.Sprintf("view only: socket peer uid=%d is allowed, but not as an admin: %s", uid, describe(values)))
		return false
	}
	return true
}

func describe(values []string) string {
	return fmt.Sprintf("%d %s header(s) %.60q", len(values), adminHeader, strings.Join(values, "|"))
}

// isAdmin wants exactly one header with exactly the value "true", the one the
// FygoOS documentation gives. Anything else is a no: a list of the values that
// say no is never complete. TO CHECK on a NAS: the value that FygoOS really sends.
// If it is another one, admins are view only and the log shows the value.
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
