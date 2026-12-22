package storage

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"strings"
	"time"
)

// LoginFailures is one login_throttle row: the failed sign-ins counted
// under ID, an opaque key of the caller's.
type LoginFailures struct {
	ID          string
	Failures    int
	LockedUntil time.Time
	// Recent is when the latest failures were, oldest first.
	Recent []time.Time
	// Expires is when the row stops counting.
	Expires time.Time
}

// LoginThrottleRepo reads and writes login_throttle, the failed sign-ins
// that the replicas of a server count together (#505).
type LoginThrottleRepo struct{ db *sql.DB }

// LoginThrottle returns the repository of failed sign-ins.
func (db *DB) LoginThrottle() *LoginThrottleRepo { return &LoginThrottleRepo{db: db.DB} }

// Get returns the row of id, empty when there is none or it has expired.
func (r *LoginThrottleRepo) Get(ctx context.Context, id string, now time.Time) (LoginFailures, error) {
	return getLoginFailures(ctx, r.db, id, now)
}

func getLoginFailures(ctx context.Context, q interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, id string, now time.Time,
) (LoginFailures, error) {
	f := LoginFailures{ID: id}
	var locked, expires int64
	var recent string
	err := q.QueryRowContext(ctx, `
		SELECT failures, locked_until_ms, recent_ms, expires_ms
		  FROM login_throttle WHERE id = ? AND expires_ms > ?`, id, now.UnixMilli()).
		Scan(&f.Failures, &locked, &recent, &expires)
	if errors.Is(err, sql.ErrNoRows) {
		return f, nil
	}
	if err != nil {
		return f, err
	}
	f.LockedUntil, f.Expires = time.UnixMilli(locked), time.UnixMilli(expires)
	for _, s := range strings.Split(recent, ",") {
		if ms, err := strconv.ParseInt(s, 10, 64); err == nil {
			f.Recent = append(f.Recent, time.UnixMilli(ms))
		}
	}
	return f, nil
}

// Count is how many rows there are, expired ones included.
func (r *LoginThrottleRepo) Count(ctx context.Context) (int, error) {
	var n int
	err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM login_throttle`).Scan(&n)
	return n, err
}

// Update changes the row of each id with its function, in one
// transaction, so failures counted at the same moment all count. With
// add false it changes only rows that exist. It returns how many rows it
// added and how many it left out.
func (r *LoginThrottleRepo) Update(ctx context.Context, now time.Time, add bool, change map[string]func(*LoginFailures)) (added, skipped int, err error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, 0, err
	}
	defer func() { _ = tx.Rollback() }()
	for id, fn := range change {
		f, err := getLoginFailures(ctx, tx, id, now)
		if err != nil {
			return 0, 0, err
		}
		fn(&f)
		known, err := updateLoginFailures(ctx, tx, f)
		if err != nil {
			return 0, 0, err
		}
		switch {
		case known:
		case !add:
			skipped++
		default:
			if err := insertLoginFailures(ctx, tx, f); err != nil {
				return 0, 0, err
			}
			added++
		}
	}
	return added, skipped, tx.Commit()
}

// recentMS is f.Recent as the column holds it.
func (f LoginFailures) recentMS() string {
	recent := make([]string, len(f.Recent))
	for i, t := range f.Recent {
		recent[i] = strconv.FormatInt(t.UnixMilli(), 10)
	}
	return strings.Join(recent, ",")
}

func (f LoginFailures) lockedUntilMS() int64 { return max(f.LockedUntil.UnixMilli(), 0) }

// updateLoginFailures reports false when there is no row to change.
func updateLoginFailures(ctx context.Context, tx *sql.Tx, f LoginFailures) (bool, error) {
	res, err := tx.ExecContext(ctx, `
		UPDATE login_throttle SET failures = ?, locked_until_ms = ?, recent_ms = ?, expires_ms = ?
		 WHERE id = ?`, f.Failures, f.lockedUntilMS(), f.recentMS(), f.Expires.UnixMilli(), f.ID)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

func insertLoginFailures(ctx context.Context, tx *sql.Tx, f LoginFailures) error {
	_, err := tx.ExecContext(ctx, `
		INSERT INTO login_throttle (id, failures, locked_until_ms, recent_ms, expires_ms)
		VALUES (?, ?, ?, ?, ?)`, f.ID, f.Failures, f.lockedUntilMS(), f.recentMS(), f.Expires.UnixMilli())
	return err
}

// Delete forgets the failures of two ids, after a successful sign-in.
func (r *LoginThrottleRepo) Delete(ctx context.Context, a, b string) error {
	_, err := r.db.ExecContext(ctx, `DELETE FROM login_throttle WHERE id IN (?, ?)`, a, b)
	return err
}

// DeleteExpired drops the rows that no longer count.
func (r *LoginThrottleRepo) DeleteExpired(ctx context.Context, now time.Time) error {
	_, err := r.db.ExecContext(ctx, `DELETE FROM login_throttle WHERE expires_ms <= ?`, now.UnixMilli())
	return err
}
