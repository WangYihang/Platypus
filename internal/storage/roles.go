package storage

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"
	"time"
)

// Role names a permission set. The slug is the wire identifier (kept
// in users.role / project_members.role); name + description are
// human-facing. Permissions is populated by Get; List
// leaves it nil for cheapness.
type Role struct {
	Slug        string
	Name        string
	Description string
	IsBuiltin   bool
	IsGlobal    bool
	IsProject   bool
	CreatedAt   time.Time
	UpdatedAt   time.Time
	// HostUser is the user of the hosts that people with the role work as;
	// empty for the agent's own.
	HostUser    string
	Permissions []string
}

// HostUserPermissions are those that work with the rights of the agent on a
// host, so a role with a HostUser gives them in another way.
var HostUserPermissions = []string{"files:delete", "files:read", "files:write", "hosts:exec", "plugins:manage", "rpc:invoke"}

// permissionTable is where the permission of a role is stored: migration
// 000137 says why there are two.
func permissionTable(hostUser, perm string) string {
	if hostUser != "" && slices.Contains(HostUserPermissions, perm) {
		return "role_host_user_permissions"
	}
	return "role_permissions"
}

// RoleFilter narrows List by slot affinity. Both fields nil = no
// filter (all roles). Pass &true for IsGlobal to ask "give me roles
// that can be assigned to users.role".
type RoleFilter struct {
	IsGlobal  *bool
	IsProject *bool
}

func (db *DB) Roles() *RoleRepo { return &RoleRepo{db: db.Pool} }

type RoleRepo struct {
	db *Pool
}

const (
	selectRole = `
	SELECT slug, name, description, is_builtin, is_global, is_project, created_at, updated_at, host_user
	  FROM roles`
	selectRolePermissions = `
	SELECT perm_slug FROM (
	  SELECT role_slug, perm_slug FROM role_permissions
	  UNION SELECT role_slug, perm_slug FROM role_host_user_permissions) AS held
	 WHERE role_slug = ? ORDER BY perm_slug`
)

// List returns roles matching the filter, ordered by slug. Permissions
// are NOT populated — callers that need them call Get on the rows
// they care about. Avoids the N+1 flatten-then-group cost when an
// admin UI just wants the role list.
func (r *RoleRepo) List(ctx context.Context, f RoleFilter) ([]*Role, error) {
	q := selectRole
	var args []any
	var clauses []string
	if f.IsGlobal != nil {
		clauses = append(clauses, "is_global = ?")
		args = append(args, boolToInt(*f.IsGlobal))
	}
	if f.IsProject != nil {
		clauses = append(clauses, "is_project = ?")
		args = append(args, boolToInt(*f.IsProject))
	}
	if len(clauses) > 0 {
		// Not interpolation: every element of clauses is a literal
		// fragment ending in a `?`, and the values ride along in
		// args for the driver to bind.
		q += " WHERE " + strings.Join(clauses, " AND ") //nolint:gosec // G202: literal fragments, values bound via args
	}
	q += " ORDER BY slug"
	rows, err := r.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []*Role
	for rows.Next() {
		role, err := scanRole(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, role)
	}
	return out, rows.Err()
}

// Get returns a single role with its permissions populated. ErrNotFound
// for missing.
func (r *RoleRepo) Get(ctx context.Context, slug string) (*Role, error) {
	role, err := scanRole(r.db.QueryRowContext(ctx, selectRole+` WHERE slug = ?`, slug))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	perms, err := r.listPermissions(ctx, slug)
	if err != nil {
		return nil, err
	}
	role.Permissions = perms
	return role, nil
}

// HasPermission is the hot-path check the RBAC middleware will use.
// Implemented as a single composite-key lookup against the role's
// primary index.
func (r *RoleRepo) HasPermission(ctx context.Context, roleSlug, permSlug string) (bool, error) {
	return hasPermission(ctx, r.db, roleSlug, permSlug)
}

func hasPermission(ctx context.Context, db queryRower, roleSlug, permSlug string) (bool, error) {
	ok, _, err := permissionAs(ctx, db, roleSlug, permSlug)
	return ok, err
}

// PermissionAs is HasPermission together with the HostUser of the role, both
// from the same moment.
func (r *RoleRepo) PermissionAs(ctx context.Context, roleSlug, permSlug string) (ok bool, hostUser string, err error) {
	return permissionAs(ctx, r.db, roleSlug, permSlug)
}

func permissionAs(ctx context.Context, db queryRower, roleSlug, permSlug string) (ok bool, hostUser string, err error) {
	err = db.QueryRowContext(ctx, `
		SELECT host_user FROM roles
		 WHERE slug = ? AND (
		   EXISTS (SELECT 1 FROM role_permissions WHERE role_slug = roles.slug AND perm_slug = ?)
		   OR EXISTS (SELECT 1 FROM role_host_user_permissions WHERE role_slug = roles.slug AND perm_slug = ?))`,
		roleSlug, permSlug, permSlug,
	).Scan(&hostUser)
	if errors.Is(err, sql.ErrNoRows) {
		return false, "", nil
	}
	return err == nil, hostUser, err
}

// HostUser is that of a role; empty also for one that does not exist.
func (r *RoleRepo) HostUser(ctx context.Context, slug string) (string, error) {
	return roleHostUser(ctx, r.db, slug)
}

func roleHostUser(ctx context.Context, db queryRower, slug string) (string, error) {
	var name string
	err := db.QueryRowContext(ctx, `SELECT host_user FROM roles WHERE slug = ?`, slug).Scan(&name)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return name, err
}

// Create inserts a custom role and the role_permissions rows for its
// initial permission set. Atomic: a partial seed (role row inserted
// but permissions failed to attach) is impossible.
func (r *RoleRepo) Create(ctx context.Context, role *Role, perms []string) error {
	tx, err := checkedTx(ctx, r.db)
	if err != nil {
		return err
	}
	rollback := true
	defer func() {
		if rollback {
			_ = tx.Rollback()
		}
	}()

	if _, err := tx.ExecContext(ctx, `
		INSERT INTO roles (slug, name, description, is_builtin, is_global, is_project, created_at, updated_at, host_user)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		role.Slug, role.Name, nullableString(role.Description),
		boolToInt(role.IsBuiltin), boolToInt(role.IsGlobal), boolToInt(role.IsProject),
		role.CreatedAt.UTC(), role.UpdatedAt.UTC(), role.HostUser,
	); err != nil {
		return err
	}

	for _, p := range perms {
		if err := addPermission(ctx, tx, role, p); err != nil {
			return err
		}
	}

	if err := tx.Commit(); err != nil {
		return err
	}
	rollback = false
	return nil
}

// RoleEdit changes a role with RoleRepo.Edit.
type RoleEdit struct {
	Slug string
	// AdminPerm is the permission by which a project has an admin.
	AdminPerm string
	// Change gets the role as it is now, with its permissions, and edits
	// it. Its error ends the edit.
	Change func(*Role) error
	// Held, if set, may refuse the changed role when somebody has it on the
	// server.
	Held func(before, after *Role) error
	// Allow, if set, may refuse the changed role after that.
	Allow func(before, after *Role) error
	// DryRun does everything and keeps nothing.
	DryRun bool
}

// Edit changes a role and its permissions in one transaction. The trigger
// that protects the admin:* permissions of the admin role works in it too.
//
// It returns ErrNotFound without the role, and ErrLastProjectAdmin when the
// role loses AdminPerm and a project where somebody has the role would be
// left with nobody who holds it.
func (r *RoleRepo) Edit(ctx context.Context, e RoleEdit) error {
	tx, err := checkedTx(ctx, r.db)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	role, err := roleInTx(ctx, tx, e.Slug)
	if err != nil {
		return err
	}
	before := *role
	if err := e.Change(role); err != nil {
		return err
	}
	if !slices.Contains(role.Permissions, e.AdminPerm) {
		if err := keepProjectAdmins(ctx, tx, e.Slug, e.AdminPerm); err != nil {
			return err
		}
	}
	if err := writeRole(ctx, tx, role, before.Permissions); err != nil {
		return err
	}
	if err := e.askHeld(ctx, tx, &before, role); err != nil {
		return err
	}
	if e.Allow != nil {
		if err := e.Allow(&before, role); err != nil {
			return err
		}
	}
	if err := endDisplays(ctx, tx); err != nil {
		return err
	}
	if e.DryRun {
		return nil
	}
	return tx.Commit()
}

// askHeld calls Held if a user has the role.
func (e *RoleEdit) askHeld(ctx context.Context, tx *sql.Tx, before, after *Role) error {
	if e.Held == nil {
		return nil
	}
	var held bool
	err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM users WHERE role = ? AND `+living+`)`, e.Slug).Scan(&held)
	if err != nil || !held {
		return err
	}
	return e.Held(before, after)
}

func roleInTx(ctx context.Context, tx *sql.Tx, slug string) (*Role, error) {
	role, err := scanRole(tx.QueryRowContext(ctx, selectRole+` WHERE slug = ?`, slug))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	role.Permissions, err = queryTxStrings(ctx, tx, selectRolePermissions, slug)
	return role, err
}

// without are the entries of a that b does not have.
func without(a, b []string) []string {
	return slices.DeleteFunc(slices.Clone(a), func(s string) bool { return slices.Contains(b, s) })
}

// writeRole writes the role, which had the permissions before.
func writeRole(ctx context.Context, tx *sql.Tx, role *Role, before []string) error {
	role.UpdatedAt = time.Now().UTC()
	if _, err := tx.ExecContext(ctx, `
		UPDATE roles
		   SET name = ?, description = ?, is_global = ?, is_project = ?, updated_at = ?, host_user = ?
		 WHERE slug = ?`,
		role.Name, nullableString(role.Description),
		boolToInt(role.IsGlobal), boolToInt(role.IsProject),
		role.UpdatedAt, role.HostUser, role.Slug,
	); err != nil {
		return err
	}
	// All of these again: a new HostUser moves them to the other table.
	for _, p := range HostUserPermissions {
		for _, q := range []string{
			`DELETE FROM role_permissions WHERE role_slug = ? AND perm_slug = ?`,
			`DELETE FROM role_host_user_permissions WHERE role_slug = ? AND perm_slug = ?`,
		} {
			if _, err := tx.ExecContext(ctx, q, role.Slug, p); err != nil {
				return err
			}
		}
	}
	before = without(before, HostUserPermissions)
	for _, p := range without(before, role.Permissions) {
		if _, err := tx.ExecContext(ctx, `DELETE FROM role_permissions WHERE role_slug = ? AND perm_slug = ?`, role.Slug, p); err != nil {
			return err
		}
	}
	for _, p := range without(role.Permissions, before) {
		if err := addPermission(ctx, tx, role, p); err != nil {
			return err
		}
	}
	return nil
}

func addPermission(ctx context.Context, tx *sql.Tx, role *Role, perm string) error {
	_, err := tx.ExecContext(ctx,
		`INSERT INTO `+permissionTable(role.HostUser, perm)+` (role_slug, perm_slug) VALUES (?, ?)`, //nolint:gosec // G202: one of two literals
		role.Slug, perm)
	return err
}

// Delete removes a role. Refuses on builtin (ErrRoleBuiltin) or when
// any user / project_member still references it (ErrRoleInUse). The
// in-use check is read-then-delete in a single tx so a concurrent
// user.role assignment can't slip in between.
func (r *RoleRepo) Delete(ctx context.Context, slug string) error {
	role, err := r.Get(ctx, slug)
	if err != nil {
		return err
	}
	if role.IsBuiltin {
		return ErrRoleBuiltin
	}

	tx, err := checkedTx(ctx, r.db)
	if err != nil {
		return err
	}
	rollback := true
	defer func() {
		if rollback {
			_ = tx.Rollback()
		}
	}()

	// Also members whose access has ended, while the row refers to the role.
	var inUse int
	if err := tx.QueryRowContext(ctx, `
		SELECT
		  (SELECT COUNT(*) FROM users WHERE role = ?) +
		  (SELECT COUNT(*) FROM project_members WHERE role = ?)`,
		slug, slug,
	).Scan(&inUse); err != nil {
		return err
	}
	if inUse > 0 {
		return ErrRoleInUse
	}

	if _, err := tx.ExecContext(ctx, `DELETE FROM roles WHERE slug = ?`, slug); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	rollback = false
	return nil
}

func (r *RoleRepo) listPermissions(ctx context.Context, roleSlug string) ([]string, error) {
	rows, err := r.db.QueryContext(ctx, selectRolePermissions, roleSlug)
	if err != nil {
		return nil, err
	}
	return scanStrings(rows)
}

func scanRole(s rowScanner) (*Role, error) {
	var (
		role                           Role
		desc                           sql.NullString
		isBuiltin, isGlobal, isProject int
	)
	err := s.Scan(
		&role.Slug, &role.Name, &desc,
		&isBuiltin, &isGlobal, &isProject,
		&role.CreatedAt, &role.UpdatedAt, &role.HostUser,
	)
	if err != nil {
		return nil, err
	}
	role.Description = desc.String
	role.IsBuiltin = isBuiltin == 1
	role.IsGlobal = isGlobal == 1
	role.IsProject = isProject == 1
	return &role, nil
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
