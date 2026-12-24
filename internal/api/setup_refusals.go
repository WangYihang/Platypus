package api

import (
	"sync"
	"time"
)

const (
	setupRefusalWindow = 10 * time.Minute
	// setupMaxRefusals is far above what a person mistypes.
	setupMaxRefusals = 60
)

// setupRefusals implements operations.SetupRefusals in memory, for at most
// maxKeys addresses.
type setupRefusals struct {
	mu      sync.Mutex
	now     func() time.Time
	maxKeys int
	addrs   map[string]*refusalWindow
}

type refusalWindow struct {
	since  time.Time
	count  int
	logged bool
}

func newSetupRefusals() *setupRefusals {
	return &setupRefusals{now: time.Now, maxKeys: 4096, addrs: map[string]*refusalWindow{}}
}

// Refused implements operations.SetupRefusals.
func (r *setupRefusals) Refused(ip string, audited bool) (first bool, wait time.Duration) {
	r.mu.Lock()
	defer r.mu.Unlock()
	addr, now := addressBlock(ip), r.now()
	w := r.addrs[addr]
	if w != nil && now.Sub(w.since) >= setupRefusalWindow {
		delete(r.addrs, addr)
		w = nil
	}
	if w == nil {
		makeRoom(r.addrs, r.maxKeys, func(w *refusalWindow) time.Time { return w.since })
		w = &refusalWindow{since: now}
		r.addrs[addr] = w
	}
	w.count++
	if audited {
		first, w.logged = !w.logged, true
	}
	if w.count > setupMaxRefusals {
		wait = w.since.Add(setupRefusalWindow).Sub(now)
	}
	return first, wait
}
