package sshserve

import (
	"bytes"
	"io"
	"net"
	"sync"
	"time"
)

// stream is the connection of the caller as the SSH library wants it. Once it is
// closed, its Read and Write return, also if those of the caller hang.
type stream struct {
	conn io.ReadWriteCloser
	in   *io.PipeReader

	over chan struct{} // closed by Close
	end  sync.Once

	writing sync.Mutex
	out     chan []byte
	wrote   chan written
}

type written struct {
	n   int
	err error
}

func newStream(conn io.ReadWriteCloser) *stream {
	in, fill := io.Pipe()
	s := &stream{conn: conn, in: in, over: make(chan struct{}), out: make(chan []byte), wrote: make(chan written)}
	go func() {
		_, err := io.Copy(fill, onlyReader{conn})
		_ = fill.CloseWithError(err) // nil is the end
	}()
	go s.write()
	return s
}

// onlyReader keeps io.Copy from other methods of a connection.
type onlyReader struct{ io.Reader }

func (s *stream) write() {
	for {
		select {
		case p := <-s.out:
			n, err := s.conn.Write(p)
			select {
			case s.wrote <- written{n, err}:
			case <-s.over:
				return
			}
		case <-s.over:
			return
		}
	}
}

func (s *stream) Read(p []byte) (int, error) { return s.in.Read(p) }

func (s *stream) Write(p []byte) (int, error) {
	s.writing.Lock()
	defer s.writing.Unlock()
	select {
	case <-s.over:
		return 0, net.ErrClosed
	default:
	}
	// A copy, as the caller can go on with p while a Write still hangs.
	select {
	case s.out <- bytes.Clone(p):
	case <-s.over:
		return 0, net.ErrClosed
	}
	select {
	case w := <-s.wrote:
		return w.n, w.err
	case <-s.over:
		return 0, net.ErrClosed
	}
}

func (s *stream) Close() (err error) {
	s.end.Do(func() {
		close(s.over)
		_ = s.in.CloseWithError(net.ErrClosed)
		err = s.conn.Close()
	})
	return err
}

// The library wants a net.Conn. Nothing asks for these.

func (s *stream) LocalAddr() net.Addr              { return &net.TCPAddr{} }
func (s *stream) RemoteAddr() net.Addr             { return &net.TCPAddr{} }
func (s *stream) SetDeadline(time.Time) error      { return nil }
func (s *stream) SetReadDeadline(time.Time) error  { return nil }
func (s *stream) SetWriteDeadline(time.Time) error { return nil }
