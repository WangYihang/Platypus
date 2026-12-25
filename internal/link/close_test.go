package link

import (
	"context"
	"errors"
	"io"
	"net"
	"testing"
	"time"

	"github.com/hashicorp/yamux"
)

// slowClose is a connection that takes until free is closed to close.
type slowClose struct {
	net.Conn
	free chan struct{}
}

func (c slowClose) Close() error {
	<-c.free
	return c.Conn.Close()
}

// The calls on the streams end before the connection has closed: those of
// yamux run in circles until then.
func TestStreamsEndBeforeTheConnection(t *testing.T) {
	for name, end := range map[string]func(*Session) error{
		"closed here": (*Session).Close,
		"broken":      func(s *Session) error { return s.sess.Close() }, // as yamux does
	} {
		t.Run(name, func(t *testing.T) {
			a, b := net.Pipe()
			conn := slowClose{a, make(chan struct{})}
			s, err := NewServerSession(conn)
			if err != nil {
				t.Fatal(err)
			}
			peer, err := NewClientSession(b)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = peer.Close() }()
			opened, err := s.OpenRaw(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			theirs, err := peer.OpenRaw(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			if _, err := theirs.Write([]byte("x")); err != nil {
				t.Fatal(err)
			}
			accepted, err := s.AcceptRaw()
			if err != nil {
				t.Fatal(err)
			}
			arrived := make([]byte, 1)
			if _, err := io.ReadFull(accepted, arrived); err != nil {
				t.Fatal(err)
			}

			reads, writes := make(chan error, 2), make(chan error, 1)
			for _, st := range []io.Reader{opened, accepted} {
				go func() {
					_, err := st.Read(make([]byte, 1))
					reads <- err
				}()
			}
			go func() {
				_, err := opened.Write(make([]byte, 1<<20)) // nobody reads it
				writes <- err
			}()
			time.Sleep(50 * time.Millisecond)
			closed := make(chan error, 1)
			go func() { closed <- end(s) }()
			for range 3 {
				select {
				case err := <-reads:
					if !errors.Is(err, io.EOF) {
						t.Errorf("a read ended with %v", err)
					}
				case err := <-writes:
					if !errors.Is(err, yamux.ErrSessionShutdown) {
						t.Errorf("the write ended with %v", err)
					}
				case <-time.After(5 * time.Second):
					t.Fatal("a call goes on until the connection has closed")
				}
			}
			_ = accepted.SetReadDeadline(time.Time{}) // must not start it again
			if _, err := accepted.Read(arrived); !errors.Is(err, io.EOF) {
				t.Errorf("a later read ended with %v", err)
			}
			select {
			case <-closed:
				t.Error("the connection had closed before")
			default:
			}
			close(conn.free)
			if err := <-closed; err != nil {
				t.Error(err)
			}
			if _, err := s.AcceptRaw(); !errors.Is(err, io.EOF) {
				t.Errorf("a session closed here ends with %v, want a plain end", err)
			}
		})
	}
}
