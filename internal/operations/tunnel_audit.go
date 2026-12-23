package operations

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"sync/atomic"
	"time"

	"github.com/WangYihang/Platypus/internal/activity"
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
	id          int64
	at          time.Time
	metadata    bool
	using       map[*tunnelConn]struct{}
	connections int64

	sent, received atomic.Int64
}

func (r *loggedTarget) meta() map[string]any {
	m := map[string]any{"connections": r.connections, "bytes_sent": r.sent.Load(), "bytes_received": r.received.Load()}
	if r.metadata {
		m["metadata"] = true
	}
	return m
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

func (l *tunnelLog) complete(ctx context.Context, id int64, at time.Time, meta map[string]any) error {
	ctx, cancel := context.WithTimeout(ctx, tunnelLogTimeout)
	defer cancel()
	raw, err := json.Marshal(meta)
	if err != nil {
		return err
	}
	return l.db.Activities().Complete(ctx, id, string(raw), time.Since(at))
}

func (l *tunnelLog) newTarget(ctx context.Context, name string, metadata bool) (*loggedTarget, error) {
	r := &loggedTarget{at: time.Now(), metadata: metadata, using: map[*tunnelConn]struct{}{}}
	var err error
	r.id, err = l.write(ctx, name, "", r.meta())
	return r, err
}

// use counts one more connection of c's target, whose row is stored when it
// returns.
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
		if r, err = l.newTarget(ctx, name, c.metadata); err != nil {
			return err
		}
		l.targets[name] = r
	}
	r.connections++
	r.using[c] = struct{}{}
	c.row.Store(r)
	return nil
}

// unuse takes back use for a connection that ended or never was.
func (l *tunnelLog) unuse(c *tunnelConn, connected bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	r := c.row.Load()
	if r == nil {
		return
	}
	delete(r.using, c)
	if !connected {
		r.connections--
	}
}

// markMetadata notes that c's target led to a cloud metadata service.
func (l *tunnelLog) markMetadata(ctx context.Context, c *tunnelConn) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	c.metadata = true
	r := c.row.Load()
	if r.metadata {
		return nil
	}
	m := r.meta()
	m["metadata"] = true
	if err := l.complete(ctx, r.id, r.at, m); err != nil {
		return err
	}
	r.metadata = true
	return nil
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
	return l.complete(ctx, l.others.id, l.others.at, map[string]any{"refused": l.others.connections})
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
		r.using, r.connections = old.using, int64(len(old.using))
		for c := range r.using {
			c.row.Store(r)
		}
		l.targets[name] = r
	}
	if err := l.complete(ctx, old.id, old.at, old.meta()); err != nil {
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
		err = errors.Join(err, l.complete(ctx, r.id, r.at, r.meta()))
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
