package storage

import (
	"context"
	"io/fs"
	"path/filepath"
	"testing"
	"testing/fstest"
)

// pluginScanMigration is the version of the migration that adds
// plugins:read, plugins:manage and hosts:scan (#441).
const pluginScanMigration = "000056"

// TestMigrationPluginScan_KeepsRoleGates: the plugin permissions go to
// exactly the roles that passed the old "project admin" gate, hosts:scan
// to exactly those that passed the old "project operator" gate (the
// roles holding every permission of the builtin role).
func TestMigrationPluginScan_KeepsRoleGates(t *testing.T) {
	older := fstest.MapFS{}
	err := fs.WalkDir(migrationsFS, "migrations", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		if base := filepath.Base(p); len(base) >= 6 && base[:6] >= pluginScanMigration {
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
		        ('ops', 'Ops', 0, 0, 1, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP),
		        ('almost-ops', 'Almost ops', 0, 0, 1, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP),
		        ('no-inventory', 'No inventory', 0, 0, 1, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)`,
		`INSERT INTO role_permissions (role_slug, perm_slug)
		 SELECT 'owner', perm_slug FROM role_permissions WHERE role_slug = 'admin'`,
		`INSERT INTO role_permissions (role_slug, perm_slug)
		 SELECT 'almost', perm_slug FROM role_permissions WHERE role_slug = 'admin' AND perm_slug <> 'hosts:upgrade'`,
		`INSERT INTO role_permissions (role_slug, perm_slug)
		 SELECT 'ops', perm_slug FROM role_permissions WHERE role_slug = 'operator'`,
		`INSERT INTO role_permissions (role_slug, perm_slug)
		 SELECT 'almost-ops', perm_slug FROM role_permissions WHERE role_slug = 'operator' AND perm_slug <> 'rpc:invoke'`,
		// Admin's permissions without the inventory ones, which the
		// old gates never asked for.
		`INSERT INTO role_permissions (role_slug, perm_slug)
		 SELECT 'no-inventory', perm_slug FROM role_permissions WHERE role_slug = 'admin' AND perm_slug NOT LIKE 'inventory:%'`,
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

	adminGate := map[string]bool{"admin": true, "owner": true, "almost": false, "ops": false, "operator": false, "viewer": false, "no-inventory": true}
	operatorGate := map[string]bool{"admin": true, "owner": true, "almost": true, "ops": true, "operator": true, "almost-ops": false, "viewer": false, "no-inventory": true}
	for perm, want := range map[string]map[string]bool{
		"plugins:read": adminGate, "plugins:manage": adminGate, "hosts:scan": operatorGate,
	} {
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
