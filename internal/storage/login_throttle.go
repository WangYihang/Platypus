package storage

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// LoginThrottlePolicy is the timing and limit configuration for the
// failed-login throttle. The API keeps the defaults; storage applies
// them to the shared tables so every replica counts attempts the same
// way (#505).
type LoginThrottlePolicy struct {
	// Window is how far back a (ip, username) failure counts.
	Window time.Duration
	// MaxFailures is the number of failures allowed in Window.
	MaxFailures int
	// FreeFailures is the username streak that costs no lock.
	FreeFailures int
	// BaseLock and MaxLock bound the username backoff: the first failure
	// past FreeFailures locks for BaseLock, each later one doubles it,
	// capped at MaxLock.
	BaseLock time.Duration
	MaxLock  time.Duration
	// ForgetAfter drops a username streak this long after its last
	// failure.
	ForgetAfter time.Duration
}

// UserLockFor is the lock after the n-th failure past the free ones.
func (p LoginThrottlePolicy) UserLockFor(n int) time.Duration {
	d := p.BaseLock
	for i := 1; i < n && d < p.MaxLock; i++ {
		d *= 2
	}
	if d > p.MaxLock {
		return p.MaxLock
	}
	return d
}

// LoginThrottleRepo reads and writes the shared failed-login throttle
// state (login_throttle_failures, login_throttle_users).
type LoginThrottleRepo struct {
	db *sql.DB
}

// LoginThrottle returns the failed-login throttle repository.
func (db *DB) LoginThrottle() *LoginThrottleRepo {
	return &LoginThrottleRepo{db: db.DB}
}

// Allow reports whether a fresh login attempt for (ip, username) may
// proceed at now. It is false while the username is in its backoff lock
// or the address has used MaxFailures inside Window.
func (r *LoginThrottleRepo) Allow(ctx context.Context, ip, username string, now time.Time, p LoginThrottlePolicy) (bool, error) {
	locked, err := r.userLocked(ctx, username, now, p)
	if err != nil {
		return false, err
	}
	if locked {
		return false, nil
	}
	cutoff := now.Add(-p.Window).UnixMilli()
	var failures int64
	if err := r.db.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM login_throttle_failures
		WHERE ip = ? AND username = ? AND failed_at_ms > ?`,
		ip, username, cutoff).Scan(&failures); err != nil {
		return false, err
	}
	return failures < int64(p.MaxFailures), nil
}

// userLocked reports whether username is in a backoff lock that has not
// expired and is not stale.
func (r *LoginThrottleRepo) userLocked(ctx context.Context, username string, now time.Time, p LoginThrottlePolicy) (bool, error) {
	var lastFailureMs, lockedUntilMs int64
	err := r.db.QueryRowContext(ctx, `
		SELECT last_failure_ms, locked_until_ms
		FROM login_throttle_users WHERE username = ?`, username).
		Scan(&lastFailureMs, &lockedUntilMs)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	nowMs := now.UnixMilli()
	if nowMs-lastFailureMs > p.ForgetAfter.Milliseconds() {
		return false, nil
	}
	return nowMs < lockedUntilMs, nil
}

// RecordFailure records one failed login at now and extends the
// username's failure streak and backoff lock. Age-expired rows are
// pruned in the same transaction so the tables stay bounded.
func (r *LoginThrottleRepo) RecordFailure(ctx context.Context, ip, username string, now time.Time, p LoginThrottlePolicy) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	nowMs := now.UnixMilli()
	if _, err := tx.ExecContext(ctx,
		`DELETE FROM login_throttle_failures WHERE failed_at_ms <= ?`,
		nowMs-p.Window.Milliseconds()); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO login_throttle_failures (ip, username, failed_at_ms) VALUES (?, ?, ?)`,
		ip, username, nowMs); err != nil {
		return err
	}
	if err := recordUserFailureTx(ctx, tx, username, nowMs, p); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx,
		`DELETE FROM login_throttle_users WHERE last_failure_ms < ?`,
		nowMs-p.ForgetAfter.Milliseconds()); err != nil {
		return err
	}
	return tx.Commit()
}

// recordUserFailureTx extends username's streak and lock inside tx.
func recordUserFailureTx(ctx context.Context, tx *sql.Tx, username string, nowMs int64, p LoginThrottlePolicy) error {
	var failures, lastFailureMs int64
	err := tx.QueryRowContext(ctx,
		`SELECT failures, last_failure_ms FROM login_throttle_users WHERE username = ?`,
		username).Scan(&failures, &lastFailureMs)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if errors.Is(err, sql.ErrNoRows) || nowMs-lastFailureMs > p.ForgetAfter.Milliseconds() {
		failures = 0
	}
	failures++
	var lockedUntilMs int64
	if over := int(failures) - p.FreeFailures; over > 0 {
		lockedUntilMs = nowMs + p.UserLockFor(over).Milliseconds()
	}
	_, err = tx.ExecContext(ctx, `
		INSERT INTO login_throttle_users (username, failures, last_failure_ms, locked_until_ms)
		VALUES (?, ?, ?, ?)
		ON CONFLICT(username) DO UPDATE SET
			failures = excluded.failures,
			last_failure_ms = excluded.last_failure_ms,
			locked_until_ms = excluded.locked_until_ms`,
		username, failures, nowMs, lockedUntilMs)
	return err
}

// RecordSuccess clears both the (ip, username) failure window and the
// username's failure streak and lock.
func (r *LoginThrottleRepo) RecordSuccess(ctx context.Context, ip, username string) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx,
		`DELETE FROM login_throttle_failures WHERE ip = ? AND username = ?`,
		ip, username); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx,
		`DELETE FROM login_throttle_users WHERE username = ?`, username); err != nil {
		return err
	}
	return tx.Commit()
}
