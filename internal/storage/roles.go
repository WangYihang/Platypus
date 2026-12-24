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
	Permissions []string
}

// RoleFilter narrows List by slot affinity. Both fields nil = no
// filter (all roles). Pass &true for IsGlobal to ask "give me roles
// that can be assigned to users.role".
type RoleFilter struct {
	IsGlobal  *bool
	IsProject *bool
}

func (db *DB) Roles() *RoleRepo { return &RoleRepo{db: db.DB} }

type RoleRepo struct {
	db *sql.DB
}

const (
	selectRole = `
	SELECT slug, name, description, is_builtin, is_global, is_project, created_at, updated_at
	  FROM roles`
	selectRolePermissions = `SELECT perm_slug FROM role_permissions WHERE role_slug = ? ORDER BY perm_slug`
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
	var one int
	err := db.QueryRowContext(ctx, `
		SELECT 1 FROM role_permissions
		 WHERE role_slug = ? AND perm_slug = ? LIMIT 1`,
		roleSlug, permSlug,
	).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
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
		INSERT INTO roles (slug, name, description, is_builtin, is_global, is_project, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		role.Slug, role.Name, nullableString(role.Description),
		boolToInt(role.IsBuiltin), boolToInt(role.IsGlobal), boolToInt(role.IsProject),
		role.CreatedAt.UTC(), role.UpdatedAt.UTC(),
	); err != nil {
		return err
	}

	for _, p := range perms {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO role_permissions (role_slug, perm_slug) VALUES (?, ?)`,
			role.Slug, p,
		); err != nil {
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
	err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM users WHERE role = ?)`, e.Slug).Scan(&held)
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
		   SET name = ?, description = ?, is_global = ?, is_project = ?, updated_at = ?
		 WHERE slug = ?`,
		role.Name, nullableString(role.Description),
		boolToInt(role.IsGlobal), boolToInt(role.IsProject),
		role.UpdatedAt, role.Slug,
	); err != nil {
		return err
	}
	for _, p := range without(before, role.Permissions) {
		if _, err := tx.ExecContext(ctx, `DELETE FROM role_permissions WHERE role_slug = ? AND perm_slug = ?`, role.Slug, p); err != nil {
			return err
		}
	}
	for _, p := range without(role.Permissions, before) {
		if _, err := tx.ExecContext(ctx, `INSERT INTO role_permissions (role_slug, perm_slug) VALUES (?, ?)`, role.Slug, p); err != nil {
			return err
		}
	}
	return nil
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
		&role.CreatedAt, &role.UpdatedAt,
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
