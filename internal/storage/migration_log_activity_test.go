package storage

import (
	"context"
	"io/fs"
	"path/filepath"
	"testing"
	"testing/fstest"
)

// logActivityMigration is the version of the migration that adds
// hosts:logs and grants activity:export (#441).
const logActivityMigration = "000058"

// TestMigrationLogActivity_KeepsRoleGates: hosts:logs goes to exactly
// the roles that passed the old "project admin" gate of the host log
// route, activity:export to exactly those that passed the old "project
// viewer" gate of the activity export (the roles holding every
// permission of the builtin role).
func TestMigrationLogActivity_KeepsRoleGates(t *testing.T) {
	older := fstest.MapFS{}
	err := fs.WalkDir(migrationsFS, "migrations", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		if base := filepath.Base(p); len(base) >= 6 && base[:6] >= logActivityMigration {
			return nil
		}
		b, err := fs.ReadFile(migrationsFS, p)
		if err != nil {
			return err
		}
		older[p] = &fstest.MapFile{Data: b}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "upgrade.db")
	old, err := openWith(path, older)
	if err != nil {
		t.Fatalf("open pre-migration database: %v", err)
	}
	ctx := context.Background()
	for _, stmt := range []string{
		`INSERT INTO roles (slug, name, is_builtin, is_global, is_project, created_at, updated_at)
		 VALUES ('owner', 'Owner', 0, 0, 1, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP),
		        ('almost', 'Almost', 0, 0, 1, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP),
		        ('reader', 'Reader', 0, 0, 1, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP),
		        ('almost-reader', 'Almost reader', 0, 0, 1, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)`,
		`INSERT INTO role_permissions (role_slug, perm_slug)
		 SELECT 'owner', perm_slug FROM role_permissions WHERE role_slug = 'admin'`,
		`INSERT INTO role_permissions (role_slug, perm_slug)
		 SELECT 'almost', perm_slug FROM role_permissions WHERE role_slug = 'admin' AND perm_slug <> 'plugins:manage'`,
		`INSERT INTO role_permissions (role_slug, perm_slug)
		 SELECT 'reader', perm_slug FROM role_permissions WHERE role_slug = 'viewer'`,
		`INSERT INTO role_permissions (role_slug, perm_slug)
		 SELECT 'almost-reader', perm_slug FROM role_permissions WHERE role_slug = 'viewer' AND perm_slug <> 'files:read'`,
	} {
		if _, err := old.ExecContext(ctx, stmt); err != nil {
			t.Fatalf("seed: %v", err)
		}
	}
	if err := old.Close(); err != nil {
		t.Fatal(err)
	}
	db, err := openWith(path, migrationsFS)
	if err != nil {
		t.Fatalf("open migrated database: %v", err)
	}
	defer func() { _ = db.Close() }()

	adminGate := map[string]bool{"admin": true, "owner": true, "almost": false, "operator": false, "viewer": false, "reader": false}
	viewerGate := map[string]bool{"admin": true, "owner": true, "almost": true, "operator": true, "viewer": true, "reader": true, "almost-reader": false}
	for perm, want := range map[string]map[string]bool{"hosts:logs": adminGate, "activity:export": viewerGate} {
		for role, granted := range want {
			ok, err := db.Roles().HasPermission(ctx, role, perm)
			if err != nil {
				t.Fatal(err)
			}
			if ok != granted {
				t.Errorf("%s %s = %v, want %v", role, perm, ok, granted)
			}
		}
	}
}
