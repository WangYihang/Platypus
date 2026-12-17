// Package drain is the server's graceful shutdown (#438). On SIGTERM
// the server stops being ready (/readyz answers 503, so load balancers
// stop sending it new requests), refuses new agent links, hands its
// agent links over, lets in-flight requests and streams finish within
// a grace period, closes what is left with a "connection moved" reason
// the Web UI shows, and exits. See docs/upgrading.md.
package drain

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/WangYihang/Platypus/internal/ops"
)

// Long-lived streams cut at the end of the grace period close with
// this WebSocket status (1012, "service restart") and reason. The Web
// UI shows MovedMessage for it.
const (
	CloseCode    = 1012
	CloseReason  = "connection_moved"
	MovedMessage = "connection moved: the server is restarting for an upgrade; reopen to continue"
)

// State is one server's drain state. The zero value is not usable; a
// nil *State never drains.
type State struct {
	draining   atomic.Bool
	expired    chan struct{}
	expireOnce sync.Once
	long       atomic.Int64
}

// New returns a server that is not draining.
func New() *State { return &State{expired: make(chan struct{})} }

// Begin starts draining: Draining reports true from now on.
func (s *State) Begin() {
	if s != nil {
		s.draining.Store(true)
	}
}

// Draining reports whether the server is draining.
func (s *State) Draining() bool { return s != nil && s.draining.Load() }

// Expire ends the grace period: long-lived streams still open close
// with CloseReason.
func (s *State) Expire() {
	if s != nil {
		s.expireOnce.Do(func() { close(s.expired) })
	}
}

var never = make(chan struct{})

// Expired is closed when the grace period ended.
func (s *State) Expired() <-chan struct{} {
	if s == nil {
		return never
	}
	return s.expired
}

// IsExpired reports whether the grace period ended.
func (s *State) IsExpired() bool {
	select {
	case <-s.Expired():
		return true
	default:
		return false
	}
}

// Track counts a long-lived stream (a terminal, a /notify socket) for
// as long as it runs; call the returned func when it ends. The drain
// ends the grace period early once none is left.
func (s *State) Track() (done func()) {
	if s == nil {
		return func() {}
	}
	s.long.Add(1)
	var once sync.Once
	return func() { once.Do(func() { s.long.Add(-1) }) }
}

// Check is the /readyz check: it fails while draining, so the server
// leaves the load balancer before it stops.
func (s *State) Check() ops.Check {
	return ops.Check{Name: "draining", Fn: func(context.Context) error {
		if s.Draining() {
			return errors.New("server is draining")
		}
		return nil
	}}
}

type ctxKey struct{}

// WithState returns ctx carrying s.
func WithState(ctx context.Context, s *State) context.Context {
	return context.WithValue(ctx, ctxKey{}, s)
}

// FromContext returns the State in ctx, or nil (never drains).
func FromContext(ctx context.Context) *State {
	s, _ := ctx.Value(ctxKey{}).(*State)
	return s
}

// Handler puts s in every request's context.
func (s *State) Handler(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r.WithContext(WithState(r.Context(), s)))
	})
}

// Plan is what Shutdown drains.
type Plan struct {
	// Grace bounds the wait for in-flight requests and streams.
	Grace time.Duration
	// HTTP is the public server: it stops accepting connections at
	// once and its in-flight requests get until the grace ends.
	HTTP *http.Server
	// Begin runs first (a replica publishes that it drains and gives
	// up its leases).
	Begin func(ctx context.Context)
	// Handover moves the agent links away; links with open streams
	// are waited for until idleBy. Runs alongside the HTTP drain.
	Handover func(ctx context.Context, idleBy time.Time)
	Logger   *slog.Logger
}

// expireWait is how long, after the grace, the cut streams get to
// close themselves before the connections are closed under them.
const expireWait = 2 * time.Second

// Shutdown drains the server: not ready at once, in-flight requests
// and long-lived streams finish within the grace (agent links are
// handed over meanwhile), then the rest is closed with CloseReason. It
// returns once the HTTP server and the hand-over are done, or ctx
// ends.
func (s *State) Shutdown(ctx context.Context, p Plan) {
	log := p.Logger
	if log == nil {
		log = slog.Default()
	}
	start := time.Now()
	deadline := start.Add(p.Grace)
	s.Begin()
	if p.Begin != nil {
		p.Begin(ctx)
	}
	handed := make(chan struct{})
	go func() {
		defer close(handed)
		if p.Handover != nil {
			p.Handover(ctx, deadline)
		}
	}()

	graceCtx, cancel := context.WithDeadline(ctx, deadline)
	defer cancel()
	if p.HTTP != nil {
		_ = p.HTTP.Shutdown(graceCtx) // regular requests; hijacked streams are tracked below
	}
	waitLong(graceCtx, s)
	left := s.long.Load()
	s.Expire()
	if left > 0 {
		expCtx, cancelExp := context.WithTimeout(ctx, expireWait)
		waitLong(expCtx, s)
		cancelExp()
	}
	if p.HTTP != nil {
		_ = p.HTTP.Close() // whatever outlived the grace
	}
	select {
	case <-handed:
	case <-ctx.Done():
	}
	log.Info("drain_done", "elapsed", time.Since(start).Round(time.Millisecond).String(),
		"streams_cut", left, "grace", p.Grace.String())
}

// waitLong waits for the tracked long-lived streams to end, or ctx.
func waitLong(ctx context.Context, s *State) {
	t := time.NewTicker(25 * time.Millisecond)
	defer t.Stop()
	for s.long.Load() > 0 {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}
