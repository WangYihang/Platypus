package api

import (
	"context"
	"time"

	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/storage"
)

// sharedLoginThrottle is loginThrottle's database-backed twin, used with
// --cluster: every replica reads and writes the same failure counts and
// username streaks in the shared database (#505). A single server keeps
// the in-memory loginThrottle, so its behaviour does not change.
type sharedLoginThrottle struct {
	repo *storage.LoginThrottleRepo
	now  func() time.Time
}

const sharedLoginThrottleTimeout = 5 * time.Second

func newSharedLoginThrottle(db *storage.DB) *sharedLoginThrottle {
	return &sharedLoginThrottle{repo: db.LoginThrottle(), now: time.Now}
}

// loginThrottlePolicy builds the shared throttle policy from the login
// rate constants. Both implementations use the same values.
func loginThrottlePolicy() storage.LoginThrottlePolicy {
	return storage.LoginThrottlePolicy{
		Window:       loginRateWindow,
		MaxFailures:  loginRateMaxFailures,
		FreeFailures: userFreeFailures,
		BaseLock:     userBaseLock,
		MaxLock:      userMaxLock,
		ForgetAfter:  userForgetAfter,
	}
}

// Allow reports whether the attempt may proceed. A database error refuses
// the attempt (fail closed): a throttle that cannot read shared state must
// not silently stop limiting password guesses.
func (lt *sharedLoginThrottle) Allow(ip, username string) bool {
	ctx, cancel := context.WithTimeout(context.Background(), sharedLoginThrottleTimeout)
	defer cancel()
	ok, err := lt.repo.Allow(ctx, ip, username, lt.now(), loginThrottlePolicy())
	if err != nil {
		log.L.Error("login throttle: allow", "error", err.Error())
		return false
	}
	return ok
}

// Record records a login outcome in the shared state. A failed write only
// weakens the next few limits, so it is logged and does not change the
// login response.
func (lt *sharedLoginThrottle) Record(ip, username string, success bool) {
	ctx, cancel := context.WithTimeout(context.Background(), sharedLoginThrottleTimeout)
	defer cancel()
	var err error
	if success {
		err = lt.repo.RecordSuccess(ctx, ip, username)
	} else {
		err = lt.repo.RecordFailure(ctx, ip, username, lt.now(), loginThrottlePolicy())
	}
	if err != nil {
		log.L.Error("login throttle: record", "error", err.Error(), "success", success)
	}
}
