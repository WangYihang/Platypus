package forward

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"sync"
	"sync/atomic"
	"time"
)

// End is one side of a relay: a TCP connection or a Conn.
type End interface {
	io.ReadWriter
	// CloseWrite says that nothing more is sent.
	CloseWrite() error
	// Close ends it after both sides said so.
	Close() error
	// Abort ends it at once, in a way that the peer sees as an error.
	Abort()
}

// errCut is a stream that ended without the end mark.
var errCut = errors.New("the connection was cut")

const maxPiece = 32 << 10

// Conn is the stream of one forwarded connection, in the pieces that
// connect.proto describes. The marks for the end are needed: closing a
// yamux stream half-way gives the other half five more minutes, and
// a lost link would look like the end of a file.
type Conn struct {
	stream io.ReadWriteCloser
	left   uint32 // of the piece being read
	ended  bool   // the peer sent its end mark
	buf    []byte // of Write
	sent   atomic.Bool
	// release drops what else ends the stream; may be nil.
	release func() bool
}

// NewConn returns the Conn on a stream whose request was answered.
func NewConn(stream io.ReadWriteCloser) *Conn { return &Conn{stream: stream} }

func (c *Conn) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	for c.left == 0 {
		if c.ended {
			return 0, io.EOF
		}
		var head [4]byte
		if _, err := io.ReadFull(c.stream, head[:]); err != nil {
			return 0, cut(err)
		}
		c.left = binary.BigEndian.Uint32(head[:])
		c.ended = c.left == 0
	}
	n, err := c.stream.Read(p[:min(len(p), int(c.left))])
	c.left -= uint32(n)
	if err != nil && (n == 0 || !errors.Is(err, io.EOF)) {
		return n, cut(err)
	}
	return n, nil
}

func cut(err error) error {
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return errCut
	}
	return err
}

func (c *Conn) Write(p []byte) (n int, err error) {
	for len(p) > 0 {
		piece := p[:min(len(p), maxPiece)]
		c.buf = append(binary.BigEndian.AppendUint32(c.buf[:0], uint32(len(piece))), piece...)
		if _, err := c.stream.Write(c.buf); err != nil {
			return n, err
		}
		n += len(piece)
		p = p[len(piece):]
	}
	return n, nil
}

// CloseWrite sends the end mark.
func (c *Conn) CloseWrite() error {
	c.sent.Store(true)
	_, err := c.stream.Write(make([]byte, 4))
	return err
}

// hungUp waits, after the peer's end mark, until the peer closes the
// stream, and reports whether that was too early.
func (c *Conn) hungUp() bool {
	_, _ = c.stream.Read(make([]byte, 1))
	return !c.sent.Load()
}

// Close closes the stream and ends reads and writes that wait.
func (c *Conn) Close() error {
	if c.release != nil {
		c.release()
	}
	if d, ok := c.stream.(interface{ SetDeadline(time.Time) error }); ok {
		_ = d.SetDeadline(time.Now())
	}
	return c.stream.Close()
}

// Abort is Close: without the end mark the peer sees a cut.
func (c *Conn) Abort() { _ = c.Close() }

// tcpEnd is a TCP connection as an End.
type tcpEnd struct{ *net.TCPConn }

// Abort resets the connection.
func (t tcpEnd) Abort() {
	_ = t.SetLinger(0)
	_ = t.Close()
}

// Relay copies between a and b until both have sent everything, one
// fails or ctx ends. Then both are closed: after an error or the end of
// ctx at once and as an error. It returns the bytes read from each.
func Relay(ctx context.Context, a, b End) (fromA, fromB int64, err error) {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	stop := context.AfterFunc(ctx, func() {
		a.Abort()
		b.Abort()
	})
	var wg sync.WaitGroup
	wg.Go(func() { fromA = pump(b, a, cancel) })
	wg.Go(func() { fromB = pump(a, b, cancel) })
	wg.Wait()
	if !stop() {
		return fromA, fromB, context.Cause(ctx)
	}
	return fromA, fromB, errors.Join(a.Close(), b.Close())
}

// pump copies src to dst up to the end of src and passes that on.
func pump(dst, src End, fail context.CancelCauseFunc) int64 {
	n, err := io.Copy(struct{ io.Writer }{dst}, struct{ io.Reader }{src})
	if err == nil {
		err = dst.CloseWrite()
	}
	if err != nil {
		fail(err)
		return n
	}
	// Nothing reads src from here on, but its peer may give up while the
	// other direction still runs.
	if c, ok := src.(*Conn); ok {
		go func() {
			if c.hungUp() {
				fail(errCut)
			}
		}()
	}
	return n
}
