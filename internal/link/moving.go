package link

import (
	"context"
	"errors"
	"io"
	"net"
	"sync"
	"time"
)

// ErrLinkMoving is returned when opening a stream on a link the server
// is handing over (draining): the agent is about to reconnect, to
// another replica in a cluster.
var ErrLinkMoving = errors.New("link: agent link is moving to another server")

// moveSignal ends when BeginMove is called. The zero value is ready.
type moveSignal struct {
	make, end sync.Once
	ch        chan struct{}
}

func (m *moveSignal) begun() chan struct{} {
	m.make.Do(func() { m.ch = make(chan struct{}) })
	return m.ch
}

// BeginMove refuses new streams on this session (ErrLinkMoving), except those
// of ContinuingStream; the open ones carry on. See WaitIdle.
func (s *Session) BeginMove() { s.moving.end.Do(func() { close(s.moving.begun()) }) }

// MoveBegun is closed when BeginMove is called.
func (s *Session) MoveBegun() <-chan struct{} { return s.moving.begun() }

// Moving reports whether BeginMove was called.
func (s *Session) Moving() bool {
	select {
	case <-s.moving.begun():
		return true
	default:
		return false
	}
}

// WaitIdle returns once every stream this side opened is closed, or ctx
// ends (it then returns ctx's error). Call after BeginMove, so the
// count can only go down.
func (s *Session) WaitIdle(ctx context.Context) error {
	t := time.NewTicker(20 * time.Millisecond)
	defer t.Stop()
	for s.active.Load() > 0 {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-t.C:
		}
	}
	return nil
}

// openTracked opens a yamux stream counted in active, unless the
// session is moving. The count goes up before the moving check, so a
// WaitIdle that started after BeginMove never misses it.
func (s *Session) openTracked(ctx context.Context) (net.Conn, error) {
	s.active.Add(1)
	if s.Moving() && !IsContinuing(ctx) {
		s.active.Add(-1)
		return nil, ErrLinkMoving
	}
	st, err := s.sess.OpenStream()
	if err != nil {
		s.active.Add(-1)
		return nil, err
	}
	return s.budgeted(&trackedStream{Conn: st, s: s}), nil
}

// OpenRaw opens a yamux stream on a local session without writing a
// StreamHeader: the replica forwarding the stream writes it, so the
// agent sees exactly what a local caller would have sent.
func (s *Session) OpenRaw(ctx context.Context) (io.ReadWriteCloser, error) {
	if s.opener != nil {
		return nil, errors.New("link: OpenRaw on a remote session")
	}
	stream, err := s.openTracked(ctx)
	if err != nil {
		return nil, err
	}
	return stream, nil
}

type (
	endlessKey    struct{}
	continuingKey struct{}
)

// EndlessStream marks what is opened with ctx as something that nobody can wait
// for, such as a terminal: a server that stops ends it at once.
func EndlessStream(ctx context.Context) context.Context {
	return context.WithValue(ctx, endlessKey{}, true)
}

// IsEndless reports whether ctx is one of EndlessStream.
func IsEndless(ctx context.Context) bool { return ctx.Value(endlessKey{}) != nil }

// ContinuingStream marks what is opened with ctx as the next part of work whose
// last stream is still open. A link that is moving waits for that work.
func ContinuingStream(ctx context.Context) context.Context {
	return context.WithValue(ctx, continuingKey{}, true)
}

// IsContinuing reports whether ctx is one of ContinuingStream.
func IsContinuing(ctx context.Context) bool { return ctx.Value(continuingKey{}) != nil }
