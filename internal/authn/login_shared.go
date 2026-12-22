package authn

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"sync"
	"sync/atomic"
	"time"

	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/storage"
)

// sharedLoginTimeout bounds each database call of the shared throttle: a
// slow database must not hold up a sign-in.
const sharedLoginTimeout = 2 * time.Second

// LoginThrottle limits failed sign-ins (operations.LoginThrottle).
type LoginThrottle interface {
	Allow(ip, username string) bool
	RetryAfter(ip, username string) time.Duration
	Record(ip, username string, success bool)
}

// LoginLimits are the limits a shared throttle applies.
type LoginLimits struct {
	// MaxFailures of an address and user name within Window use up its
	// budget.
	Window      time.Duration
	MaxFailures int
	// A user name is locked for LockFor(n) after its n-th failure in a row
	// past FreeFailures. ForgetAfter its last failure the count starts
	// again.
	FreeFailures int
	LockFor      func(n int) time.Duration
	ForgetAfter  time.Duration
	Now          func() time.Time
	// MaxRows bounds the table, about: beyond it a new user name or
	// address counts only in memory.
	MaxRows int
}

// sharedLoginThrottle applies the limits to failures counted in the
// database, so all replicas count together (#505).
//
// The replica also counts in memory. It goes by that count while the
// database does not answer, and by both once a failure was not stored: the limits then apply at least per replica.
type sharedLoginThrottle struct {
	rows  *storage.LoginThrottleRepo
	key   []byte
	local LoginThrottle
	lim   LoginLimits
	// missedUntil is until when (Unix ms) the database may lack a failure
	// counted here.
	missedUntil atomic.Int64

	mu        sync.Mutex
	stored    int // rows in the table, as last counted plus those added here
	countedAt time.Time
	warnedAt  time.Time // of the full table
}

const (
	// loginRowsRecount is how old the number of rows may get.
	loginRowsRecount = 10 * time.Second
	// loginFullWarnEvery is how often the log tells of a full table.
	loginFullWarnEvery = time.Hour
)

// NewSharedLoginThrottle counts in db, together with the replicas that
// hold the same clusterSecret; local is the count of this replica alone.
// The key of the row ids is derived from clusterSecret and used for
// nothing else.
func NewSharedLoginThrottle(db *storage.DB, clusterSecret []byte, lim LoginLimits, local LoginThrottle) LoginThrottle {
	m := hmac.New(sha256.New, clusterSecret)
	m.Write([]byte("platypus-login-throttle/v1"))
	return &sharedLoginThrottle{rows: db.LoginThrottle(), key: m.Sum(nil), local: local, lim: lim}
}

// ids are the row ids of the user name, and of the address with it. An
// address holds no line break, so no two pairs share an id.
func (s *sharedLoginThrottle) ids(ip, username string) (user, pair string) {
	id := func(what string) string {
		m := hmac.New(sha256.New, s.key)
		m.Write([]byte(what))
		return hex.EncodeToString(m.Sum(nil))
	}
	return id("user\n" + username), id("pair\n" + ip + "\n" + username)
}

// wait is how long (ip, username) is refused for.
func (s *sharedLoginThrottle) wait(ip, username string) (time.Duration, error) {
	ctx, cancel := context.WithTimeout(context.Background(), sharedLoginTimeout)
	defer cancel()
	now := s.lim.Now()
	userID, pairID := s.ids(ip, username)
	user, err := s.rows.Get(ctx, userID, now)
	if err != nil {
		return 0, err
	}
	pair, err := s.rows.Get(ctx, pairID, now)
	if err != nil {
		return 0, err
	}
	wait := max(user.LockedUntil.Sub(now), 0)
	if n := len(pair.Recent); n >= s.lim.MaxFailures {
		// The window has room again once this failure has left it.
		wait = max(wait, pair.Recent[n-s.lim.MaxFailures].Add(s.lim.Window).Sub(now))
	}
	return wait, nil
}

// Allow implements LoginThrottle.
func (s *sharedLoginThrottle) Allow(ip, username string) bool {
	wait, err := s.wait(ip, username)
	if err != nil {
		s.warn(err)
		return s.local.Allow(ip, username)
	}
	return wait <= 0 && (!s.missed() || s.local.Allow(ip, username))
}

// RetryAfter implements LoginThrottle.
func (s *sharedLoginThrottle) RetryAfter(ip, username string) time.Duration {
	wait, err := s.wait(ip, username)
	if err != nil {
		return s.local.RetryAfter(ip, username)
	}
	if s.missed() {
		wait = max(wait, s.local.RetryAfter(ip, username))
	}
	return wait
}

func (s *sharedLoginThrottle) missed() bool { return s.lim.Now().UnixMilli() < s.missedUntil.Load() }

// Record implements LoginThrottle.
func (s *sharedLoginThrottle) Record(ip, username string, success bool) {
	s.local.Record(ip, username, success)
	ctx, cancel := context.WithTimeout(context.Background(), sharedLoginTimeout)
	defer cancel()
	now := s.lim.Now()
	userID, pairID := s.ids(ip, username)
	if success {
		s.warn(s.rows.Delete(ctx, userID, pairID))
		return
	}
	added, skipped, err := s.rows.Update(ctx, now, s.hasRoom(ctx, now), map[string]func(*storage.LoginFailures){
		userID: func(f *storage.LoginFailures) {
			f.Failures++
			f.Expires = now.Add(s.lim.ForgetAfter)
			if over := f.Failures - s.lim.FreeFailures; over > 0 {
				f.LockedUntil = now.Add(s.lim.LockFor(over))
			}
		},
		pairID: func(f *storage.LoginFailures) {
			f.Recent = append(f.Recent, now)
			// Older ones decide nothing.
			f.Recent = f.Recent[max(len(f.Recent)-s.lim.MaxFailures, 0):]
			f.Expires = now.Add(s.lim.Window)
		},
	})
	if err != nil || skipped > 0 {
		s.missedUntil.Store(now.Add(s.lim.ForgetAfter).UnixMilli())
	}
	s.warn(err)
	s.noteStored(now, added, skipped)
}

// hasRoom reports whether the table may take new rows. The number is not
// exact: rows that other replicas add show at the next count.
func (s *sharedLoginThrottle) hasRoom(ctx context.Context, now time.Time) bool {
	s.mu.Lock()
	recount := now.Sub(s.countedAt) >= loginRowsRecount
	if recount {
		s.countedAt = now
	}
	s.mu.Unlock()
	if recount {
		// Counted without the lock: a slow database holds up one sign-in.
		if n, err := s.rows.Count(ctx); err == nil {
			s.mu.Lock()
			s.stored = n
			s.mu.Unlock()
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.stored < s.lim.MaxRows
}

// noteStored keeps the number of rows, and tells of a full table.
func (s *sharedLoginThrottle) noteStored(now time.Time, added, skipped int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stored += added
	if skipped > 0 && now.Sub(s.warnedAt) >= loginFullWarnEvery {
		s.warnedAt = now
		log.L.Warn("login_throttle_full", "max_rows", s.lim.MaxRows, "hint", "very many user names or addresses failed to sign in; new ones count per replica until older ones expire")
	}
}

func (s *sharedLoginThrottle) warn(err error) {
	if err != nil {
		log.L.Warn("login_throttle_not_shared", "error", err.Error(), "hint", "failed sign-ins count per replica until the database answers")
	}
}
