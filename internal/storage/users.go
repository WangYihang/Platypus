package storage

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/user"
)

// Users returns a UserRepo bound to this DB. The repo is a thin method
// receiver — no state of its own — so callers can instantiate it inline.
func (db *DB) Users() *UserRepo {
	return &UserRepo{db: db.Pool}
}

// UserRepo encapsulates row-level access to the users table.
type UserRepo struct {
	db *Pool
}

// Create inserts u together with their memberships, all or none.
func (r *UserRepo) Create(ctx context.Context, u *user.User, memberships ...Membership) error {
	return r.CreateIf(ctx, u, nil, memberships...)
}

// RoleCheck may refuse a role that a user is about to have on the server, or
// has while it changes. It sees the role in the transaction of the change.
type RoleCheck func(*Role) error

func (check RoleCheck) of(ctx context.Context, tx *sql.Tx, slug string) error {
	if check == nil {
		return nil
	}
	role, err := roleInTx(ctx, tx, slug)
	if err != nil {
		return err
	}
	return check(role)
}

// CreateIf is Create for a role that check allows.
func (r *UserRepo) CreateIf(ctx context.Context, u *user.User, check RoleCheck, memberships ...Membership) error {
	tx, err := checkedTx(ctx, r.db)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := createUser(ctx, tx, u, check, memberships); err != nil {
		return err
	}
	return tx.Commit()
}

// ErrUsernameTaken refuses a new user with the name of another one, also when
// it differs in upper and lower case: people would take one for the other.
var ErrUsernameTaken = errors.New("storage: the user name is taken")

// onlyOneInAnyCase runs after the insert, which holds the write lock: of two
// such names at the same time, the second sees the first. The databases fold
// letters beyond ASCII differently, so it is done here.
func onlyOneInAnyCase(ctx context.Context, tx *sql.Tx, u *user.User) error {
	rows, err := tx.QueryContext(ctx, `SELECT username FROM users WHERE id != ?`, u.ID)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return err
		}
		if strings.EqualFold(name, u.Username) {
			return ErrUsernameTaken
		}
	}
	return rows.Err()
}

func createUser(ctx context.Context, tx *sql.Tx, u *user.User, check RoleCheck, memberships []Membership) error {
	var lastLogin any
	if u.LastLoginAt != nil {
		lastLogin = u.LastLoginAt.UTC()
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO users (id, username, password_hash, role, created_at, last_login_at)
		VALUES (?, ?, ?, ?, ?, ?)`,
		u.ID, u.Username, u.PasswordHash, string(u.Role), u.CreatedAt.UTC(), lastLogin); IsUniqueViolation(err) {
		return ErrUsernameTaken
	} else if err != nil {
		return err
	}
	if err := onlyOneInAnyCase(ctx, tx, u); err != nil {
		return err
	}
	for _, m := range memberships {
		if err := insertMember(ctx, tx, u.ID, m); err != nil {
			return err
		}
	}
	return check.of(ctx, tx, string(u.Role))
}

// ErrUsersExist is CreateFirst's answer when a human user already
// exists.
var ErrUsersExist = errors.New("storage: a user already exists")

// CreateFirst creates u if no human user exists, else it returns
// ErrUsersExist. Check and insert are one write transaction, which takes the
// write lock on both backends, so two at once cannot both create a first
// admin.
func (r *UserRepo) CreateFirst(ctx context.Context, u *user.User) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.ExecContext(ctx, `
		INSERT INTO users (id, username, password_hash, role, created_at, last_login_at)
		SELECT ?, ?, ?, ?, ?, NULL
		WHERE NOT EXISTS (SELECT 1 FROM users WHERE id != ? AND `+living+`)`,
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
		   FROM users WHERE id = ? AND `+living, id)
}

func (r *UserRepo) GetByUsername(ctx context.Context, username string) (*user.User, error) {
	return r.queryOne(ctx,
		`SELECT id, username, password_hash, role, created_at, last_login_at
		   FROM users WHERE username = ? AND `+living, username)
}

// Names are the usernames of the given users, by id; those of deleted people
// have their mark. Unknown ids are left out.
func (r *UserRepo) Names(ctx context.Context, ids []string) (map[string]string, error) {
	return queryNames(ctx, r.db, `SELECT id, username FROM users WHERE id IN `, ids)
}

// InvitedBy is who made the link with which a user joined, by the id of the
// user. Those who joined in another way are left out.
func (r *UserRepo) InvitedBy(ctx context.Context) (map[string]string, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT id, invited_by FROM users WHERE invited_by != '' AND `+living)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := map[string]string{}
	for rows.Next() {
		var id, by string
		if err := rows.Scan(&id, &by); err != nil {
			return nil, err
		}
		out[id] = by
	}
	return out, rows.Err()
}

// List returns human users who were not deleted — the "system" pseudo-user seeded at
// startup for FK targets is always filtered out so UI listings and
// bootstrap-gate checks don't have to know about the implementation
// detail. If a caller genuinely needs the row, use GetByID(SystemUserID).
func (r *UserRepo) List(ctx context.Context) ([]*user.User, error) {
	rows, err := r.db.QueryContext(ctx,
		`SELECT id, username, password_hash, role, created_at, last_login_at
		   FROM users WHERE id != ? AND `+living+` ORDER BY username ASC`, SystemUserID)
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
		`SELECT COUNT(*) FROM users WHERE id != ? AND `+living, SystemUserID).Scan(&n)
	return n, err
}

func (r *UserRepo) UpdatePasswordHash(ctx context.Context, id, hash string) error {
	_, err := r.ResetPassword(ctx, PasswordReset{UserID: id, Hash: hash}, nil)
	return err
}

// ErrPasswordChanged says that the user has another password by now.
var ErrPasswordChanged = errors.New("storage: the password has changed")

// ReplacePasswordHash is UpdatePasswordHash while the user still has the old
// one, or ErrPasswordChanged.
func (r *UserRepo) ReplacePasswordHash(ctx context.Context, id, old, hash string) error {
	tx, err := checkedTx(ctx, r.db)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	n, err := execCount(ctx, tx, `UPDATE users SET password_hash = ? WHERE id = ? AND password_hash = ?`, hash, id, old)
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrPasswordChanged
	}
	if err := endPasswordLink(ctx, tx, id); err != nil {
		return err
	}
	return tx.Commit()
}

// PasswordReset is a new password that the user did not set with the old one.
type PasswordReset struct {
	UserID, Hash string
	// RemovePasskeys ends the sessions of the user too, or one of them could add
	// a passkey right after. By and Reason are what they get.
	RemovePasskeys bool
	By, Reason     string
	At             time.Time
}

// ResetDone is what a PasswordReset with RemovePasskeys took away.
type ResetDone struct{ Passkeys, Sessions int }

// ResetPassword does r, or nothing, for a user whose role check allows.
func (r *UserRepo) ResetPassword(ctx context.Context, p PasswordReset, check RoleCheck) (ResetDone, error) {
	tx, err := checkedTx(ctx, r.db)
	if err != nil {
		return ResetDone{}, err
	}
	defer func() { _ = tx.Rollback() }()
	done, err := resetPassword(ctx, tx, p, check)
	if err != nil {
		return ResetDone{}, err
	}
	return done, tx.Commit()
}

func resetPassword(ctx context.Context, tx *sql.Tx, p PasswordReset, check RoleCheck) (done ResetDone, err error) {
	if err := setPassword(ctx, tx, p.UserID, p.Hash, check); err != nil || !p.RemovePasskeys {
		return done, err
	}
	// The sessions first: this waits for one that adds a passkey just now.
	if done.Sessions, err = endSessionsOf(ctx, tx, p.UserID, p.By, p.Reason, p.At); err != nil {
		return done, err
	}
	n, err := deletePasskeys(ctx, tx, p.UserID)
	done.Passkeys = int(n)
	return done, err
}

func setPassword(ctx context.Context, tx *sql.Tx, id, hash string, check RoleCheck) error {
	if err := check.ofUser(ctx, tx, id); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE users SET password_hash = ? WHERE id = ?`, hash, id); err != nil {
		return err
	}
	return endPasswordLink(ctx, tx, id)
}

// endPasswordLink goes with each new password: an open link would set another.
func endPasswordLink(ctx context.Context, tx *sql.Tx, id string) error {
	_, err := tx.ExecContext(ctx, `DELETE FROM account_links WHERE user_id = ?`, id)
	return err
}

// ofUser is of for the role that the user has.
func (check RoleCheck) ofUser(ctx context.Context, tx *sql.Tx, id string) error {
	var role string
	err := tx.QueryRowContext(ctx, `SELECT role FROM users WHERE id = ? AND `+living, id).Scan(&role)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	return check.of(ctx, tx, role)
}

// UpdateRole gives the user another role on the server, unless that
// demotes the last global admin (ErrLastGlobalAdmin). check sees the role that
// the user had and the new one.
func (r *UserRepo) UpdateRole(ctx context.Context, id string, role user.Role, check RoleCheck) error {
	tx, err := checkedTx(ctx, r.db)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if role != user.RoleAdmin {
		if err := keepGlobalAdmin(ctx, tx, id); err != nil {
			return err
		}
	}
	if err := check.ofUser(ctx, tx, id); err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, `UPDATE users SET role = ? WHERE id = ?`, string(role), id)
	if err != nil {
		return err
	}
	if err := expectOneRow(res); err != nil {
		return err
	}
	if err := check.of(ctx, tx, string(role)); err != nil {
		return err
	}
	if err := endDisplays(ctx, tx); err != nil {
		return err
	}
	return tx.Commit()
}

func (r *UserRepo) TouchLastLogin(ctx context.Context, id string, at time.Time) error {
	res, err := r.db.ExecContext(ctx,
		`UPDATE users SET last_login_at = ? WHERE id = ? AND `+living, at.UTC(), id)
	if err != nil {
		return err
	}
	return expectOneRow(res)
}

// Delete is DeleteKeepAdmins without its checks, for tests.
func (r *UserRepo) Delete(ctx context.Context, id string) error {
	tx, err := checkedTx(ctx, r.db)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := deletePerson(ctx, tx, id); err != nil {
		return err
	}
	return tx.Commit()
}

// DeleteKeepAdmins deletes the user (deletePerson), or returns ErrLastGlobalAdmin for the
// server's last global admin, and ErrLastProjectAdmin when some project would
// have nobody left with adminPerm: the memberships go with the user. check may
// refuse the role of the user. All is one write transaction, so that no other
// change comes between. ErrNotFound when there is no such user.
func (r *UserRepo) DeleteKeepAdmins(ctx context.Context, id, adminPerm string, check RoleCheck) error {
	tx, err := checkedTx(ctx, r.db)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if err := keepGlobalAdmin(ctx, tx, id); err != nil {
		return err
	}
	// Count the projects the user is the sole admin of: they hold
	// adminPerm there and no other member does.
	orphaned, err := txCount(ctx, tx, `
		SELECT COUNT(*) FROM project_members m
		JOIN role_permissions rp ON rp.role_slug = m.role
		WHERE m.user_id = ? AND rp.perm_slug = ? AND m.ends_at = 0 AND m.host_tags = ''
		  AND NOT EXISTS (
		    SELECT 1 FROM project_members m2
		    JOIN role_permissions rp2 ON rp2.role_slug = m2.role
		    WHERE m2.project_id = m.project_id AND rp2.perm_slug = ? AND m2.user_id <> ? AND m2.ends_at = 0 AND m2.host_tags = ''
		  )`, id, adminPerm, adminPerm, id)
	if err != nil {
		return err
	}
	if orphaned > 0 {
		return ErrLastProjectAdmin
	}
	if err := check.ofUser(ctx, tx, id); err != nil {
		return err
	}

	if err := deletePerson(ctx, tx, id); err != nil {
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
