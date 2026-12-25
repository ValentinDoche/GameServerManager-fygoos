package broker

import (
	"errors"
	"fmt"
	"io/fs"
	"net"
	"slices"
	"syscall"
)

// peerUID returns the user of the process that opened a connection.
func peerUID(c net.Conn) (uid uint32, err error) {
	u, ok := c.(*net.UnixConn)
	if !ok {
		return 0, errors.New("not a Unix socket")
	}
	raw, err := u.SyscallConn()
	if err != nil {
		return 0, err
	}
	var cred *syscall.Ucred
	cerr := raw.Control(func(fd uintptr) {
		cred, err = syscall.GetsockoptUcred(int(fd), syscall.SOL_SOCKET, syscall.SO_PEERCRED)
	})
	if err = errors.Join(cerr, err); err != nil {
		return 0, err
	}
	return cred.Uid, nil
}

// listenPrivate makes a socket that is 0600 from the start. Called before
// anything else runs: the mask is the one of the whole process.
func listenPrivate(path string) (net.Listener, error) {
	old := syscall.Umask(0o177)
	defer syscall.Umask(old)
	return net.Listen("unix", path)
}

func closed(path string, fi fs.FileInfo, uids, gids []int) error {
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return fmt.Errorf("%s: owner unknown", path)
	}
	mode := fi.Mode()
	switch {
	case slices.Contains(uids, int(st.Uid)):
		return fmt.Errorf("%s belongs to uid %d, which could replace what is in it", path, st.Uid)
	case mode.Perm()&0o020 != 0 && slices.Contains(gids, int(st.Gid)),
		mode.Perm()&0o002 != 0 && mode&fs.ModeSticky == 0:
		return fmt.Errorf("%s (%s) can be written by a user that is not trusted", path, mode)
	}
	return nil
}
