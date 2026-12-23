package alerts

import (
	"context"
	"time"

	"github.com/WangYihang/Platypus/internal/sentence"
	"github.com/WangYihang/Platypus/internal/storage"
)

const (
	// indirectAfter: a host that was only away from its own way for a moment
	// is not worth an alert.
	indirectAfter = 10 * time.Minute
	// lostWithin is how close to each other a host and those behind it were
	// seen last, if they were lost together.
	lostWithin = time.Minute
)

// lost is which hosts went offline together with the one they were behind.
type lost struct {
	with  map[string]string // host id -> that of the first one that is gone
	count map[string]int    // hosts behind each such one
}

// lostBehind returns the hosts whose alert is that of another: one for the
// host that broke, and none for each behind it. That one is in r's scope.
func lostBehind(ctx context.Context, db *storage.DB, r rule, now time.Time) (lost, error) {
	out := lost{map[string]string{}, map[string]int{}}
	ways, err := db.Relay().Ways(ctx, r.ProjectID)
	if err != nil || len(ways) == 0 {
		return out, err
	}
	covered, err := db.Alerts().ScopeIDs(ctx, r.ProjectID, r.Scope)
	if err != nil {
		return out, err
	}
	gone := map[string]storage.RelayWay{} // by agent id
	for _, w := range ways {
		if w.LastSeenAt.Before(now.Add(-onlineWindow)) {
			gone[w.AgentID] = w
		}
	}
	for _, w := range gone {
		first := lostWith(gone, w)
		if first.HostID != w.HostID && covered[first.HostID] && !behindItself(gone, first) {
			out.with[w.HostID] = first.HostID
			out.count[first.HostID]++
		}
	}
	return out, nil
}

// lostWith follows the way of w to the first host that was lost with it.
func lostWith(gone map[string]storage.RelayWay, w storage.RelayWay) storage.RelayWay {
	first := w
	for range gone { // ends also where hosts name each other
		next, ok := gone[first.Next]
		if !ok || w.LastSeenAt.Sub(next.LastSeenAt).Abs() > lostWithin {
			break
		}
		first = next
	}
	return first
}

// behindItself: none of a circle of hosts is the first one.
func behindItself(gone map[string]storage.RelayWay, w storage.RelayWay) bool {
	at := w
	for range gone {
		next, ok := gone[at.Next]
		if !ok {
			return false
		}
		if at = next; at.AgentID == w.AgentID {
			return true
		}
	}
	return true
}

// indirect opens an alert for each host that has reached the server only
// through another one for a while, and ends those of hosts that do so directly.
func (e *Engine) indirect(ctx context.Context, r rule) error {
	now := e.now()
	found, err := indirectHosts(ctx, e.db, r, now)
	if err != nil {
		return err
	}
	direct, err := e.db.Alerts().DirectHosts(ctx, r.ID)
	if err != nil {
		return err
	}
	changes := storage.AlertChanges{Raise: found}
	for _, id := range direct {
		changes.Resolve = append(changes.Resolve, r.over(subject(id, ""), sentence.Of("direct_again", "The host reaches the server directly again.")))
	}
	if len(changes.Raise)+len(changes.Resolve) == 0 {
		return nil
	}
	return e.noteChange(r.ProjectID, changes, e.db.Alerts().Apply(ctx, changes, now))
}

func indirectHosts(ctx context.Context, db *storage.DB, r rule, now time.Time) ([]storage.AlertRaise, error) {
	ways, err := db.Relay().Ways(ctx, r.ProjectID)
	if err != nil || len(ways) == 0 {
		return nil, err
	}
	covered, err := db.Alerts().ScopeIDs(ctx, r.ProjectID, r.Scope)
	if err != nil {
		return nil, err
	}
	names := map[string]string{}
	for _, w := range ways {
		names[w.AgentID] = w.Hostname
	}
	var out []storage.AlertRaise
	for _, w := range ways {
		if w.Next == "" || !covered[w.HostID] || w.Since.After(now.Add(-indirectAfter)) || w.LastSeenAt.Before(now.Add(-onlineWindow)) {
			continue
		}
		through := names[w.Next]
		if through == "" {
			through = w.Next
		}
		a := r.raise(w.HostID, w.Hostname, "", r.Severity, sentence.Of("indirect", "Host does not reach the server directly"),
			sentence.Of("indirect_through", "It is connected through %s. Without a host that connects it, it goes offline.", "host", through))
		a.Once = true
		out = append(out, a)
	}
	return out, nil
}

func previewIndirect(ctx context.Context, db *storage.DB, r rule, now time.Time, out *Preview) error {
	found, err := indirectHosts(ctx, db, r, now)
	for _, a := range found {
		out.add(a)
	}
	return err
}
