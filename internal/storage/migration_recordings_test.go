package storage

import (
	"context"
	"io/fs"
	"path/filepath"
	"testing"
	"testing/fstest"
)

// recordingPermsMigration is the version of the migration that adds
// recordings:read and recordings:manage (#441).
const recordingPermsMigration = "000060"

// TestMigrationRecordingPermissions_KeepsRoleGates: recordings:read
// goes to exactly the roles that passed the old "project viewer" gate
// of the recording reads, recordings:manage to exactly those that
// passed the old "project operator" gate of rename and delete (the
// roles holding every permission of the builtin role).
func TestMigrationRecordingPermissions_KeepsRoleGates(t *testing.T) {
	older := fstest.MapFS{}
	err := fs.WalkDir(migrationsFS, "migrations", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		if base := filepath.Base(p); len(base) >= 6 && base[:6] >= recordingPermsMigration {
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
		 VALUES ('ops', 'Ops', 0, 0, 1, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP),
		        ('almost-ops', 'Almost ops', 0, 0, 1, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP),
		        ('reader', 'Reader', 0, 0, 1, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP),
		        ('almost-reader', 'Almost reader', 0, 0, 1, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)`,
		`INSERT INTO role_permissions (role_slug, perm_slug)
		 SELECT 'ops', perm_slug FROM role_permissions WHERE role_slug = 'operator'`,
		`INSERT INTO role_permissions (role_slug, perm_slug)
		 SELECT 'almost-ops', perm_slug FROM role_permissions WHERE role_slug = 'operator' AND perm_slug <> 'hosts:exec'`,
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

	viewerGate := map[string]bool{"admin": true, "operator": true, "viewer": true, "ops": true, "almost-ops": true, "reader": true, "almost-reader": false}
	operatorGate := map[string]bool{"admin": true, "operator": true, "viewer": false, "ops": true, "almost-ops": false, "reader": false, "almost-reader": false}
	for perm, want := range map[string]map[string]bool{"recordings:read": viewerGate, "recordings:manage": operatorGate} {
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
