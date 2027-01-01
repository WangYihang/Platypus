// Package sshserve is the SSH server that people's own ssh, scp, rsync and
// editors reach through Platypus (docs/design/ssh-tools.md).
//
// The agent starts its own program again for each connection (Serve). That
// process becomes the user of the call before it reads a byte (Main), so the
// kernel keeps whatever it starts and opens to the rights of that user. SSH asks
// for no key and no password: Platypus let the person in, and nobody else can
// reach the input of the process.
package sshserve

import (
	"errors"
	"io"
	"net"
	"sync"
	"time"

	"github.com/WangYihang/Platypus/internal/link"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// maxData is the most of SSH in one frame.
const maxData = 32 << 10

// wire is the other end of the connection: SshFrames in and out. As a net.Conn
// it is the data in them.
type wire struct {
	in io.Reader

	outMu sync.Mutex
	out   io.Writer

	data *io.PipeReader // what the SSH client says

	mu      sync.Mutex
	lastID  uint32
	waiting map[uint32]chan *v2pb.SshAnswer
	closed  bool

	// user is the one that the SSH client named. It is there before the first ask.
	user string
}

var errGone = errors.New("the connection has ended")

func newWire(in io.Reader, out io.Writer) *wire {
	r, w := io.Pipe()
	c := &wire{in: in, out: out, data: r, waiting: map[uint32]chan *v2pb.SshAnswer{}}
	go func() { _ = w.CloseWithError(c.receive(w)) }()
	return c
}

// receive takes the frames of the server until there are no more.
func (c *wire) receive(data io.Writer) error {
	defer func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		c.closed = true
		for id, ch := range c.waiting {
			delete(c.waiting, id)
			close(ch)
		}
	}()
	for {
		var f v2pb.SshFrame
		if err := link.ReadFrame(c.in, &f); err != nil {
			return io.EOF
		}
		if a := f.GetAnswer(); a != nil {
			c.mu.Lock()
			if ch := c.waiting[a.GetId()]; ch != nil {
				delete(c.waiting, a.GetId())
				ch <- a
			}
			c.mu.Unlock()
		}
		if b := f.GetData(); len(b) > 0 {
			if _, err := data.Write(b); err != nil {
				return err
			}
		}
	}
}

func (c *wire) send(f *v2pb.SshFrame) error {
	c.outMu.Lock()
	defer c.outMu.Unlock()
	return link.WriteFrame(c.out, f)
}

// ask tells the server what is about to start, and waits until it may.
func (c *wire) ask(s *v2pb.SshStart) (*v2pb.SshAnswer, error) {
	ch := make(chan *v2pb.SshAnswer, 1)
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return nil, errGone
	}
	c.lastID++
	s.Id, s.User = c.lastID, &c.user
	c.waiting[s.Id] = ch
	c.mu.Unlock()
	if err := c.send(&v2pb.SshFrame{Payload: &v2pb.SshFrame_Start{Start: s}}); err != nil {
		return nil, err
	}
	a, ok := <-ch
	switch {
	case !ok:
		return nil, errGone
	case a.GetRefused() != "":
		return nil, errors.New(a.GetRefused())
	}
	return a, nil
}

func (c *wire) ended(id uint32) {
	_ = c.send(&v2pb.SshFrame{Payload: &v2pb.SshFrame_End{End: &v2pb.SshEnd{Id: id}}})
}

func (c *wire) Read(p []byte) (int, error) { return c.data.Read(p) }

func (c *wire) Write(p []byte) (int, error) {
	sent := 0
	for len(p) > 0 {
		n := min(len(p), maxData)
		if err := c.send(&v2pb.SshFrame{Payload: &v2pb.SshFrame_Data{Data: p[:n]}}); err != nil {
			return sent, err
		}
		sent, p = sent+n, p[n:]
	}
	return sent, nil
}

// Close ends reading. The process ends soon after, and with it the rest.
func (c *wire) Close() error { return c.data.Close() }

// The library wants a net.Conn. Nothing asks for these.

func (c *wire) LocalAddr() net.Addr              { return &net.TCPAddr{} }
func (c *wire) RemoteAddr() net.Addr             { return &net.TCPAddr{} }
func (c *wire) SetDeadline(time.Time) error      { return nil }
func (c *wire) SetReadDeadline(time.Time) error  { return nil }
func (c *wire) SetWriteDeadline(time.Time) error { return nil }
