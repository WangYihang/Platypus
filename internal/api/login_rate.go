package api

import (
	"sync"
	"time"
)

// loginRateWindow is how far back the throttle counts failures. A
// rolling-window approach is simpler than a token bucket here: we
// already need the per-key failure log for audit, and "5 failures in
// the last minute" matches what we'd write in incident docs.
const (
	loginRateWindow      = 60 * time.Second
	loginRateMaxFailures = 5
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
)

// loginThrottle is an in-memory per-(ip, username) rolling-window
// counter for /api/v1/auth/login, plus a per-username exponential
// backoff (userLock) that ignores the address. Built from scratch (no
// golang.org/x/time/rate dependency) because:
//
//   - Token-bucket semantics don't quite match what we want — we care
//     about *failure* counts, not all requests, so a successful login
//     shouldn't drain the bucket.
//   - The bucket needs to clear instantly on success (a real user
//     finally typing the right password) without that drain.
//
// Concurrent access is gated by a single mutex. The map can grow if
// an attacker fans across many usernames; we cap it at maxKeys and
// evict the oldest entry when it exceeds (best-effort, the cap is a
// memory bound, not a security guarantee).
type loginThrottle struct {
	mu      sync.Mutex
	now     func() time.Time
	window  time.Duration
	max     int
	maxKeys int
	state   map[loginRateKey]*loginRateEntry
	users   map[string]*userLock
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
	return &loginThrottle{
		now:     time.Now,
		window:  loginRateWindow,
		max:     loginRateMaxFailures,
		maxKeys: 4096,
		state:   make(map[loginRateKey]*loginRateEntry),
		users:   make(map[string]*userLock),
	}
}

// userLocked reports whether username is in a backoff lock. Caller
// holds lt.mu.
func (lt *loginThrottle) userLocked(username string, now time.Time) bool {
	u, ok := lt.users[username]
	if !ok {
		return false
	}
	if now.Sub(u.lastFailure) > userForgetAfter {
		delete(lt.users, username)
		return false
	}
	return now.Before(u.lockedUntil)
}

// recordUserFailure extends username's streak and, past the free
// failures, locks it. Caller holds lt.mu.
func (lt *loginThrottle) recordUserFailure(username string, now time.Time) {
	u, ok := lt.users[username]
	if !ok || now.Sub(u.lastFailure) > userForgetAfter {
		if !ok && len(lt.users) >= lt.maxKeys {
			lt.evictOldestUser()
		}
		u = &userLock{}
		lt.users[username] = u
	}
	u.failures++
	u.lastFailure = now
	if over := u.failures - userFreeFailures; over > 0 {
		u.lockedUntil = now.Add(userLockFor(over))
	}
}

// userLockFor is the lock after the n-th failure past the free ones.
func userLockFor(n int) time.Duration {
	d := userBaseLock
	for i := 1; i < n && d < userMaxLock; i++ {
		d *= 2
	}
	return min(d, userMaxLock)
}

// evictOldestUser drops the username whose last failure is oldest, a
// memory bound like the per-key cap. Caller holds lt.mu.
func (lt *loginThrottle) evictOldestUser() {
	var oldest string
	var oldestT time.Time
	for k, v := range lt.users {
		if oldest == "" || v.lastFailure.Before(oldestT) {
			oldest, oldestT = k, v.lastFailure
		}
	}
	delete(lt.users, oldest)
}

// Allow reports whether a fresh login attempt for (ip, username) may
// proceed. Returns false if the caller has already exceeded
// max failures inside the window, or the username is in a backoff
// lock — the handler should respond with 429 immediately, without
// invoking bcrypt.
func (lt *loginThrottle) Allow(ip, username string) bool {
	lt.mu.Lock()
	defer lt.mu.Unlock()

	if lt.userLocked(username, lt.now()) {
		return false
	}
	key := loginRateKey{ip: ip, username: username}
	e, ok := lt.state[key]
	if !ok {
		return true
	}
	cutoff := lt.now().Add(-lt.window)
	live := e.failures[:0]
	for _, t := range e.failures {
		if t.After(cutoff) {
			live = append(live, t)
		}
	}
	e.failures = live
	return len(live) < lt.max
}

// RetryAfter is how long until Allow lets (ip, username) try again, if
// nothing else fails meanwhile; 0 when it would now.
func (lt *loginThrottle) RetryAfter(ip, username string) time.Duration {
	lt.mu.Lock()
	defer lt.mu.Unlock()

	now := lt.now()
	var wait time.Duration
	if lt.userLocked(username, now) {
		wait = lt.users[username].lockedUntil.Sub(now)
	}
	if e, ok := lt.state[loginRateKey{ip: ip, username: username}]; ok && len(e.failures) >= lt.max {
		// The window has room again once this failure has left it.
		wait = max(wait, e.failures[len(e.failures)-lt.max].Add(lt.window).Sub(now))
	}
	return wait
}

// Record updates the throttle with the outcome of a login attempt.
// On success, the (ip, username) entry is cleared so a real user
// regaining access immediately has a fresh budget. On failure, the
// timestamp is appended; the next Allow check will weigh it against
// the rolling window.
func (lt *loginThrottle) Record(ip, username string, success bool) {
	lt.mu.Lock()
	defer lt.mu.Unlock()

	key := loginRateKey{ip: ip, username: username}
	if success {
		delete(lt.state, key)
		delete(lt.users, username)
		return
	}
	lt.recordUserFailure(username, lt.now())

	e, ok := lt.state[key]
	if !ok {
		e = &loginRateEntry{}
		// Best-effort cap: if we're at the limit, evict the oldest
		// entry by wall-clock update time. Linear scan keeps the
		// implementation tiny; at maxKeys=4096 this is still well
		// under a millisecond.
		if len(lt.state) >= lt.maxKeys {
			var oldestK loginRateKey
			var oldestT time.Time
			first := true
			for k, v := range lt.state {
				if first || v.updated.Before(oldestT) {
					oldestK = k
					oldestT = v.updated
					first = false
				}
			}
			delete(lt.state, oldestK)
		}
		lt.state[key] = e
	}
	now := lt.now()
	cutoff := now.Add(-lt.window)
	live := e.failures[:0]
	for _, t := range e.failures {
		if t.After(cutoff) {
			live = append(live, t)
		}
	}
	e.failures = append(live, now)
	e.updated = now
}
