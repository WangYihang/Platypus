package ingress

import (
	"net"

	"golang.org/x/sys/unix"
)

const maxUnsent = 128 * 1024

// limitUnsent does its best: a connection without the limit only shows
// coarser progress.
func limitUnsent(c *net.TCPConn) {
	raw, err := c.SyscallConn()
	if err != nil {
		return
	}
	_ = raw.Control(func(fd uintptr) {
		_ = unix.SetsockoptInt(int(fd), unix.IPPROTO_TCP, unix.TCP_NOTSENT_LOWAT, maxUnsent)
	})
}
