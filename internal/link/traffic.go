package link

import (
	"net"
	"sync/atomic"
)

// countedConn counts the bytes of a connection: all streams with what the
// multiplexer adds, before encryption.
type countedConn struct {
	net.Conn
	in, out atomic.Int64
}

func (c *countedConn) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	c.in.Add(int64(n))
	return n, err
}

func (c *countedConn) Write(p []byte) (int, error) {
	n, err := c.Conn.Write(p)
	c.out.Add(int64(n))
	return n, err
}

// Traffic returns how many bytes the session has read and written since it
// began. A remote session does not know: the replica with the link does.
func (s *Session) Traffic() (in, out int64) {
	if s.counted == nil {
		return 0, 0
	}
	return s.counted.in.Load(), s.counted.out.Load()
}
