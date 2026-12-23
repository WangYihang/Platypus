package operations

import (
	"context"
	"encoding/json"
	"errors"
	"net/netip"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/WangYihang/Platypus/internal/activity"
	"github.com/WangYihang/Platypus/internal/forward"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/storage"
)

const (
	// tunnelLogPeriod is after how long a tunnel's rows and counts start
	// afresh, so that a day's log shows what was used on that day.
	tunnelLogPeriod  = 24 * time.Hour
	maxTunnelTargets = 1000 // rows in one period
	// maxTunnelDenied is how many refused targets get a row of their own
	// in one period. The others share one.
	maxTunnelDenied  = 20
	maxTunnelAddrs   = 5 // that a row names for the name it is about
	tunnelLogTimeout = 5 * time.Second
)

var errTunnelTargets = errors.New("this tunnel has reached the limit of 1000 different targets a day")

// tunnelLog writes the activity rows of one tunnel.
type tunnelLog struct {
	db *storage.DB
	// row is what every row of the tunnel has in common.
	row func() activity.Input

	mu      sync.Mutex
	since   time.Time
	targets map[string]*loggedTarget
	denied  map[string]bool
	others  *loggedTarget // refused, after maxTunnelDenied

	sent, received atomic.Int64 // of the whole tunnel
}

// loggedTarget is one tunnel.target row, written before the first
// connection and completed with what it counts.
type loggedTarget struct {
	id       int64
	at       time.Time
	metadata bool
	// using are its connections now, with the address that was dialed; not
	// valid until there is one.
	using       map[*tunnelConn]netip.Addr
	connections int64
	addresses   []netip.Addr // of a name, the first few
	failures    int64
	lastFailure string // a code of package forward

	stored string // the outcome that its row has

	sent, received atomic.Int64
}

func (r *loggedTarget) meta() map[string]any {
	m := map[string]any{"connections": r.connections, "bytes_sent": r.sent.Load(), "bytes_received": r.received.Load()}
	if r.metadata {
		m["metadata"] = true
	}
	if len(r.addresses) > 0 {
		m["addresses"] = r.addresses
	}
	if r.failures > 0 {
		m["failures"], m["last_failure"] = r.failures, r.lastFailure
	}
	return m
}

// outcome is an error if nothing but failures came of it.
func (r *loggedTarget) outcome() string {
	if r.connections == 0 && r.failures > 0 {
		return storage.OutcomeError
	}
	return storage.OutcomeSuccess
}

// arrived counts a connection of c that leads to ip.
func (r *loggedTarget) arrived(c *tunnelConn, ip netip.Addr) {
	r.connections++
	r.using[c] = ip
	if !c.literal.IsValid() && len(r.addresses) < maxTunnelAddrs && !slices.Contains(r.addresses, ip) {
		r.addresses = append(r.addresses, ip)
	}
}

func newTunnelLog(db *storage.DB, row func() activity.Input) *tunnelLog {
	l := &tunnelLog{db: db, row: row}
	l.reset(time.Now())
	return l
}

func (l *tunnelLog) reset(now time.Time) {
	l.since, l.others = now, nil
	l.targets, l.denied = map[string]*loggedTarget{}, map[string]bool{}
}

// write stores a tunnel.target row.
func (l *tunnelLog) write(ctx context.Context, label, refused string, meta map[string]any) (int64, error) {
	ctx, cancel := context.WithTimeout(ctx, tunnelLogTimeout)
	defer cancel()
	in := l.row()
	in.Action, in.TargetLabel, in.Meta = "tunnel.target", label, meta
	if refused != "" {
		in.Outcome, in.Error = storage.OutcomeDenied, refused
	}
	return activity.Write(ctx, l.db, in)
}

func (l *tunnelLog) complete(ctx context.Context, id int64, at time.Time, outcome string, meta map[string]any) error {
	ctx, cancel := context.WithTimeout(ctx, tunnelLogTimeout)
	defer cancel()
	raw, err := json.Marshal(meta)
	if err != nil {
		return err
	}
	return l.db.Activities().Complete(ctx, id, outcome, string(raw), time.Since(at))
}

// completeTarget stores r as it is now.
func (l *tunnelLog) completeTarget(ctx context.Context, r *loggedTarget) error {
	err := l.complete(ctx, r.id, r.at, r.outcome(), r.meta())
	if err == nil {
		r.stored = r.outcome()
	}
	return err
}

func (l *tunnelLog) newTarget(ctx context.Context, name string, metadata bool) (*loggedTarget, error) {
	r := &loggedTarget{at: time.Now(), metadata: metadata, using: map[*tunnelConn]netip.Addr{}, stored: storage.OutcomeSuccess}
	var err error
	r.id, err = l.write(ctx, name, "", r.meta())
	return r, err
}

// use says that c is about to connect. The row of its target is stored when
// it returns.
func (l *tunnelLog) use(ctx context.Context, c *tunnelConn) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	name := c.target()
	r := l.targets[name]
	if r == nil {
		if len(l.targets) >= maxTunnelTargets {
			return errTunnelTargets
		}
		var err error
		if r, err = l.newTarget(ctx, name, forward.IsMetadata(c.literal)); err != nil {
			return err
		}
		l.targets[name] = r
	}
	r.using[c] = netip.Addr{}
	c.row.Store(r)
	return nil
}

// unuse says that c ended.
func (l *tunnelLog) unuse(c *tunnelConn) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if r := c.row.Load(); r != nil {
		delete(r.using, c)
	}
}

// connected notes that c leads to ip. The row says so before a byte is
// passed on if it leads to a cloud metadata service, or only told of failures.
func (l *tunnelLog) connected(ctx context.Context, c *tunnelConn, ip netip.Addr) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	r := c.row.Load()
	connections, metadata, addresses := r.connections, r.metadata, r.addresses
	r.arrived(c, ip)
	r.metadata = r.metadata || forward.IsMetadata(ip)
	if r.metadata == metadata && r.outcome() == r.stored {
		return nil
	}
	err := l.completeTarget(ctx, r)
	if err != nil {
		r.connections, r.metadata, r.addresses = connections, metadata, addresses
	}
	return err
}

// failed notes that c got no connection. The first failure of a target that
// never answered is stored at once: until then its row looks like success.
func (l *tunnelLog) failed(ctx context.Context, c *tunnelConn, why error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	r := c.row.Load()
	if r == nil {
		return // refused before
	}
	refusal := &forward.Refusal{Code: forward.CodeUnreachable}
	errors.As(why, &refusal)
	r.failures++
	r.lastFailure = refusal.Code
	if r.outcome() == r.stored {
		return
	}
	if err := l.completeTarget(context.WithoutCancel(ctx), r); err != nil {
		log.L.WarnContext(ctx, "tunnel.target_not_completed", "error", err.Error())
	}
}

// refused records a refused target, once in a period.
func (l *tunnelLog) refused(ctx context.Context, name, why string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	var err error
	switch {
	case l.denied[name]:
	case len(l.denied) < maxTunnelDenied:
		if _, err = l.write(ctx, name, why, nil); err == nil {
			l.denied[name] = true
		}
	case l.others == nil:
		r := &loggedTarget{at: time.Now(), connections: 1}
		if r.id, err = l.write(ctx, "more refused targets", why, map[string]any{"refused": 1}); err == nil {
			l.others = r
		}
	default:
		l.others.connections++
	}
	if err != nil {
		log.L.WarnContext(ctx, "tunnel.refusal_not_recorded", "error", err.Error())
	}
}

func (l *tunnelLog) completeOthers(ctx context.Context) error {
	if l.others == nil {
		return nil
	}
	return l.complete(ctx, l.others.id, l.others.at, storage.OutcomeDenied, map[string]any{"refused": l.others.connections})
}

// renew starts afresh once the period is over: a target in use gets a new
// row. After an error the next call goes on where this one stopped.
func (l *tunnelLog) renew(ctx context.Context) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	due := l.since.Add(tunnelLogPeriod)
	if time.Now().Before(due) {
		return nil
	}
	for name, old := range l.targets {
		if !old.at.Before(due) {
			continue // done by an earlier call
		}
		if err := l.renewTarget(ctx, name, old); err != nil {
			return err
		}
	}
	if err := l.completeOthers(ctx); err != nil {
		return err
	}
	kept := l.targets
	l.reset(time.Now())
	l.targets = kept
	return nil
}

func (l *tunnelLog) renewTarget(ctx context.Context, name string, old *loggedTarget) error {
	if len(old.using) == 0 {
		delete(l.targets, name)
	} else {
		r, err := l.newTarget(ctx, name, old.metadata)
		if err != nil {
			return err
		}
		for c, ip := range old.using {
			if r.using[c] = ip; ip.IsValid() {
				r.arrived(c, ip)
			}
			c.row.Store(r)
		}
		l.targets[name] = r
	}
	if err := l.completeTarget(ctx, old); err != nil {
		log.L.WarnContext(ctx, "tunnel.target_not_completed", "error", err.Error())
	}
	return nil
}

// close completes the rows and writes tunnel.close.
func (l *tunnelLog) close(ctx context.Context, connected time.Time, reason string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	err := l.completeOthers(ctx)
	for _, r := range l.targets {
		err = errors.Join(err, l.completeTarget(ctx, r))
	}
	in := l.row()
	ms := time.Since(connected).Milliseconds()
	in.Action, in.DurationMs = "tunnel.close", &ms
	in.Meta = map[string]any{"reason": reason, "bytes_sent": l.sent.Load(), "bytes_received": l.received.Load()}
	ctx, cancel := context.WithTimeout(ctx, tunnelLogTimeout)
	defer cancel()
	if _, werr := activity.Write(ctx, l.db, in); err != nil || werr != nil {
		log.L.WarnContext(ctx, "tunnel.close_not_recorded", "error", errors.Join(err, werr).Error())
	}
}
