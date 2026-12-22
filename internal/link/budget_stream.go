package link

import (
	"errors"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"github.com/hashicorp/yamux"
)

const (
	// pieceSize is how much of a stream goes at once.
	pieceSize = 16 << 10
	// overhead is about what a piece costs besides its bytes.
	overhead = 64
	// freeBytes of a stream may be under way outside the budget, so that a
	// key press or a short answer never waits for its turn.
	freeBytes = 4 << 10

	// sharedWindow is the receive window of each stream when both sides have
	// a budget. Without one, the window alone bounds what a stream has under
	// way, and that of yamux (256 KiB) is long enough a queue.
	sharedWindow = 2 << 20
)

// budgetStream is a stream whose writes keep to the budget of its link.
type budgetStream struct {
	net.Conn
	arrivals *arrivals

	writing sync.Mutex   // the pieces of one Write stay together
	free    atomic.Int64 // sent outside the budget since a piece arrived

	mu       sync.Mutex
	deadline time.Time // of writes, as the caller set it
	trying   bool      // see try
}

func (s *budgetStream) Write(p []byte) (n int, err error) {
	s.writing.Lock()
	defer s.writing.Unlock()
	if s.free.Load()+int64(len(p)) <= freeBytes {
		s.free.Add(int64(len(p)))
		return s.Conn.Write(p)
	}
	for n < len(p) {
		if s.expired() { // yamux looks only when the window is empty
			return n, yamux.ErrTimeout
		}
		m, err := s.writePiece(p[n:min(n+pieceSize, len(p))])
		n += m
		if errors.Is(err, yamux.ErrTimeout) && !s.expired() {
			// The reader is slow. Wait for it with a single byte: holding
			// budget meanwhile would stop the other streams.
			m, err = s.Conn.Write(p[n : n+1])
			n += m
		}
		if err != nil {
			return n, err
		}
	}
	return n, nil
}

// writePiece sends as much of p as the reader has room for.
func (s *budgetStream) writePiece(p []byte) (int, error) {
	budget := s.arrivals.budget
	if !budget.take(len(p) + overhead) {
		return s.Conn.Write(p)
	}
	sent := time.Now()
	n, err := s.try(p)
	if n == 0 {
		budget.drop(len(p) + overhead)
		return n, err
	}
	budget.drop(len(p) - n)
	s.arrivals.ask(n+overhead, sent, func() { s.free.Store(0) })
	return n, err
}

// try writes without waiting for the reader: with a deadline in the past,
// yamux writes what fits into the window and then fails with ErrTimeout.
func (s *budgetStream) try(p []byte) (int, error) {
	s.setTrying(true)
	defer s.setTrying(false)
	return s.Conn.Write(p)
}

func (s *budgetStream) setTrying(on bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.trying = on
	t := s.deadline
	if on {
		t = time.Unix(1, 0)
	}
	_ = s.Conn.SetWriteDeadline(t)
}

func (s *budgetStream) expired() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return !s.deadline.IsZero() && !time.Now().Before(s.deadline)
}

func (s *budgetStream) SetWriteDeadline(t time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.deadline = t
	if s.trying {
		return nil // set after it
	}
	return s.Conn.SetWriteDeadline(t)
}

func (s *budgetStream) SetDeadline(t time.Time) error {
	if err := s.SetReadDeadline(t); err != nil {
		return err
	}
	return s.SetWriteDeadline(t)
}
