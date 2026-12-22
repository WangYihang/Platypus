package storage

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/WangYihang/Platypus/internal/user"
)

// Users returns a UserRepo bound to this DB. The repo is a thin method
// receiver — no state of its own — so callers can instantiate it inline.
func (db *DB) Users() *UserRepo {
	return &UserRepo{db: db.DB}
}

// UserRepo encapsulates row-level access to the users table.
type UserRepo struct {
	db *sql.DB
}

// Create inserts u together with their memberships, all or none.
func (r *UserRepo) Create(ctx context.Context, u *user.User, memberships ...Membership) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	var lastLogin any
	if u.LastLoginAt != nil {
		lastLogin = u.LastLoginAt.UTC()
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO users (id, username, password_hash, role, created_at, last_login_at)
		VALUES (?, ?, ?, ?, ?, ?)`,
		u.ID, u.Username, u.PasswordHash, string(u.Role), u.CreatedAt.UTC(), lastLogin); err != nil {
		return err
	}
	for _, m := range memberships {
		if err := insertMember(ctx, tx, u.ID, m); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// ErrUsersExist is CreateFirst's answer when a human user already
// exists.
var ErrUsersExist = errors.New("storage: a user already exists")

// CreateFirst creates u only if no human user exists yet, as one
// atomic step, so two concurrent bootstraps cannot both create a first
// admin: the insert and its NOT EXISTS check run in one write
// transaction, which takes the database's write lock on both backends
// (SQLite BEGIN IMMEDIATE, the PostgreSQL write advisory lock). Returns
// ErrUsersExist when a user was already there.
func (r *UserRepo) CreateFirst(ctx context.Context, u *user.User) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.ExecContext(ctx, `
		INSERT INTO users (id, username, password_hash, role, created_at, last_login_at)
		SELECT ?, ?, ?, ?, ?, NULL
		WHERE NOT EXISTS (SELECT 1 FROM users WHERE id != ?)`,
		u.ID, u.Username, u.PasswordHash, string(u.Role), u.CreatedAt.UTC(), SystemUserID)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrUsersExist
	}
	return tx.Commit()
}

func (r *UserRepo) GetByID(ctx context.Context, id string) (*user.User, error) {
	return r.queryOne(ctx,
		`SELECT id, username, password_hash, role, created_at, last_login_at
		   FROM users WHERE id = ?`, id)
}

func (r *UserRepo) GetByUsername(ctx context.Context, username string) (*user.User, error) {
	return r.queryOne(ctx,
		`SELECT id, username, password_hash, role, created_at, last_login_at
		   FROM users WHERE username = ?`, username)
}

// Names are the usernames of the given users, by id. Unknown ids, such as
// those of deleted users, are left out.
func (r *UserRepo) Names(ctx context.Context, ids []string) (map[string]string, error) {
	return queryNames(ctx, r.db, `SELECT id, username FROM users WHERE id IN `, ids)
}

// List returns human users — the "system" pseudo-user seeded at
// startup for FK targets is always filtered out so UI listings and
// bootstrap-gate checks don't have to know about the implementation
// detail. If a caller genuinely needs the row, use GetByID(SystemUserID).
func (r *UserRepo) List(ctx context.Context) ([]*user.User, error) {
	rows, err := r.db.QueryContext(ctx,
		`SELECT id, username, password_hash, role, created_at, last_login_at
		   FROM users WHERE id != ? ORDER BY username ASC`, SystemUserID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	out := []*user.User{}
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

// Count returns the number of human users, matching List's filter.
// The bootstrap endpoint uses this to decide whether the admin account
// has been created yet — without the filter the seeded system user
// would make it look already-bootstrapped on a fresh install.
func (r *UserRepo) Count(ctx context.Context) (int, error) {
	var n int
	err := r.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM users WHERE id != ?`, SystemUserID).Scan(&n)
	return n, err
}

func (r *UserRepo) UpdatePasswordHash(ctx context.Context, id, hash string) error {
	res, err := r.db.ExecContext(ctx,
		`UPDATE users SET password_hash = ? WHERE id = ?`, hash, id)
	if err != nil {
		return err
	}
	return expectOneRow(res)
}

func (r *UserRepo) UpdateRole(ctx context.Context, id string, role user.Role) error {
	res, err := r.db.ExecContext(ctx,
		`UPDATE users SET role = ? WHERE id = ?`, string(role), id)
	if err != nil {
		return err
	}
	return expectOneRow(res)
}

func (r *UserRepo) TouchLastLogin(ctx context.Context, id string) error {
	res, err := r.db.ExecContext(ctx,
		`UPDATE users SET last_login_at = ? WHERE id = ?`, time.Now().UTC(), id)
	if err != nil {
		return err
	}
	return expectOneRow(res)
}

func (r *UserRepo) Delete(ctx context.Context, id string) error {
	res, err := r.db.ExecContext(ctx, `DELETE FROM users WHERE id = ?`, id)
	if err != nil {
		return err
	}
	return expectOneRow(res)
}

// DeleteKeepProjectAdmins deletes the user unless that would leave some
// project without an admin — a project where the user holds adminPerm
// (through their role) and no other member does. It returns
// ErrLastProjectAdmin in that case and changes nothing.
//
// project_members.user_id is ON DELETE CASCADE, so deleting a user also
// removes their memberships; without this check a user delete could
// silently strip a project's last admin, which the project member
// guards (SetMemberRoleKeepAdmin / RemoveMemberKeepAdmin) otherwise
// refuse. The check and the delete share one write transaction — which
// holds the write lock on SQLite and PostgreSQL — so a concurrent change
// cannot slip an admin away between them. ErrNotFound when no such user
// exists.
func (r *UserRepo) DeleteKeepProjectAdmins(ctx context.Context, id, adminPerm string) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	// Count the projects the user is the sole admin of: they hold
	// adminPerm there and no other member does.
	orphaned, err := txCount(ctx, tx, `
		SELECT COUNT(*) FROM project_members m
		JOIN role_permissions rp ON rp.role_slug = m.role
		WHERE m.user_id = ? AND rp.perm_slug = ?
		  AND NOT EXISTS (
		    SELECT 1 FROM project_members m2
		    JOIN role_permissions rp2 ON rp2.role_slug = m2.role
		    WHERE m2.project_id = m.project_id AND rp2.perm_slug = ? AND m2.user_id <> ?
		  )`, id, adminPerm, adminPerm, id)
	if err != nil {
		return err
	}
	if orphaned > 0 {
		return ErrLastProjectAdmin
	}

	res, err := tx.ExecContext(ctx, `DELETE FROM users WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if err := expectOneRow(res); err != nil {
		return err
	}
	return tx.Commit()
}

// rowScanner is satisfied by both *sql.Row and *sql.Rows so scanUser can be
// reused across singleton and list queries.
type rowScanner interface {
	Scan(dest ...any) error
}

func scanUser(s rowScanner) (*user.User, error) {
	var (
		u         user.User
		role      string
		lastLogin sql.NullTime
	)
	err := s.Scan(&u.ID, &u.Username, &u.PasswordHash, &role, &u.CreatedAt, &lastLogin)
	if err != nil {
		return nil, err
	}
	u.Role = user.Role(role)
	if lastLogin.Valid {
		t := lastLogin.Time
		u.LastLoginAt = &t
	}
	return &u, nil
}

func (r *UserRepo) queryOne(ctx context.Context, q string, args ...any) (*user.User, error) {
	u, err := scanUser(r.db.QueryRowContext(ctx, q, args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return u, nil
}

func expectOneRow(res sql.Result) error {
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}
