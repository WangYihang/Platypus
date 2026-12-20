package storage

import (
	"context"
	"io/fs"
	"path/filepath"
	"testing"
	"testing/fstest"
)

// projectAdminMigration is the version of the migration that adds
// projects:secrets and schedules' disabled_reason (#441).
const projectAdminMigration = "000059"

// TestMigrationProjectAdmin_KeepsRoleGate: projects:secrets goes to
// exactly the roles that passed the old "project admin" gate of the
// secret routes (those holding every permission of the builtin admin
// role), and schedules gain an empty disabled_reason.
func TestMigrationProjectAdmin_KeepsRoleGate(t *testing.T) {
	older := fstest.MapFS{}
	err := fs.WalkDir(migrationsFS, "migrations", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		if base := filepath.Base(p); len(base) >= 6 && base[:6] >= projectAdminMigration {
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
		 SELECT 'almost', perm_slug FROM role_permissions WHERE role_slug = 'admin' AND perm_slug <> 'projects:settings'`,
		`INSERT INTO users (id, username, password_hash, role, created_at) VALUES ('u', 'u', 'x', 'viewer', CURRENT_TIMESTAMP)`,
		`INSERT INTO projects (id, name, slug, created_at, created_by) VALUES ('p', 'P', 'p', CURRENT_TIMESTAMP, 'u')`,
		`INSERT INTO resumable_job_schedules (id, project_id, agent_id, plugin_id, method, request_json, pause_ms, every, enabled, next_run_at, last_run_at, created_by, created_at)
		 VALUES ('s1', 'p', 'a', 'pl', 'm', '{}', 0, 'daily', 1, 0, 0, 'u', 0)`,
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

	for role, granted := range map[string]bool{"admin": true, "owner": true, "almost": false, "operator": false, "viewer": false} {
		ok, err := db.Roles().HasPermission(ctx, role, "projects:secrets")
		if err != nil {
			t.Fatal(err)
		}
		if ok != granted {
			t.Errorf("%s projects:secrets = %v, want %v", role, ok, granted)
		}
	}
	sc, err := db.ResumableJobs().GetSchedule(ctx, "s1")
	if err != nil {
		t.Fatal(err)
	}
	if !sc.Enabled || sc.DisabledReason != "" {
		t.Fatalf("schedule = %+v", sc)
	}
}
