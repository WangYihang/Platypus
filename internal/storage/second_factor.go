package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// FormatSecondFactor: a user may have a second factor. An older server does
// not know the tables and would take the password alone, so nobody can set one
// up until every replica reads them.
const FormatSecondFactor = "second-factor"

// SecondFactor is the authenticator app of a user.
type SecondFactor struct {
	// Secret is what the app has. Reading it fails without the key-encryption
	// key, everything else does not.
	Secret func() (string, error)
	// LastStep is the last 30 seconds whose code was used.
	LastStep int64
	// Failures are the wrong codes in a row; the codes are locked until
	// LockedUntil.
	Failures    int
	LockedUntil time.Time
	CreatedAt   time.Time
	// RecoveryCodes is how many are left.
	RecoveryCodes int
}

// SecondFactorRepo reads and writes user_totp and user_recovery_codes.
type SecondFactorRepo struct{ db *sql.DB }

// SecondFactors returns the repository of second factors.
func (db *DB) SecondFactors() *SecondFactorRepo { return &SecondFactorRepo{db: db.DB} }

// Get returns the second factor of a user, or ErrNotFound.
func (r *SecondFactorRepo) Get(ctx context.Context, userID string) (*SecondFactor, error) {
	return getSecondFactor(ctx, r.db, userID)
}

func getSecondFactor(ctx context.Context, q interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, userID string,
) (*SecondFactor, error) {
	var f SecondFactor
	var sealed string
	var locked, created int64
	err := q.QueryRowContext(ctx, `
		SELECT secret, last_step, failures, locked_until_ms, created_at_ms,
		       (SELECT COUNT(*) FROM user_recovery_codes c WHERE c.user_id = t.user_id)
		  FROM user_totp t WHERE user_id = ?`, userID).
		Scan(&sealed, &f.LastStep, &f.Failures, &locked, &created, &f.RecoveryCodes)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	f.LockedUntil, f.CreatedAt = time.UnixMilli(locked).UTC(), time.UnixMilli(created).UTC()
	f.Secret = func() (string, error) { return openText(sealed) }
	return &f, nil
}

// Users returns the ids of the users who have one.
func (r *SecondFactorRepo) Users(ctx context.Context) (map[string]bool, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT user_id FROM user_totp`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := map[string]bool{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out[id] = true
	}
	return out, rows.Err()
}

// Unlock ends the count and the lock of wrong codes. Not for the user's own
// password change: whoever knows the password could then guess without a limit.
func (r *SecondFactorRepo) Unlock(ctx context.Context, userID string) error {
	_, err := r.db.ExecContext(ctx, `UPDATE user_totp SET failures = 0, locked_until_ms = 0 WHERE user_id = ?`, userID)
	return err
}

// SecondFactorTx is the second factor of one user within a transaction.
type SecondFactorTx struct {
	// Current is nil if the user has none.
	Current *SecondFactor

	ctx    context.Context
	tx     *sql.Tx
	userID string
}

// Change runs fn and commits what it did, unless fn returns an error. Write
// transactions run one after the other, over all replicas, so two guesses at
// the same moment both count and a code works once.
func (r *SecondFactorRepo) Change(ctx context.Context, userID string, fn func(*SecondFactorTx) error) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	cur, err := getSecondFactor(ctx, tx, userID)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return err
	}
	if err := fn(&SecondFactorTx{Current: cur, ctx: ctx, tx: tx, userID: userID}); err != nil {
		return err
	}
	return tx.Commit()
}

// SaveCount stores LastStep, Failures and LockedUntil of Current.
func (t *SecondFactorTx) SaveCount() error {
	f := t.Current
	return t.exec(`UPDATE user_totp SET last_step = ?, failures = ?, locked_until_ms = ? WHERE user_id = ?`,
		f.LastStep, f.Failures, f.LockedUntil.UnixMilli(), t.userID)
}

// UseRecoveryCode deletes the code and reports whether it was there.
func (t *SecondFactorTx) UseRecoveryCode(hash string) (bool, error) {
	n, err := execCount(t.ctx, t.tx, `DELETE FROM user_recovery_codes WHERE code_hash = ? AND user_id = ?`, hash, t.userID)
	return n > 0, err
}

// Set gives the user an app, in place of another one, and recovery codes.
func (t *SecondFactorTx) Set(secret string, lastStep int64, codeHashes []string, now time.Time) error {
	sealed, err := sealText(secret)
	if err != nil {
		return fmt.Errorf("seal the secret: %w", err)
	}
	if err := t.exec(`
		INSERT INTO user_totp (user_id, secret, last_step, created_at_ms) VALUES (?, ?, ?, ?)
		ON CONFLICT (user_id) DO UPDATE SET secret = excluded.secret, last_step = excluded.last_step,
		       failures = 0, locked_until_ms = 0, created_at_ms = excluded.created_at_ms`,
		t.userID, sealed, lastStep, now.UnixMilli()); err != nil {
		return err
	}
	return t.SetRecoveryCodes(codeHashes)
}

// SetRecoveryCodes replaces the recovery codes.
func (t *SecondFactorTx) SetRecoveryCodes(hashes []string) error {
	if err := t.exec(`DELETE FROM user_recovery_codes WHERE user_id = ?`, t.userID); err != nil {
		return err
	}
	for _, h := range hashes {
		if err := t.exec(`INSERT INTO user_recovery_codes (code_hash, user_id) VALUES (?, ?)`, h, t.userID); err != nil {
			return err
		}
	}
	return nil
}

// Remove deletes the app and the recovery codes.
func (t *SecondFactorTx) Remove() error {
	if err := t.SetRecoveryCodes(nil); err != nil {
		return err
	}
	return t.exec(`DELETE FROM user_totp WHERE user_id = ?`, t.userID)
}

func (t *SecondFactorTx) exec(query string, args ...any) error {
	_, err := t.tx.ExecContext(t.ctx, query, args...)
	return err
}
