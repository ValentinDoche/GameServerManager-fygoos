package broker

import (
	"errors"
	"fmt"
	"io/fs"
	"net"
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

// closed says why others than root could change what is in a folder. The message
// is for the owner of the NAS: package/cmd/main gives the same.
func closed(path string, fi fs.FileInfo, sticky bool) error {
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return fmt.Errorf("%s: owner unknown", path)
	}
	if st.Uid == 0 && (fi.Mode().Perm()&0o022 == 0 || (sticky && fi.Mode()&fs.ModeSticky != 0)) {
		return nil
	}
	return fmt.Errorf("the folder %s can be changed by others than root (owner %d, group %d, mode %o): it must belong to root, and only root may write in it. Check it with: ls -ldn %s",
		path, st.Uid, st.Gid, fi.Mode().Perm(), path)
}
