package storage

import (
	"context"
	"io/fs"
	"path/filepath"
	"slices"
	"testing"
	"testing/fstest"
)

// inventoryAccessMigration is the version of the migration that adds
// the inventory:* permissions (#460).
const inventoryAccessMigration = "000052"

// migrationsBefore returns the embedded migrations older than version.
func migrationsBefore(t *testing.T, version string) fstest.MapFS {
	t.Helper()
	out := fstest.MapFS{}
	err := fs.WalkDir(migrationsFS, "migrations", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		if base := filepath.Base(p); len(base) >= 6 && base[:6] >= version {
			return nil
		}
		b, err := fs.ReadFile(migrationsFS, p)
		if err != nil {
			return err
		}
		out[p] = &fstest.MapFile{Data: b}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func rolePerms(t *testing.T, db *DB, role string) []string {
	t.Helper()
	rows, err := db.Query(`SELECT perm_slug FROM role_permissions WHERE role_slug = ? ORDER BY perm_slug`, role)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			t.Fatal(err)
		}
		out = append(out, p)
	}
	return out
}

// TestMigrationInventoryAccess_MapsExistingRoles: custom roles created
// before the migration keep what the old route gates gave them — every
// role with hosts:read reads the (masked) inventory, a role with
// hosts:exec also reads values and history and refreshes, a role with
// projects:settings sets the policy.
func TestMigrationInventoryAccess_MapsExistingRoles(t *testing.T) {
	path := filepath.Join(t.TempDir(), "upgrade.db")
	old, err := openWith(path, migrationsBefore(t, inventoryAccessMigration))
	if err != nil {
		t.Fatalf("open pre-migration database: %v", err)
	}
	ctx := context.Background()
	for _, stmt := range []string{
		`INSERT INTO roles (slug, name, is_builtin, is_global, is_project, created_at, updated_at)
		 VALUES ('auditor', 'Auditor', 0, 0, 1, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP),
		        ('deployer', 'Deployer', 0, 0, 1, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP),
		        ('owner', 'Owner', 0, 0, 1, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)`,
		`INSERT INTO role_permissions (role_slug, perm_slug) VALUES
		 ('auditor', 'hosts:read'),
		 ('deployer', 'hosts:read'), ('deployer', 'hosts:exec'),
		 ('owner', 'projects:settings')`,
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

	want := map[string][]string{
		"auditor":  {"hosts:read", "inventory:read"},
		"deployer": {"hosts:exec", "hosts:read", "inventory:history", "inventory:read", "inventory:refresh", "inventory:secrets"},
		"owner":    {"inventory:policy", "projects:settings"},
	}
	for role, perms := range want {
		if got := rolePerms(t, db, role); !slices.Equal(got, perms) {
			t.Errorf("%s: got %v, want %v", role, got, perms)
		}
	}
}
