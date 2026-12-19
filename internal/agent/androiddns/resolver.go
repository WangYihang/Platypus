//go:build android || linux

package androiddns

import (
	"context"
	"errors"
	"net"
	"sync"
	"time"
)

// resolverDial is installed as net.DefaultResolver.Dial. Go's resolver
// passes a fake nameserver address from its fallback list; we ignore it
// and answer over dnsproxyd instead.
func resolverDial(ctx context.Context, network, address string) (net.Conn, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return &streamConn{}, nil
}

// streamConn presents Go's pure resolver with a TCP-style DNS conn
// (two-byte length framing) while forwarding each query to dnsproxyd.
type streamConn struct {
	mu       sync.Mutex
	deadline time.Time
	wbuf     []byte
	rbuf     []byte
	closed   bool
}

var errClosed = errors.New("androiddns: use of closed conn")

func (c *streamConn) Write(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return 0, errClosed
	}
	c.wbuf = append(c.wbuf, p...)
	return len(p), nil
}

func (c *streamConn) Read(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return 0, errClosed
	}
	if len(c.rbuf) == 0 {
		if err := c.roundTripLocked(); err != nil {
			return 0, err
		}
	}
	n := copy(p, c.rbuf)
	c.rbuf = c.rbuf[n:]
	return n, nil
}

func (c *streamConn) roundTripLocked() error {
	if len(c.wbuf) < 2 {
		return errNoPendingQuery
	}
	msgLen := int(c.wbuf[0])<<8 | int(c.wbuf[1])
	if len(c.wbuf) < 2+msgLen {
		return errNoPendingQuery
	}
	msg := c.wbuf[2 : 2+msgLen]

	ctx := context.Background()
	var cancel context.CancelFunc
	if !c.deadline.IsZero() {
		ctx, cancel = context.WithDeadline(ctx, c.deadline)
		defer cancel()
	}
	ans, err := query(ctx, msg)
	if err != nil {
		return err
	}
	c.wbuf = c.wbuf[2+msgLen:]
	c.rbuf = append([]byte{byte(len(ans) >> 8), byte(len(ans))}, ans...)
	return nil
}

func (c *streamConn) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.closed = true
	return nil
}

func (c *streamConn) SetDeadline(t time.Time) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.deadline = t
	return nil
}

func (c *streamConn) SetReadDeadline(t time.Time) error  { return c.SetDeadline(t) }
func (c *streamConn) SetWriteDeadline(t time.Time) error { return nil }
func (c *streamConn) LocalAddr() net.Addr                { return fakeAddr{} }
func (c *streamConn) RemoteAddr() net.Addr               { return fakeAddr{} }

type fakeAddr struct{}

func (fakeAddr) Network() string { return "dnsproxyd" }
func (fakeAddr) String() string  { return "dnsproxyd" }
