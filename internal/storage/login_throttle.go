package storage

import (
	"context"
	"database/sql"
	"slices"
	"strconv"
	"strings"
	"time"
)

// LoginFailures is one login_throttle row: the wrong passwords counted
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

// LoginThrottleRepo reads and writes login_throttle, the wrong
// passwords that the replicas of a server count together.
type LoginThrottleRepo struct{ db *Pool }

// LoginThrottle returns the repository of wrong passwords.
func (db *DB) LoginThrottle() *LoginThrottleRepo { return &LoginThrottleRepo{db: db.Pool} }

// Get returns the rows of ids in their order, empty ones for those that
// do not exist or have expired.
func (r *LoginThrottleRepo) Get(ctx context.Context, now time.Time, ids ...string) ([]LoginFailures, error) {
	return getLoginFailures(ctx, r.db, now, ids...)
}

func getLoginFailures(ctx context.Context, q interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}, now time.Time, ids ...string,
) ([]LoginFailures, error) {
	out := make([]LoginFailures, len(ids))
	args := []any{now.UnixMilli()}
	for i, id := range ids {
		out[i].ID = id
		args = append(args, id)
	}
	rows, err := q.QueryContext(ctx, `
		SELECT id, failures, locked_until_ms, recent_ms, expires_ms
		  FROM login_throttle WHERE expires_ms > ? AND id IN (?`+strings.Repeat(", ?", len(ids)-1)+`)`, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var f LoginFailures
		var locked, expires int64
		var recent string
		if err := rows.Scan(&f.ID, &f.Failures, &locked, &recent, &expires); err != nil {
			return nil, err
		}
		f.LockedUntil, f.Expires = time.UnixMilli(locked), time.UnixMilli(expires)
		f.Recent = parseRecentMS(recent)
		out[slices.Index(ids, f.ID)] = f
	}
	return out, rows.Err()
}

func parseRecentMS(s string) []time.Time {
	var out []time.Time
	for v := range strings.SplitSeq(s, ",") {
		if ms, err := strconv.ParseInt(v, 10, 64); err == nil {
			out = append(out, time.UnixMilli(ms))
		}
	}
	return out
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
		rows, err := getLoginFailures(ctx, tx, now, id)
		if err != nil {
			return 0, 0, err
		}
		f := rows[0]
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

// Forget deletes the row of each id that expires by its time.
func (r *LoginThrottleRepo) Forget(ctx context.Context, by map[string]time.Time) error {
	for id, at := range by {
		if _, err := r.db.ExecContext(ctx, `DELETE FROM login_throttle WHERE id = ? AND expires_ms <= ?`, id, at.UnixMilli()); err != nil {
			return err
		}
	}
	return nil
}

// DeleteExpired drops the rows that no longer count.
func (r *LoginThrottleRepo) DeleteExpired(ctx context.Context, now time.Time) error {
	_, err := r.db.ExecContext(ctx, `DELETE FROM login_throttle WHERE expires_ms <= ?`, now.UnixMilli())
	return err
}
