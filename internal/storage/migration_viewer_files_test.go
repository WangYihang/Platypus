package storage

import (
	"context"
	"testing"
)

// viewerFilesMigration is the version of the migration that takes
// files:read from the built-in viewer role (#570).
const viewerFilesMigration = "000084"

// A role that an admin made keeps what it names, also one copied from the
// viewer.
func TestMigrationViewerFiles(t *testing.T) {
	url := rollingURL(t)
	old, err := openURLWith(url, migrationsBefore(t, viewerFilesMigration))
	must(t, err)
	ctx := context.Background()
	for _, stmt := range []string{
		`INSERT INTO roles (slug, name, is_builtin, is_global, is_project, created_at, updated_at)
		 VALUES ('auditor', 'Auditor', 0, 0, 1, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)`,
		`INSERT INTO role_permissions (role_slug, perm_slug)
		 SELECT 'auditor', perm_slug FROM role_permissions WHERE role_slug = 'viewer'`,
	} {
		_, err := old.ExecContext(ctx, stmt)
		must(t, err)
	}
	must(t, old.Close())
	db, err := openURLWith(url, migrationsFS)
	must(t, err)
	t.Cleanup(func() { _ = db.Close() })

	for role, want := range map[string]bool{"viewer": false, "auditor": true, "operator": true, "admin": true} {
		got, err := db.Roles().HasPermission(ctx, role, "files:read")
		must(t, err)
		if got != want {
			t.Errorf("%s files:read = %v, want %v", role, got, want)
		}
	}
	if ok, err := db.Roles().HasPermission(ctx, "viewer", "hosts:read"); err != nil || !ok {
		t.Errorf("viewer hosts:read = %v, %v", ok, err)
	}
}
