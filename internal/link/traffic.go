package link

import (
	"net"
	"sync/atomic"

	"github.com/hashicorp/yamux"
)

// countedConn counts the bytes of a connection: all streams with what the
// multiplexer adds, before encryption.
type countedConn struct {
	net.Conn
	in, out atomic.Int64
	closed  atomic.Bool
	onClose func()
}

// Close makes the errors that follow from it a plain end of the session.
func (c *countedConn) Close() error {
	c.closed.Store(true)
	c.onClose()
	return c.Conn.Close()
}

func (c *countedConn) reason(err error) error {
	if err != nil && c.closed.Load() {
		return yamux.ErrSessionShutdown
	}
	return err
}

func (c *countedConn) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	c.in.Add(int64(n))
	return n, c.reason(err)
}

func (c *countedConn) Write(p []byte) (int, error) {
	n, err := c.Conn.Write(p)
	c.out.Add(int64(n))
	return n, c.reason(err)
}

// Traffic returns how many bytes the session has read and written since it
// began. A remote session does not know: the replica with the link does.
func (s *Session) Traffic() (in, out int64) {
	if s.counted == nil {
		return 0, 0
	}
	return s.counted.in.Load(), s.counted.out.Load()
}
