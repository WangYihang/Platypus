package api

import (
	"context"
	"net/netip"
	"runtime"
	"sync"
	"time"

	"github.com/WangYihang/Platypus/internal/authn"
	"github.com/WangYihang/Platypus/internal/operations"
)

// loginRateWindow is how far back the throttle counts failures. A
// rolling-window approach is simpler than a token bucket here: we
// already need the per-key failure log for audit, and "5 failures in
// the last minute" matches what we'd write in incident docs.
const (
	loginRateWindow      = 60 * time.Second
	loginRateMaxFailures = 5
	// addrMaxFailures limits one address over all usernames in the same
	// window. It is far above what the people behind one company address
	// mistype, and names that signed in from there before are exempt.
	addrMaxFailures = 60
	// knownUserFor is how long a sign-in earns that exemption.
	knownUserFor = 30 * 24 * time.Hour
)

// The per-username backoff ignores the client address, so spreading
// guesses over many addresses does not buy more of them. The first
// userFreeFailures consecutive failures cost nothing; each one after
// locks the username for userBaseLock, doubling up to userMaxLock.
// Attempts refused while locked do not count, so the lock never grows
// past userMaxLock and an attacker must keep guessing to keep a user
// out. A failure streak is forgotten userForgetAfter after its last
// failure, and at once on a successful sign-in.
const (
	userFreeFailures = 10
	userBaseLock     = 30 * time.Second
	userMaxLock      = 15 * time.Minute
	userForgetAfter  = 24 * time.Hour
	// userParallel is how many attempts for one username may be under
	// way at once when no free failures are left. More than one, so that
	// attempts do not shut each other out.
	userParallel = 3
)

// retrySoon is the Retry-After of an attempt refused because of others
// still being checked, not because of failures.
const retrySoon = time.Second

// loginThrottle limits password attempts: per (address, username) and
// per address over a rolling window, and per username with an
// exponential backoff (userLock) that ignores the address. An attempt
// is reserved before the password is checked and counts against every
// limit until its outcome is known. A success gives the attempt back and clears the failures of its user.
//
// The state is in memory and a restart forgets it. The replicas of a
// cluster count failures together in shared, and go by their own count
// when the database does not answer (docs/design/multi-replica.md).
//
// Concurrent access is gated by a single mutex. The maps are capped at maxKeys and
// evict the oldest entry when one exceeds (best-effort, the cap is a
// memory bound, not a security guarantee). Attempts under way are
// counted apart from those maps, so an eviction does not lose them.
type loginThrottle struct {
	mu      sync.Mutex
	now     func() time.Time
	window  time.Duration
	max     int
	maxKeys int
	state   map[loginRateKey]*loginRateEntry
	addrs   map[string]*loginRateEntry
	users   map[string]*userLock
	known   map[loginRateKey]time.Time // last success

	pending      map[loginRateKey]int
	pendingAddrs map[string]int
	pendingUsers map[string]int

	gate *passwordGate

	shared  *authn.SharedLogins // nil on a single server
	settled uint64              // attempts ended so far
}

// userLock is one username's failure streak.
type userLock struct {
	failures    int
	lastFailure time.Time
	lockedUntil time.Time
}

type loginRateKey struct {
	ip       string
	username string
}

type loginRateEntry struct {
	failures []time.Time
	updated  time.Time
}

// newLoginThrottle wires defaults. now is overridable for tests so
// the window can be advanced without sleeping.
func newLoginThrottle() *loginThrottle {
	return newPasswordThrottle(newPasswordGate(passwordCheckSlots()))
}

func newPasswordThrottle(gate *passwordGate) *loginThrottle {
	return &loginThrottle{
		now:          time.Now,
		window:       loginRateWindow,
		max:          loginRateMaxFailures,
		maxKeys:      4096,
		state:        map[loginRateKey]*loginRateEntry{},
		addrs:        map[string]*loginRateEntry{},
		users:        map[string]*userLock{},
		known:        map[loginRateKey]time.Time{},
		pending:      map[loginRateKey]int{},
		pendingAddrs: map[string]int{},
		pendingUsers: map[string]int{},
		gate:         gate,
	}
}

// Begin implements operations.LoginThrottle.
func (lt *loginThrottle) Begin(ctx context.Context, ip, username string) (func(operations.LoginOutcome), time.Duration) {
	if wait, ok := lt.reserve(ip, username); !ok {
		return nil, wait
	}
	addr := addressBlock(ip)
	if !lt.gate.acquire(ctx, addr) {
		lt.settle(ip, username, operations.LoginUnchecked)
		return nil, retrySoon
	}
	var once sync.Once
	return func(outcome operations.LoginOutcome) {
		once.Do(func() {
			lt.gate.release(addr)
			lt.settle(ip, username, outcome)
		})
	}, 0
}

// reserve counts an attempt as under way, or says how long to wait
// when a limit is reached.
func (lt *loginThrottle) reserve(ip, username string) (time.Duration, bool) {
	key := authn.LoginKey{IP: ip, Block: addressBlock(ip), Username: username}
	if lt.shared != nil {
		return lt.reserveShared(key)
	}
	lt.mu.Lock()
	defer lt.mu.Unlock()
	now := lt.now()
	return lt.admit(key, now, lt.localCounts(key, now))
}

// localCounts are the failures counted here. Caller holds lt.mu.
func (lt *loginThrottle) localCounts(key authn.LoginKey, now time.Time) authn.LoginCounts {
	at, known := lt.known[loginRateKey{key.Block, key.Username}]
	c := authn.LoginCounts{
		Pair:  lt.liveFailures(lt.state[loginRateKey{key.IP, key.Username}], now),
		Block: lt.liveFailures(lt.addrs[key.Block], now),
		Known: known && now.Sub(at) <= knownUserFor,
	}
	if u := lt.liveUser(key.Username, now); u != nil {
		c.Failures, c.LockedUntil = u.failures, u.lockedUntil
	}
	return c
}

// admit counts an attempt as under way if it is within the limits by all
// counts, else says how long to wait. Caller holds lt.mu.
func (lt *loginThrottle) admit(key authn.LoginKey, now time.Time, counts ...authn.LoginCounts) (time.Duration, bool) {
	for _, c := range counts {
		if wait, ok := lt.within(key, now, c); !ok {
			return wait, false
		}
	}
	lt.pending[loginRateKey{key.IP, key.Username}]++
	lt.pendingAddrs[key.Block]++
	lt.pendingUsers[key.Username]++
	return 0, true
}

// within applies the limits to c and the attempts under way.
func (lt *loginThrottle) within(key authn.LoginKey, now time.Time, c authn.LoginCounts) (time.Duration, bool) {
	if now.Before(c.LockedUntil) {
		return c.LockedUntil.Sub(now), false
	}
	if lt.pendingUsers[key.Username] >= max(userFreeFailures+1-c.Failures, userParallel) {
		return retrySoon, false
	}
	if wait, ok := lt.underLimit(c.Pair, lt.pending[loginRateKey{key.IP, key.Username}], lt.max, now); !ok {
		return wait, false
	}
	if c.Known {
		return 0, true
	}
	return lt.underLimit(c.Block, lt.pendingAddrs[key.Block], addrMaxFailures, now)
}

// settle ends an attempt that reserve let through.
func (lt *loginThrottle) settle(ip, username string, outcome operations.LoginOutcome) {
	if lt.shared != nil {
		// Before the attempt stops being under way, so that it always
		// counts as one or the other.
		key := authn.LoginKey{IP: ip, Block: addressBlock(ip), Username: username}
		switch outcome {
		case operations.LoginSucceeded:
			lt.shared.Succeeded(key, lt.now())
		case operations.LoginFailed:
			lt.shared.Failed(key, lt.now())
		case operations.LoginUnchecked:
		}
	}
	lt.mu.Lock()
	defer lt.mu.Unlock()
	lt.settled++
	now := lt.now()
	key := loginRateKey{ip: ip, username: username}
	addr := addressBlock(ip)
	countDown(lt.pending, key)
	countDown(lt.pendingAddrs, addr)
	countDown(lt.pendingUsers, username)
	switch outcome {
	case operations.LoginSucceeded:
		delete(lt.state, key)
		delete(lt.users, username)
		known := loginRateKey{addr, username}
		if _, ok := lt.known[known]; !ok {
			makeRoom(lt.known, lt.maxKeys, func(at time.Time) time.Time { return at })
		}
		lt.known[known] = now
	case operations.LoginFailed:
		lt.recordUserFailure(username, now)
		recordFailure(lt, lt.state, key, now)
		recordFailure(lt, lt.addrs, addr, now)
	case operations.LoginUnchecked:
	}
}

// underLimit reports whether another attempt fits under limit failures
// in the window, counting those under way, else how long until one may.
func (lt *loginThrottle) underLimit(failures []time.Time, pending, limit int, now time.Time) (time.Duration, bool) {
	switch failures = lt.live(failures, now); {
	case len(failures) >= limit:
		return failures[len(failures)-limit].Add(lt.window).Sub(now), false
	case len(failures)+pending >= limit:
		return retrySoon, false
	}
	return 0, true
}

// liveFailures are the failures of e still in the window.
func (lt *loginThrottle) liveFailures(e *loginRateEntry, now time.Time) []time.Time {
	if e == nil {
		return nil
	}
	e.failures = lt.live(e.failures, now)
	return e.failures
}

// live drops the failures that left the window.
func (lt *loginThrottle) live(failures []time.Time, now time.Time) []time.Time {
	cutoff := now.Add(-lt.window)
	out := failures[:0]
	for _, t := range failures {
		if t.After(cutoff) {
			out = append(out, t)
		}
	}
	return out
}

func recordFailure[K comparable](lt *loginThrottle, m map[K]*loginRateEntry, key K, now time.Time) {
	e, ok := m[key]
	if !ok {
		makeRoom(m, lt.maxKeys, func(e *loginRateEntry) time.Time { return e.updated })
		e = &loginRateEntry{}
		m[key] = e
	}
	e.failures = append(lt.live(e.failures, now), now)
	e.updated = now
}

// liveUser returns username's failure streak, nil when there is none or
// it is forgotten. Caller holds lt.mu.
func (lt *loginThrottle) liveUser(username string, now time.Time) *userLock {
	u, ok := lt.users[username]
	if !ok {
		return nil
	}
	if now.Sub(u.lastFailure) > userForgetAfter {
		delete(lt.users, username)
		return nil
	}
	return u
}

// recordUserFailure extends username's streak and, past the free
// failures, locks it. Caller holds lt.mu.
func (lt *loginThrottle) recordUserFailure(username string, now time.Time) {
	u := lt.liveUser(username, now)
	if u == nil {
		makeRoom(lt.users, lt.maxKeys, func(u *userLock) time.Time { return u.lastFailure })
		u = &userLock{}
		lt.users[username] = u
	}
	u.failures++
	u.lastFailure = now
	if lock := lockAfter(u.failures); lock > 0 {
		u.lockedUntil = now.Add(lock)
	}
}

// lockAfter is the lock that a username's failures-th failure in a row
// sets, 0 for none.
func lockAfter(failures int) time.Duration {
	if over := failures - userFreeFailures; over > 0 {
		return userLockFor(over)
	}
	return 0
}

// userLockFor is the lock after the n-th failure past the free ones.
func userLockFor(n int) time.Duration {
	d := userBaseLock
	for i := 1; i < n && d < userMaxLock; i++ {
		d *= 2
	}
	return min(d, userMaxLock)
}

func countDown[K comparable](m map[K]int, key K) {
	if m[key]--; m[key] <= 0 {
		delete(m, key)
	}
}

// makeRoom evicts the oldest entry of m when it holds limit. Linear
// scan keeps the implementation tiny; at 4096 entries this is still
// well under a millisecond.
func makeRoom[K comparable, V any](m map[K]V, limit int, updated func(V) time.Time) {
	if len(m) < limit {
		return
	}
	var oldest K
	var oldestAt time.Time
	first := true
	for k, v := range m {
		if at := updated(v); first || at.Before(oldestAt) {
			oldest, oldestAt, first = k, at, false
		}
	}
	delete(m, oldest)
}

// addressBlock is what counts as one address: an IPv4 address, or the
// /64 an IPv6 client can pick addresses from.
func addressBlock(ip string) string {
	a, err := netip.ParseAddr(ip)
	if err != nil {
		return ip
	}
	if a = a.Unmap(); a.Is4() {
		return a.String()
	}
	p, err := a.WithZone("").Prefix(64)
	if err != nil {
		return ip
	}
	return p.String()
}

// A password check is slow on purpose and keeps a core busy, so only a
// few run at once. The rest wait a moment for their turn.
const (
	gateMaxWait        = 5 * time.Second
	gateMaxWaiting     = 128
	gateMaxWaitingAddr = 32
)

// passwordCheckSlots leaves a core to everything else.
func passwordCheckSlots() int { return min(max(runtime.GOMAXPROCS(0)-1, 2), 8) }

// passwordGate hands out the slots for password checks in order of
// arrival. One address never gets all of them, so the others get
// their turn.
type passwordGate struct {
	mu      sync.Mutex
	free    int
	perAddr int
	maxWait time.Duration
	inUse   map[string]int
	waiting []*gateWaiter
}

type gateWaiter struct {
	addr  string
	ready chan struct{} // closed once it has a slot
}

func newPasswordGate(slots int) *passwordGate {
	return &passwordGate{free: slots, perAddr: max(slots-1, 1), maxWait: gateMaxWait, inUse: map[string]int{}}
}

// acquire waits for a slot; false when none came free in time.
func (g *passwordGate) acquire(ctx context.Context, addr string) bool {
	w := &gateWaiter{addr: addr, ready: make(chan struct{})}
	g.mu.Lock()
	g.waiting = append(g.waiting, w)
	g.grant()
	if !w.granted() && (len(g.waiting) > gateMaxWaiting || g.waitingFrom(addr) > gateMaxWaitingAddr) {
		g.leave(w)
		g.mu.Unlock()
		return false
	}
	g.mu.Unlock()

	t := time.NewTimer(g.maxWait)
	defer t.Stop()
	select {
	case <-w.ready:
		return true
	case <-t.C:
	case <-ctx.Done():
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if w.granted() {
		return true
	}
	g.leave(w)
	return false
}

func (g *passwordGate) release(addr string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.free++
	countDown(g.inUse, addr)
	g.grant()
}

// grant gives free slots to the first waiters whose address may have
// one more. Caller holds g.mu.
func (g *passwordGate) grant() {
	for i := 0; i < len(g.waiting) && g.free > 0; {
		w := g.waiting[i]
		if g.inUse[w.addr] >= g.perAddr {
			i++
			continue
		}
		g.free--
		g.inUse[w.addr]++
		g.waiting = append(g.waiting[:i], g.waiting[i+1:]...)
		close(w.ready)
	}
}

func (g *passwordGate) waitingFrom(addr string) int {
	n := 0
	for _, w := range g.waiting {
		if w.addr == addr {
			n++
		}
	}
	return n
}

func (g *passwordGate) leave(w *gateWaiter) {
	for i, other := range g.waiting {
		if other == w {
			g.waiting = append(g.waiting[:i], g.waiting[i+1:]...)
			return
		}
	}
}

func (w *gateWaiter) granted() bool {
	select {
	case <-w.ready:
		return true
	default:
		return false
	}
}
