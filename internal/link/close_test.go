package link

import (
	"errors"
	"io"
	"net"
	"testing"
)

// closing is told when the connection is closed.
type closing struct {
	net.Conn
	before func()
}

func (c closing) Close() error {
	c.before()
	return c.Conn.Close()
}

// The streams must not hear of the end before the connection is closed: until
// then their reads run in circles.
func TestCloseEndsTheConnectionFirst(t *testing.T) {
	a, b := net.Pipe()
	var s *Session
	first := true
	conn := closing{Conn: a, before: func() {
		select {
		case <-s.sess.CloseChan():
			if first {
				t.Error("the session ended before its connection")
			}
		default:
		}
		first = false
	}}
	var err error
	if s, err = NewServerSession(conn); err != nil {
		t.Fatal(err)
	}
	peer, err := NewClientSession(b)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = peer.Close() }()
	st, err := s.sess.OpenStream()
	if err != nil {
		t.Fatal(err)
	}
	read := make(chan error, 1)
	go func() {
		_, err := st.Read(make([]byte, 1))
		read <- err
	}()
	if err := s.Close(); err != nil {
		t.Error(err)
	}
	if err := <-read; !errors.Is(err, io.EOF) {
		t.Errorf("the read ended with %v", err)
	}
	if _, err := s.AcceptRaw(); !errors.Is(err, io.EOF) {
		t.Errorf("a session closed here ends with %v, want a plain end", err)
	}
}
