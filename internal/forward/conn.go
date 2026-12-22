package forward

import (
	"bufio"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"sync"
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

// errProtocol is a peer that does not keep to connect.proto.
var errProtocol = errors.New("the peer sent an invalid piece")

// The kinds of a piece, in the upper two bits of its length. The two
// confirmations differ on purpose: a connection whose reader is slow must
// not hold what all connections share.
const (
	kindData    = 0 << 30 // n bytes follow; 0: the end mark
	kindArrived = 1 << 30 // the peer's oldest unconfirmed piece, of n bytes
	kindTaken   = 2 << 30 // n bytes were passed on; as many more may come
	kindMask    = 3 << 30
)

const (
	maxPiece = 16 << 10
	// overhead is what a piece costs beside its bytes: its head, the two
	// confirmations it causes, and what the layers below add.
	overhead = 64
	// streamWindow is how much a connection may have sent and not yet
	// passed on. A yamux stream takes 256 KiB, but the receiver may keep
	// half of that to itself before it says that there is room again. This
	// and the confirmations of as much in the other direction (8 bytes for
	// a piece, at most an eighth) fit into the rest. So a confirmation can
	// always be sent, and the two sides never wait for each other.
	streamWindow = 112 << 10
)

// Conn is the stream of one forwarded connection, in the pieces that
// connect.proto describes. The mark for the end is needed: closing a yamux
// stream half-way gives the other half five more minutes, and a lost link
// would look like the end of a file.
type Conn struct {
	stream io.ReadWriteCloser
	budget *budget
	// release drops what else ends the stream; may be nil.
	release func() bool

	writing sync.Mutex // one piece at a time
	buf     []byte     // of Write

	done chan struct{} // closed when nothing more is received

	mu       sync.Mutex
	changed  chan struct{} // closed and replaced at each change below
	pieces   [][]byte      // received, not yet read
	stored   int           // their size with overhead, and what is untold
	untold   int           // read, but not yet confirmed as taken
	ended    bool          // the peer sent its end mark
	sent     bool          // so did this side
	credit   int           // what may still be sent
	underway []sentPiece   // not yet confirmed
	err      error         // after done: why, nil if both sides had ended
}

type sentPiece struct {
	size int
	at   time.Time
}

// newConn returns the Conn on a stream whose request was answered.
func newConn(stream io.ReadWriteCloser, b *budget) *Conn {
	c := &Conn{stream: stream, budget: b, credit: streamWindow, done: make(chan struct{}), changed: make(chan struct{})}
	go c.receive()
	return c
}

// change runs f and wakes those who wait for a change.
func (c *Conn) change(f func()) {
	c.mu.Lock()
	defer c.mu.Unlock()
	f()
	close(c.changed)
	c.changed = make(chan struct{})
}

// receive takes in pieces until the stream ends.
func (c *Conn) receive() {
	r := bufio.NewReaderSize(c.stream, 4<<10)
	var err error
	for err == nil {
		err = c.receivePiece(r)
	}
	c.change(func() {
		if !errors.Is(err, io.EOF) || !c.ended || !c.sent {
			c.err = cut(err)
		}
		for _, p := range c.underway {
			c.budget.drop(p.size)
		}
		c.underway = nil
		close(c.done)
	})
}

func (c *Conn) receivePiece(r io.Reader) error {
	var head [4]byte
	if _, err := io.ReadFull(r, head[:]); err != nil {
		return err
	}
	v := binary.BigEndian.Uint32(head[:])
	n := int(v &^ kindMask)
	switch v & kindMask {
	case kindArrived:
		return c.confirmed(n)
	case kindTaken:
		if n > streamWindow {
			return errProtocol
		}
		c.change(func() { c.credit += n })
		return nil
	case kindData:
		return c.receiveData(r, n)
	}
	return errProtocol
}

func (c *Conn) receiveData(r io.Reader, n int) error {
	c.mu.Lock()
	ok := !c.ended && n <= maxPiece && (n == 0 || c.stored+n+overhead <= streamWindow)
	c.mu.Unlock()
	if !ok {
		return errProtocol
	}
	if n == 0 {
		c.change(func() { c.ended = true })
		return nil
	}
	data := make([]byte, n)
	if _, err := io.ReadFull(r, data); err != nil {
		return cut(err)
	}
	c.change(func() {
		c.pieces = append(c.pieces, data)
		c.stored += n + overhead
	})
	// If the stream broke, the next read says so.
	_ = c.send(kindArrived, n, nil)
	return nil
}

// confirmed is the arrival of the oldest piece under way.
func (c *Conn) confirmed(n int) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.underway) == 0 || c.underway[0].size != n+overhead {
		return errProtocol
	}
	c.budget.arrived(c.underway[0].size, c.underway[0].at, time.Now())
	c.underway = c.underway[1:]
	return nil
}

// send writes one piece.
func (c *Conn) send(kind uint32, n int, data []byte) error {
	c.writing.Lock()
	defer c.writing.Unlock()
	c.buf = append(binary.BigEndian.AppendUint32(c.buf[:0], kind|uint32(n)), data...)
	_, err := c.stream.Write(c.buf)
	return err
}

func (c *Conn) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	for {
		c.mu.Lock()
		if len(c.pieces) > 0 {
			break
		}
		ended, err, changed := c.ended, c.err, c.changed
		c.mu.Unlock()
		switch {
		case err != nil && !ended:
			return 0, err
		case ended:
			return 0, io.EOF
		}
		<-changed
	}
	n := copy(p, c.pieces[0])
	c.untold += n
	if c.pieces[0] = c.pieces[0][n:]; len(c.pieces[0]) == 0 {
		c.pieces = c.pieces[1:]
		c.untold += overhead
	}
	taken := 0
	if c.untold >= streamWindow/4 {
		taken = c.untold
		c.stored -= taken
		c.untold = 0
	}
	c.mu.Unlock()
	if taken > 0 {
		_ = c.send(kindTaken, taken, nil)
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
		if err := c.writePiece(piece); err != nil {
			return n, err
		}
		n += len(piece)
		p = p[len(piece):]
	}
	return n, nil
}

func (c *Conn) writePiece(data []byte) error {
	size := len(data) + overhead
	if err := c.reserve(size); err != nil {
		return err
	}
	if err := c.budget.take(size, c.done); err != nil {
		return err
	}
	c.mu.Lock()
	if c.isDone() {
		c.mu.Unlock()
		c.budget.drop(size)
		return errClosed
	}
	c.underway = append(c.underway, sentPiece{size, time.Now()})
	c.mu.Unlock()
	return c.send(kindData, len(data), data)
}

// reserve waits until the peer has room for size.
func (c *Conn) reserve(size int) error {
	for {
		c.mu.Lock()
		ok, changed := c.credit >= size, c.changed
		if ok {
			c.credit -= size
		}
		c.mu.Unlock()
		if ok {
			return nil
		}
		if c.isDone() {
			return errClosed
		}
		<-changed
	}
}

func (c *Conn) isDone() bool {
	select {
	case <-c.done:
		return true
	default:
		return false
	}
}

// CloseWrite sends the end mark.
func (c *Conn) CloseWrite() error {
	c.mu.Lock()
	c.sent = true
	c.mu.Unlock()
	return c.send(kindData, 0, nil)
}

// broken waits until the stream ends or ctx does. It returns an error if
// that was before both sides had sent everything.
func (c *Conn) broken(ctx context.Context) error {
	select {
	case <-ctx.Done():
		return nil
	case <-c.done:
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.err
}

// Close closes the stream and ends reads and writes that wait.
func (c *Conn) Close() error {
	if c.release != nil {
		c.release()
	}
	err := closeStream(c.stream)
	<-c.done
	return err
}

// closeStream closes a stream for both directions at once.
func closeStream(s io.Closer) error {
	if d, ok := s.(interface{ SetDeadline(time.Time) error }); ok {
		_ = d.SetDeadline(time.Now())
	}
	return s.Close()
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
	// A peer may give up after its end, while the other direction runs and
	// nothing reads from it.
	for _, e := range []End{a, b} {
		if c, ok := e.(*Conn); ok {
			go func() {
				if err := c.broken(ctx); err != nil {
					cancel(err)
				}
			}()
		}
	}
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
	return n
}
