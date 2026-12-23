package storage

import (
	"path"
	"strings"
	"testing"
	"testing/fstest"
)

// tunnels:open goes to every role that holds all of admin's permissions, as
// each new one of admin does: some pages ask for all of them.
func TestMigrationTunnels_Roles(t *testing.T) {
	older := release(t, nil).(fstest.MapFS)
	var own string
	for p := range older {
		if strings.HasSuffix(p, "_tunnels.sql") {
			own = path.Base(p)
		}
	}
	for p := range older {
		if path.Base(p) >= own {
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
			('boss', 'Boss', 0, 1, 1, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP),
			('almost-boss', 'Almost boss', 0, 1, 1, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP),
			('ops', 'Ops', 0, 0, 1, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)`,
		`INSERT INTO role_permissions (role_slug, perm_slug) SELECT 'boss', perm_slug FROM role_permissions WHERE role_slug = 'admin'`,
		`INSERT INTO role_permissions (role_slug, perm_slug) SELECT 'almost-boss', perm_slug FROM role_permissions WHERE role_slug = 'admin' AND perm_slug <> 'admin:roles'`,
		`INSERT INTO role_permissions (role_slug, perm_slug) SELECT 'ops', perm_slug FROM role_permissions WHERE role_slug = 'operator'`,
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
	for role, want := range map[string]bool{"admin": true, "operator": true, "viewer": false, "boss": true, "almost-boss": false, "ops": false} {
		if got, err := db.Roles().HasPermission(t.Context(), role, "tunnels:open"); err != nil || got != want {
			t.Errorf("%s has it: %v, %v; want %v", role, got, err, want)
		}
	}
}
