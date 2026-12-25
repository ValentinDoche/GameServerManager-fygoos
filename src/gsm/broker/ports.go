package broker

import (
	"net"
	"strconv"
)

// portFree tries to listen on a port of the host. Docker may still refuse it
// later: something can take it in between.
func portFree(b PortBinding) bool {
	addr := ":" + strconv.Itoa(b.Port)
	if b.Proto == "udp" {
		c, err := net.ListenPacket("udp", addr)
		if err != nil {
			return false
		}
		c.Close()
		return true
	}
	l, err := net.Listen("tcp", addr)
	if err != nil {
		return false
	}
	l.Close()
	return true
}
