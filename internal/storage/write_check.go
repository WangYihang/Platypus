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

// AlsoWriteCheck is WithWriteCheck with check after the one that ctx has.
func AlsoWriteCheck(ctx context.Context, check WriteCheck) context.Context {
	first := writeCheck(ctx)
	if first == nil {
		return WithWriteCheck(ctx, check)
	}
	return WithWriteCheck(ctx, func(ctx context.Context, w *WriteReader) error {
		if err := first(ctx, w); err != nil {
			return err
		}
		return check(ctx, w)
	})
}

// AskWriteCheck asks the check of ctx, if it has one, outside a transaction: for
// what the call does elsewhere, such as on a host.
func AskWriteCheck(ctx context.Context, db *DB) error {
	if check := writeCheck(ctx); check != nil {
		return check(ctx, &WriteReader{db: db})
	}
	return nil
}

func writeCheck(ctx context.Context) WriteCheck {
	check, _ := ctx.Value(writeCheckKey{}).(WriteCheck)
	return check
}

// mayWrite asks the check of ctx, if it has one, in the write transaction tx.
func mayWrite(ctx context.Context, tx *sql.Tx) error {
	if check := writeCheck(ctx); check != nil {
		return check(ctx, &WriteReader{db: tx, tx: tx})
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

// WriteReader reads what a WriteCheck needs, in its transaction if there is one.
type WriteReader struct {
	db interface {
		queryer
		queryRower
	}
	tx *sql.Tx
}

// HoldToken is ErrSignedOut unless the session or token still works. Until the
// transaction, if there is one, ends, nobody else can end it.
func (w *WriteReader) HoldToken(ctx context.Context, tokenID string) error {
	if w.tx == nil {
		var one int
		err := w.db.QueryRowContext(ctx, `SELECT 1 FROM auth_tokens WHERE token_id = ? AND revoked_at IS NULL`, tokenID).Scan(&one)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrSignedOut
		}
		return err
	}
	// It changes nothing, but on PostgreSQL a single statement that ends the
	// token does not take the write lock: it waits for the row.
	n, err := execCount(ctx, w.tx, `UPDATE auth_tokens SET revoked_at = revoked_at WHERE token_id = ? AND revoked_at IS NULL`, tokenID)
	if err == nil && n == 0 {
		return ErrSignedOut
	}
	return err
}

// QueryRow is for packages with tables of their own.
func (w *WriteReader) QueryRow(ctx context.Context, q string, args ...any) *sql.Row {
	return w.db.QueryRowContext(ctx, q, args...)
}

// UserRole is the user's role on the server, or ErrNotFound.
func (w *WriteReader) UserRole(ctx context.Context, userID string) (user.Role, error) {
	return queryRole(ctx, w.db, `SELECT role FROM users WHERE id = ? AND `+living, userID)
}

// Member is ProjectRepo.Member: access that has ended is none here either.
func (w *WriteReader) Member(ctx context.Context, projectID, userID string) (*Membership, error) {
	return memberOf(ctx, w.db, projectID, userID)
}

// MembershipsOf is ProjectRepo.MembershipsOf.
func (w *WriteReader) MembershipsOf(ctx context.Context, userID string) ([]Membership, error) {
	return membershipsOf(ctx, w.db, userID, "")
}

// HasPermission is RoleRepo.HasPermission.
func (w *WriteReader) HasPermission(ctx context.Context, roleSlug, permSlug string) (bool, error) {
	return hasPermission(ctx, w.db, roleSlug, permSlug)
}

// PermissionAs is RoleRepo.PermissionAs.
func (w *WriteReader) PermissionAs(ctx context.Context, roleSlug, permSlug string) (bool, string, error) {
	return permissionAs(ctx, w.db, roleSlug, permSlug)
}

// HostUser is RoleRepo.HostUser.
func (w *WriteReader) HostUser(ctx context.Context, slug string) (string, error) {
	return roleHostUser(ctx, w.db, slug)
}

func queryRole(ctx context.Context, db queryRower, q string, args ...any) (user.Role, error) {
	var role string
	err := db.QueryRowContext(ctx, q, args...).Scan(&role)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	return user.Role(role), err
}

// Change runs change in a write transaction, as the repositories do for their
// own writes. It is for packages with tables of their own. If change takes
// memberships away, the displays of who had them end too; the last
// administrator of a project may go.
func (db *DB) Change(ctx context.Context, change func(*sql.Tx) error) error {
	tx, err := checkedTx(ctx, db.DB)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := change(tx); err != nil {
		return err
	}
	if err := endDisplays(ctx, tx); err != nil {
		return err
	}
	return tx.Commit()
}
