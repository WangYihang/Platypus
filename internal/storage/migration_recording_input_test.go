package storage

import (
	"path"
	"testing"
	"testing/fstest"
)

// An upgrade gives recordings:read-input to the builtin role admin only.
func TestMigrationRecordingInput_Roles(t *testing.T) {
	older := release(t, nil).(fstest.MapFS)
	for p := range older {
		if path.Base(p) >= "000126" {
			delete(older, p)
		}
	}
	url := rollingURL(t)
	old, err := openURLWith(url, older)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`INSERT INTO roles (slug, name, is_builtin, is_global, is_project, created_at, updated_at) VALUES
			('boss', 'Boss', 0, 1, 1, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)`,
		`INSERT INTO role_permissions (role_slug, perm_slug) SELECT 'boss', perm_slug FROM role_permissions WHERE role_slug = 'admin'`,
	} {
		if _, err := old.ExecContext(t.Context(), q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	if err := old.Close(); err != nil {
		t.Fatal(err)
	}
	db, err := openURLWith(url, migrationsFS)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	for role, want := range map[string]bool{"admin": true, "operator": false, "viewer": false, "boss": false} {
		if got, err := db.Roles().HasPermission(t.Context(), role, "recordings:read-input"); err != nil || got != want {
			t.Errorf("%s has it: %v, %v; want %v", role, got, err, want)
		}
	}
}
