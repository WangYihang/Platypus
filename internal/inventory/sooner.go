package inventory

import (
	"context"
	"slices"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
)

// After a login that follows many failed ones, what an intruder leaves
// behind is collected at once and then every hour, in place of once a day
// (#469). This is a rule of the schedule: it reads what the schedule reads,
// and what turns that off turns this off. An attacker can cause such an
// alert, so it must never start anything else.
const (
	soonerInterval = time.Hour
	// soonerFor is how long after the last such login.
	soonerFor = 24 * time.Hour
	// soonerPause is between two collections, however many logins there are.
	soonerPause = 5 * time.Minute
	// SoonerHosts at most are collected sooner at a time, those with the
	// newest logins. The others keep their turn.
	SoonerHosts = 100
)

// SoonerKinds are collected sooner. The other kinds that a login can
// change are collected every hour anyway.
var SoonerKinds = []string{storage.InventoryKindHistory, storage.InventoryKindAutostart, storage.InventoryKindContainers}

// Sooner has the hosts that are collected sooner, with the time in Unix
// seconds of the alert that is the reason.
type Sooner map[string]int64

// LoadSooner reads which hosts are collected sooner at now.
func LoadSooner(ctx context.Context, db *storage.DB, now time.Time) (Sooner, error) {
	hosts, err := db.Alerts().LatestOpen(ctx, storage.AlertLoginAfterFailures, now.Add(-soonerFor), SoonerHosts)
	if err != nil {
		return nil, err
	}
	out := make(Sooner, len(hosts))
	for id, ms := range hosts {
		out[id] = ms / 1000
	}
	return out, nil
}

// Until is when hostID is back at its normal turn, the zero time when it
// is not collected sooner.
func (s Sooner) Until(hostID string) time.Time {
	since, ok := s[hostID]
	if !ok {
		return time.Time{}
	}
	return time.Unix(since, 0).Add(soonerFor)
}

// Collects reports whether kind is collected sooner on hostID.
func (s Sooner) Collects(hostID, kind string) bool {
	_, ok := s[hostID]
	return ok && slices.Contains(SoonerKinds, kind)
}

// Next is when the scheduler next collects kind on hostID, and how often
// it does, given the interval of the kind, which is not 0.
func (s Sooner) Next(st *storage.InventoryStatus, hostID, kind string, interval time.Duration) (int64, time.Duration) {
	if !s.Collects(hostID, kind) {
		return NextRun(st, hostID, kind, interval), interval
	}
	interval = min(interval, soonerInterval)
	next := NextRun(st, hostID, kind, interval)
	if since := s[hostID]; st != nil && st.ConsecutiveFailures == 0 && st.LastAttemptUnix <= since {
		next = min(next, max(since, st.LastAttemptUnix+int64(soonerPause.Seconds())))
	}
	return next, interval
}
