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

const (
	// sharedLoginTimeout bounds each database call of SharedLogins: a slow
	// database must not hold up a sign-in.
	sharedLoginTimeout = 2 * time.Second
	// loginRowsRecount is how old the number of rows may get.
	loginRowsRecount = 10 * time.Second
	// loginFullWarnEvery is how often the log tells of a full table.
	loginFullWarnEvery = time.Hour
)

// LoginKey names whom a password attempt counts for.
type LoginKey struct {
	IP       string
	Block    string // what counts as one address, an IPv6 network for example
	Username string
}

// LoginCounts are the wrong passwords that limit an attempt.
type LoginCounts struct {
	// Failures in a row for the user name, which is locked until
	// LockedUntil.
	Failures    int
	LockedUntil time.Time
	// Pair and Block are when the latest failures were, oldest first, for
	// the address with the user name and for the address over all names.
	Pair, Block []time.Time
	// Known: the user name has signed in from the address lately.
	Known bool
}

// LoginRules say how SharedLogins keeps the counts; the limits
// themselves are applied by its caller.
type LoginRules struct {
	// Window is how long a failure counts in Pair and Block, which hold
	// the latest PairMax and BlockMax.
	Window            time.Duration
	PairMax, BlockMax int
	// LockFor is how long the n-th failure in a row locks a user name; 0
	// for not at all. The row is forgotten ForgetAfter the last failure.
	LockFor     func(n int) time.Duration
	ForgetAfter time.Duration
	KnownFor    time.Duration
	// MaxRows bounds the table, about: beyond it new names and addresses
	// are not stored.
	MaxRows int
}

// SharedLogins keeps the counts of wrong passwords in the database, so
// all replicas count together.
type SharedLogins struct {
	rows  *storage.LoginThrottleRepo
	key   []byte
	kind  string
	rules LoginRules
	// missedUntil is until when (Unix ms) the database may lack a failure.
	missedUntil atomic.Int64

	mu        sync.Mutex
	stored    int // rows in the table, as last counted plus those added here
	countedAt time.Time
	warnedAt  time.Time // of the full table
}

// NewSharedLogins counts in db, together with the replicas that hold the
// same clusterSecret. Attempts of another kind are counted apart. The key
// of the row ids is derived from clusterSecret and used for nothing else.
func NewSharedLogins(db *storage.DB, clusterSecret []byte, kind string, rules LoginRules) *SharedLogins {
	m := hmac.New(sha256.New, clusterSecret)
	m.Write([]byte("platypus-login-throttle/v1"))
	return &SharedLogins{rows: db.LoginThrottle(), key: m.Sum(nil), kind: kind, rules: rules}
}

// loginIDs are the ids of the rows of a LoginKey.
type loginIDs struct{ user, pair, block, known string }

// ids: an address holds no line break, so no two keys share an id.
func (s *SharedLogins) ids(k LoginKey) loginIDs {
	id := func(what string) string {
		m := hmac.New(sha256.New, s.key)
		m.Write([]byte(s.kind + "\n" + what))
		return hex.EncodeToString(m.Sum(nil))
	}
	return loginIDs{
		user:  id("user\n" + k.Username),
		pair:  id("pair\n" + k.IP + "\n" + k.Username),
		block: id("block\n" + k.Block),
		known: id("known\n" + k.Block + "\n" + k.Username),
	}
}

// Counts reads what limits an attempt of k.
func (s *SharedLogins) Counts(k LoginKey, now time.Time) (LoginCounts, error) {
	ctx, cancel := context.WithTimeout(context.Background(), sharedLoginTimeout)
	defer cancel()
	ids := s.ids(k)
	rows, err := s.rows.Get(ctx, now, ids.user, ids.pair, ids.block, ids.known)
	if err != nil {
		s.warn(err)
		return LoginCounts{}, err
	}
	user, pair, block, known := rows[0], rows[1], rows[2], rows[3]
	return LoginCounts{
		Failures: user.Failures, LockedUntil: user.LockedUntil,
		Pair: pair.Recent, Block: block.Recent, Known: known.Expires.After(now),
	}, nil
}

// Missed reports whether a failure of this replica was not stored lately,
// so that its own counts must hold too.
func (s *SharedLogins) Missed(now time.Time) bool { return now.UnixMilli() < s.missedUntil.Load() }

// Failed counts a wrong password.
func (s *SharedLogins) Failed(k LoginKey, now time.Time) {
	ids := s.ids(k)
	recent := func(limit int) func(*storage.LoginFailures) {
		return func(f *storage.LoginFailures) {
			f.Recent = append(f.Recent, now)
			f.Recent = f.Recent[max(len(f.Recent)-limit, 0):] // older ones decide nothing
			f.Expires = now.Add(s.rules.Window)
		}
	}
	stored := s.update(now, map[string]func(*storage.LoginFailures){
		ids.user: func(f *storage.LoginFailures) {
			f.Failures++
			f.Expires = now.Add(s.rules.ForgetAfter)
			if lock := s.rules.LockFor(f.Failures); lock > 0 {
				f.LockedUntil = now.Add(lock)
			}
		},
		ids.pair:  recent(s.rules.PairMax),
		ids.block: recent(s.rules.BlockMax),
	})
	if !stored {
		s.missedUntil.Store(now.Add(s.rules.ForgetAfter).UnixMilli())
	}
}

// Succeeded forgets the failures of the user name until now, and notes that it
// is known at the address. A later failure, which may be stored already, counts.
func (s *SharedLogins) Succeeded(k LoginKey, now time.Time) {
	ctx, cancel := context.WithTimeout(context.Background(), sharedLoginTimeout)
	defer cancel()
	ids := s.ids(k)
	s.warn(s.rows.Forget(ctx, map[string]time.Time{ids.user: now.Add(s.rules.ForgetAfter), ids.pair: now.Add(s.rules.Window)}))
	s.update(now, map[string]func(*storage.LoginFailures){
		ids.known: func(f *storage.LoginFailures) { f.Expires = now.Add(s.rules.KnownFor) },
	})
}

// update changes rows and reports whether all of them were stored.
func (s *SharedLogins) update(now time.Time, change map[string]func(*storage.LoginFailures)) bool {
	ctx, cancel := context.WithTimeout(context.Background(), sharedLoginTimeout)
	defer cancel()
	added, skipped, err := s.rows.Update(ctx, now, s.hasRoom(ctx, now), change)
	s.warn(err)
	s.noteStored(now, added, skipped)
	return err == nil && skipped == 0
}

// hasRoom reports whether the table may take new rows. The number is not
// exact: rows that other replicas add show at the next count.
func (s *SharedLogins) hasRoom(ctx context.Context, now time.Time) bool {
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
	return s.stored < s.rules.MaxRows
}

// noteStored keeps the number of rows, and tells of a full table.
func (s *SharedLogins) noteStored(now time.Time, added, skipped int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stored += added
	if skipped > 0 && now.Sub(s.warnedAt) >= loginFullWarnEvery {
		s.warnedAt = now
		log.L.Warn("login_throttle_full", "max_rows", s.rules.MaxRows, "hint", "very many user names or addresses failed to sign in; new ones count per replica until older ones expire")
	}
}

func (s *SharedLogins) warn(err error) {
	if err != nil {
		log.L.Warn("login_throttle_not_shared", "error", err.Error(), "hint", "wrong passwords count per replica until the database answers")
	}
}
