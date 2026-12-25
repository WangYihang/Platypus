package link

import (
	"errors"
	"io"
	"sync"
	"time"

	"github.com/hashicorp/yamux"
)

// stream is a yamux stream whose calls end with the session. Those of yamux run
// in circles from then until the connection has closed, which takes seconds on a
// busy server: with hundreds of links they leave it no processor time at all.
type stream struct {
	*yamux.Stream
	calls *calls
}

// calls are the streams of a session with a Read or Write under way.
type calls struct {
	mu   sync.Mutex
	over bool
	now  map[*yamux.Stream]int
}

var past = time.Unix(1, 0)

// end ends the calls under way and all that follow. What has arrived can still
// be read.
func (c *calls) end() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.over = true
	for st := range c.now {
		_ = st.SetDeadline(past)
	}
}

func (c *calls) begin(st *yamux.Stream) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.now == nil {
		c.now = map[*yamux.Stream]int{}
	}
	c.now[st]++
	if c.over {
		_ = st.SetDeadline(past)
	}
}

// done returns err, or instead for a call that end has ended.
func (c *calls) done(st *yamux.Stream, err, instead error) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.now[st]--; c.now[st] == 0 {
		delete(c.now, st)
	}
	if c.over && errors.Is(err, yamux.ErrTimeout) {
		return instead
	}
	return err
}

func (c *calls) ended() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.over
}

func (s *stream) Read(p []byte) (int, error) {
	s.calls.begin(s.Stream)
	n, err := s.Stream.Read(p)
	if errors.Is(err, yamux.ErrTimeout) && s.calls.ended() {
		// The deadline of end can win against data that arrived just before it.
		// Another Read looks at the data first.
		n, err = s.Stream.Read(p)
	}
	return n, s.calls.done(s.Stream, err, io.EOF)
}

func (s *stream) Write(p []byte) (int, error) {
	s.calls.begin(s.Stream)
	n, err := s.Stream.Write(p)
	return n, s.calls.done(s.Stream, err, yamux.ErrSessionShutdown)
}

// set sets a deadline, unless the session is over: end has set it then.
func (s *stream) set(deadline func(time.Time) error, t time.Time) error {
	s.calls.mu.Lock()
	defer s.calls.mu.Unlock()
	if s.calls.over {
		t = past
	}
	return deadline(t)
}

func (s *stream) SetDeadline(t time.Time) error      { return s.set(s.Stream.SetDeadline, t) }
func (s *stream) SetReadDeadline(t time.Time) error  { return s.set(s.Stream.SetReadDeadline, t) }
func (s *stream) SetWriteDeadline(t time.Time) error { return s.set(s.Stream.SetWriteDeadline, t) }
