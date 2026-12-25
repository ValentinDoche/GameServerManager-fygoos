//go:build !linux

package broker

import (
	"errors"
	"io/fs"
	"net"
)

var errLinux = errors.New("only on Linux")

func peerUID(net.Conn) (uint32, error)               { return 0, errLinux }
func listenPrivate(string) (net.Listener, error)     { return nil, errLinux }
func closed(string, fs.FileInfo, []int, []int) error { return errLinux }
