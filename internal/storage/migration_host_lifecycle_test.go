package storage

import (
	"context"
	"io/fs"
	"path/filepath"
	"slices"
	"testing"
	"testing/fstest"
)

// hostLifecycleMigration is the version of the migration that adds
// hosts:manage and hosts:upgrade (#441).
const hostLifecycleMigration = "000051"

// TestMigrationHostLifecycle_KeepsAdminGate: the new permissions go to
// exactly the roles that passed the old "project admin" gate, the
// roles holding every permission of the builtin admin role; a custom
// role missing one of them gets neither.
func TestMigrationHostLifecycle_KeepsAdminGate(t *testing.T) {
	older := fstest.MapFS{}
	err := fs.WalkDir(migrationsFS, "migrations", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		if base := filepath.Base(p); len(base) >= 6 && base[:6] >= hostLifecycleMigration {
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
		        ('almost', 'Almost', 0, 0, 1, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)`,
		`INSERT INTO role_permissions (role_slug, perm_slug)
		 SELECT 'owner', perm_slug FROM role_permissions WHERE role_slug = 'admin'`,
		`INSERT INTO role_permissions (role_slug, perm_slug)
		 SELECT 'almost', perm_slug FROM role_permissions WHERE role_slug = 'admin' AND perm_slug <> 'admin:settings'`,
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

	want := map[string]bool{"admin": true, "owner": true, "almost": false, "operator": false, "viewer": false}
	for role, granted := range want {
		for _, perm := range []string{"hosts:manage", "hosts:upgrade"} {
			ok, err := db.Roles().HasPermission(ctx, role, perm)
			if err != nil {
				t.Fatal(err)
			}
			if ok != granted {
				t.Errorf("%s %s = %v, want %v", role, perm, ok, granted)
			}
		}
	}
	// The builtin admin still holds every permission owner holds, and
	// the other way round: the admin gate's superset rule is unchanged.
	// tunnels:open is the exception, for the builtin roles only (#491).
	admin, _ := db.Roles().Get(ctx, "admin")
	admin.Permissions = slices.DeleteFunc(admin.Permissions, func(p string) bool { return p == "tunnels:open" })
	owner, _ := db.Roles().Get(ctx, "owner")
	slices.Sort(admin.Permissions)
	slices.Sort(owner.Permissions)
	if !slices.Equal(admin.Permissions, owner.Permissions) {
		t.Errorf("admin %v, owner %v", admin.Permissions, owner.Permissions)
	}
}
