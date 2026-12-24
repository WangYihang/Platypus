package storage

import (
	"context"
	"database/sql"
	"errors"

	"github.com/WangYihang/Platypus/internal/user"
)

// ErrSignedOut refuses a write whose caller's session or token has ended.
var ErrSignedOut = errors.New("storage: the session or token has ended")

// WriteCheck is asked at the start of a write transaction whether its caller
// may still do it. It reads through w only: another connection could have to
// wait for this transaction.
type WriteCheck func(ctx context.Context, w *WriteReader) error

type writeCheckKey struct{}

// WithWriteCheck returns a context for the writes of one call. Those that give
// access or go on after the call (mayWrite, checkedTx, checkedExec) ask check
// first.
func WithWriteCheck(ctx context.Context, check WriteCheck) context.Context {
	return context.WithValue(ctx, writeCheckKey{}, check)
}

func writeCheck(ctx context.Context) WriteCheck {
	check, _ := ctx.Value(writeCheckKey{}).(WriteCheck)
	return check
}

// mayWrite asks the check of ctx, if it has one, in the write transaction tx.
func mayWrite(ctx context.Context, tx *sql.Tx) error {
	if check := writeCheck(ctx); check != nil {
		return check(ctx, &WriteReader{tx: tx})
	}
	return nil
}

// checkedTx begins a write transaction that mayWrite allows.
func checkedTx(ctx context.Context, db *sql.DB) (*sql.Tx, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	if err := mayWrite(ctx, tx); err != nil {
		_ = tx.Rollback()
		return nil, err
	}
	return tx, nil
}

// checkedExec is checkedTx for a single statement.
func checkedExec(ctx context.Context, db *sql.DB, q string, args ...any) (sql.Result, error) {
	if writeCheck(ctx) == nil {
		return db.ExecContext(ctx, q, args...)
	}
	tx, err := checkedTx(ctx, db)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.ExecContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	return res, tx.Commit()
}

// WriteReader reads what a WriteCheck needs, in its transaction.
type WriteReader struct{ tx *sql.Tx }

// HoldToken is ErrSignedOut unless the session or token still works. Until the
// transaction ends, nobody else can end it.
func (w *WriteReader) HoldToken(ctx context.Context, tokenID string) error {
	// It changes nothing, but on PostgreSQL a single statement that ends the
	// token does not take the write lock: it waits for the row.
	n, err := execCount(ctx, w.tx, `UPDATE auth_tokens SET revoked_at = revoked_at WHERE token_id = ? AND revoked_at IS NULL`, tokenID)
	if err == nil && n == 0 {
		return ErrSignedOut
	}
	return err
}

// UserRole is the user's role on the server, or ErrNotFound.
func (w *WriteReader) UserRole(ctx context.Context, userID string) (user.Role, error) {
	return queryRole(ctx, w.tx, `SELECT role FROM users WHERE id = ?`, userID)
}

// MemberRole is ProjectRepo.MemberRole.
func (w *WriteReader) MemberRole(ctx context.Context, projectID, userID string) (user.Role, error) {
	return memberRole(ctx, w.tx, projectID, userID)
}

// HasPermission is RoleRepo.HasPermission.
func (w *WriteReader) HasPermission(ctx context.Context, roleSlug, permSlug string) (bool, error) {
	return hasPermission(ctx, w.tx, roleSlug, permSlug)
}

func memberRole(ctx context.Context, db queryRower, projectID, userID string) (user.Role, error) {
	return queryRole(ctx, db, `SELECT role FROM project_members WHERE project_id = ? AND user_id = ?`, projectID, userID)
}

func queryRole(ctx context.Context, db queryRower, q string, args ...any) (user.Role, error) {
	var role string
	err := db.QueryRowContext(ctx, q, args...).Scan(&role)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	return user.Role(role), err
}
