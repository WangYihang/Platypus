// Package drain is the graceful shutdown. On SIGTERM /readyz answers 503, new
// agent links are refused and the others handed over, requests and streams get
// a grace period, and what is left is closed with a reason that the web UI
// shows. See docs/upgrading.md.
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

// What a stopping server cuts closes with this WebSocket status (1012,
// "service restart") and reason. A transfer is recorded with MovedMessage.
const (
	CloseCode    = 1012
	CloseReason  = "connection_moved"
	MovedMessage = "the server stopped before the transfer was complete"
)

// State is one server's drain state. The zero value is not usable; a
// nil *State never drains.
type State struct {
	begun      context.Context // ends when the drain begins
	begin      context.CancelFunc
	expired    chan struct{}
	expireOnce sync.Once
	long       atomic.Int64
	links      atomic.Int64
}

// New returns a server that is not draining.
func New() *State {
	s := &State{expired: make(chan struct{})}
	s.begun, s.begin = context.WithCancel(context.Background())
	return s
}

// Begin starts draining: Draining reports true from now on.
func (s *State) Begin() {
	if s != nil {
		s.begin()
	}
}

// UntilBegin returns a copy of ctx that ends when the drain begins, for work
// that a stopping server need not do. Call end when the work is over.
func (s *State) UntilBegin(ctx context.Context) (until context.Context, end func()) {
	until, cancel := context.WithCancel(ctx)
	if s == nil {
		return until, cancel
	}
	stop := context.AfterFunc(s.begun, cancel)
	return until, func() { stop(); cancel() }
}

// Begun is closed when the drain begins. What never ends by itself ends then,
// such as a terminal: the grace is for what does.
func (s *State) Begun() <-chan struct{} {
	if s == nil {
		return never
	}
	return s.begun.Done()
}

// Draining reports whether the server is draining.
func (s *State) Draining() bool { return s != nil && s.begun.Err() != nil }

// Expire ends the grace period: what is still open closes with CloseReason.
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

// Track counts a long-lived stream (a terminal, a tunnel) or a bulk task for
// as long as it runs; call the returned func when it ends. The drain
// ends the grace period early once none is left.
func (s *State) Track() (done func()) {
	if s == nil {
		return func() {}
	}
	return count(&s.long)
}

// TrackLink counts work that ends with an agent's link. The drain waits a
// little for it once the links are handed over: it uses the database.
func (s *State) TrackLink() (done func()) {
	if s == nil {
		return func() {}
	}
	return count(&s.links)
}

func count(n *atomic.Int64) (done func()) {
	n.Add(1)
	return sync.OnceFunc(func() { n.Add(-1) })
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
	// Ended runs after the links and their work, for what they leave to be
	// written at once for all.
	Ended  func(ctx context.Context)
	Logger *slog.Logger
}

// expireWait is how long, after the grace, the cut streams get to
// close themselves before the connections are closed under them.
const expireWait = 2 * time.Second

// linkWait is how long the work of the links may take to end after them.
const linkWait = 2 * time.Second

// endWait is the time of ctx that Shutdown keeps for Ended: links
// that do not end must not cost the rows of all others.
const endWait = 3 * time.Second

// beginWait is how long Begin may hold up the drain, closeWait how long the
// connections may take to close.
const (
	beginWait = 2 * time.Second
	closeWait = time.Second
)

// Shutdown drains the server: not ready at once, in-flight requests
// and long-lived streams finish within the grace (agent links are
// handed over meanwhile), then the rest is closed with CloseReason. It
// returns once the HTTP server and the hand-over are done, or ctx
// ends, also if a step of p hangs.
func (s *State) Shutdown(ctx context.Context, p Plan) {
	log := p.Logger
	if log == nil {
		log = slog.Default()
	}
	start := time.Now()
	deadline := start.Add(p.Grace)
	s.Begin()
	if p.Begin != nil {
		beginCtx, cancelBegin := context.WithTimeout(ctx, beginWait)
		Within(beginCtx, p.Begin)
		cancelBegin()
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
		// Regular requests; hijacked streams are tracked below.
		Within(graceCtx, func(ctx context.Context) { _ = p.HTTP.Shutdown(ctx) })
	}
	waitNone(graceCtx, &s.long)
	left := s.long.Load()
	s.Expire()
	if left > 0 {
		expCtx, cancelExp := context.WithTimeout(ctx, expireWait)
		waitNone(expCtx, &s.long)
		cancelExp()
	}
	if p.HTTP != nil {
		// Whatever outlived the grace. One after the other, and each may wait.
		closeCtx, cancelClose := context.WithTimeout(ctx, closeWait)
		Within(closeCtx, func(context.Context) { _ = p.HTTP.Close() })
		cancelClose()
	}
	linksCtx, cancelLinks := ctx, context.CancelFunc(func() {})
	if end, ok := ctx.Deadline(); ok {
		linksCtx, cancelLinks = context.WithDeadline(ctx, end.Add(-endWait))
	}
	defer cancelLinks()
	select {
	case <-handed:
	case <-linksCtx.Done():
	}
	linkCtx, cancelWork := context.WithTimeout(linksCtx, linkWait)
	defer cancelWork()
	waitNone(linkCtx, &s.links)
	if n := s.links.Load(); n > 0 {
		log.Warn("drain_link_work_left", "count", n)
	}
	if p.Ended != nil {
		Within(ctx, p.Ended)
	}
	log.Info("drain_done", "elapsed", time.Since(start).Round(time.Millisecond).String(),
		"streams_cut", left, "grace", p.Grace.String())
}

// Within runs do, and returns when it is done or ctx ends, even if do goes on.
func Within(ctx context.Context, do func(context.Context)) {
	done := make(chan struct{})
	go func() {
		defer close(done)
		do(ctx)
	}()
	select {
	case <-done:
	case <-ctx.Done():
	}
}

// waitNone waits until n, a count of tracked work, is 0 or ctx ends.
func waitNone(ctx context.Context, n *atomic.Int64) {
	t := time.NewTicker(25 * time.Millisecond)
	defer t.Stop()
	for n.Load() > 0 {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}
