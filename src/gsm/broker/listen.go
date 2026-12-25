package broker

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"time"
)

// contextOf ends with the request or with the broker.
func contextOf(r *http.Request, b *Broker) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(r.Context())
	stop := context.AfterFunc(b.ctx, cancel)
	return ctx, func() { stop(); cancel() }
}

// peers lets in only the connections of some users, as the kernel names them.
type peers struct {
	net.Listener
	uid     func(net.Conn) (uint32, error)
	allowed []uint32
	said    map[uint32]bool
}

func (p *peers) Accept() (net.Conn, error) {
	for {
		c, err := p.Listener.Accept()
		if err != nil {
			return nil, err
		}
		uid, err := p.uid(c)
		if err == nil && slices.Contains(p.allowed, uid) {
			return c, nil
		}
		if !p.said[uid] && len(p.said) < 20 { // once per user: the log must not fill up
			p.said[uid] = true
			log.Printf("connection refused to uid %d (%v)", uid, err)
		}
		c.Close()
	}
}

// Listen makes the socket of the broker, for webUID only.
func Listen(path string, webUID, webGID int) (net.Listener, error) {
	if fi, err := os.Lstat(path); err == nil {
		if fi.Mode().Type() != fs.ModeSocket {
			return nil, fmt.Errorf("%s exists and is not a socket", path)
		}
		if err := os.Remove(path); err != nil {
			return nil, err
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	l, err := listenPrivate(path)
	if err != nil {
		return nil, err
	}
	if err := os.Lchown(path, webUID, webGID); err != nil {
		l.Close()
		return nil, err
	}
	return &peers{Listener: l, uid: peerUID, allowed: []uint32{0, uint32(webUID)}, said: map[uint32]bool{}}, nil
}

// Serve answers on l until ctx is done.
func (b *Broker) Serve(ctx context.Context, l net.Listener) error {
	s := &http.Server{Handler: b.Handler(), ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 2 * time.Minute, MaxHeaderBytes: 8 << 10}
	failed := make(chan error, 1)
	go func() { failed <- s.Serve(l) }()
	select {
	case err := <-failed:
		return err
	case <-ctx.Done():
	}
	b.cancel() // ends the logs, and leaves the games running
	grace, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if s.Shutdown(grace) != nil {
		s.Close()
	}
	return nil
}

// Trusted refuses a path that somebody else than root could replace while the
// broker, or Docker for it, uses it: every folder on the way must belong to root
// and be closed to the writing of others. A sticky folder, as /tmp, may be open
// when it is not the last one: there, nobody moves what belongs to root. The last
// part may not exist yet.
func Trusted(path string) error {
	path, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	if fi, err := os.Lstat(path); err == nil && fi.IsDir() {
		if err := closed(path, fi, false); err != nil {
			return err
		}
	} else if err == nil && fi.Mode().Type() == fs.ModeSymlink {
		return fmt.Errorf("%s is a link", path)
	}
	dir, err := filepath.EvalSymlinks(filepath.Dir(path))
	if err != nil {
		return err
	}
	for {
		fi, err := os.Lstat(dir)
		if err != nil {
			return err
		}
		if err := closed(dir, fi, true); err != nil {
			return err
		}
		if up := filepath.Dir(dir); up != dir {
			dir = up
			continue
		}
		return nil
	}
}
