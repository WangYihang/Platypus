package api

import (
	"time"

	"github.com/WangYihang/Platypus/internal/authn"
	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/storage"
)

// sharedLoginMaxRows bounds the table of wrong passwords, so made-up user
// names cannot fill the database.
const sharedLoginMaxRows = 100_000

// sharedLoginRules keep the counts that loginThrottle needs.
func sharedLoginRules() authn.LoginRules {
	return authn.LoginRules{
		Window: loginRateWindow, PairMax: loginRateMaxFailures, BlockMax: addrMaxFailures,
		LockFor:     lockAfter,
		ForgetAfter: userForgetAfter, KnownFor: knownUserFor,
		MaxRows: sharedLoginMaxRows,
	}
}

// ShareLoginThrottle counts wrong passwords, at sign-in and when changing
// the password, together with the other replicas, which hold the same
// clusterSecret (#505). Call at startup.
func (h *AuthHandler) ShareLoginThrottle(db *storage.DB, clusterSecret []byte) *AuthHandler {
	login := newLoginThrottle()
	login.shared = authn.NewSharedLogins(db, clusterSecret, "login", sharedLoginRules())
	password := newPasswordThrottle(login.gate)
	password.shared = authn.NewSharedLogins(db, clusterSecret, "password", sharedLoginRules())
	h.deps.LoginThrottle, h.deps.PasswordThrottle = login, password
	h.ops = operations.New(h.deps)
	return h
}

// reserveShared is reserve with the counts of all replicas. Attempts
// under way are known only here, so replicas do not see each other's.
//
// The counts are read without holding lt.mu. When an attempt ended
// meanwhile, its failure may be in neither them nor the attempts under
// way, so they are read again.
func (lt *loginThrottle) reserveShared(key authn.LoginKey) (time.Duration, bool) {
	for range 3 {
		lt.mu.Lock()
		settled := lt.settled
		lt.mu.Unlock()
		counts, err := lt.shared.Counts(key, lt.now())
		if wait, ok, done := lt.admitShared(key, settled, counts, err); done {
			return wait, ok
		}
	}
	return retrySoon, false
}

// admitShared decides on the counts read, unless an attempt has ended
// since settled: then done is false.
func (lt *loginThrottle) admitShared(key authn.LoginKey, settled uint64, counts authn.LoginCounts, err error) (wait time.Duration, ok, done bool) {
	lt.mu.Lock()
	defer lt.mu.Unlock()
	now := lt.now()
	local := lt.localCounts(key, now)
	if err != nil {
		wait, ok = lt.admit(key, now, local)
		return wait, ok, true
	}
	if lt.settled != settled {
		return 0, false, false
	}
	counts.Known = counts.Known || local.Known
	all := []authn.LoginCounts{counts}
	if lt.shared.Missed(now) {
		local.Known = counts.Known
		all = append(all, local)
	}
	wait, ok = lt.admit(key, now, all...)
	return wait, ok, true
}
