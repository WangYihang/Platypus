package storage

import (
	"context"
	"io/fs"
	"path/filepath"
	"testing"
	"testing/fstest"
	"time"
)

// enrollmentPKIMigration is the version of the migration that adds
// hosts:enroll, projects:pki and auth_tokens.scopes_enforced (#441).
const enrollmentPKIMigration = "000061"

// TestMigrationEnrollmentPKI_KeepsRoleGateAndTokens: hosts:enroll and
// projects:pki go to exactly the roles that passed the old "project
// admin" gate (every permission of the builtin admin role), and a
// personal access token issued before the migration keeps
// scopes_enforced = 0, the behaviour it was issued under.
func TestMigrationEnrollmentPKI_KeepsRoleGateAndTokens(t *testing.T) {
	older := fstest.MapFS{}
	err := fs.WalkDir(migrationsFS, "migrations", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		if base := filepath.Base(p); len(base) >= 6 && base[:6] >= enrollmentPKIMigration {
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
	now := time.Now().UTC()
	for _, stmt := range []string{
		`INSERT INTO roles (slug, name, is_builtin, is_global, is_project, created_at, updated_at)
		 VALUES ('boss', 'Boss', 0, 1, 1, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP),
		        ('almost-boss', 'Almost boss', 0, 1, 1, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)`,
		`INSERT INTO role_permissions (role_slug, perm_slug)
		 SELECT 'boss', perm_slug FROM role_permissions WHERE role_slug = 'admin'`,
		`INSERT INTO role_permissions (role_slug, perm_slug)
		 SELECT 'almost-boss', perm_slug FROM role_permissions WHERE role_slug = 'admin' AND perm_slug <> 'admin:roles'`,
	} {
		if _, err := old.ExecContext(ctx, stmt); err != nil {
			t.Fatalf("seed: %v", err)
		}
	}
	if _, err := old.ExecContext(ctx, `INSERT INTO users (id, username, password_hash, role, created_at) VALUES ('u1', 'u1', 'x', 'viewer', ?)`, now); err != nil {
		t.Fatal(err)
	}
	if _, err := old.ExecContext(ctx, `INSERT INTO auth_tokens (token_id, kind, secret_hash, user_id, name, created_at, expires_at, scopes)
		VALUES ('old-pat', 'pat', x'00', 'u1', 'old', ?, ?, 'hosts:read')`, now, now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := old.Close(); err != nil {
		t.Fatal(err)
	}
	db, err := openWith(path, migrationsFS)
	if err != nil {
		t.Fatalf("open migrated database: %v", err)
	}
	defer func() { _ = db.Close() }()

	adminGate := map[string]bool{"admin": true, "operator": false, "viewer": false, "boss": true, "almost-boss": false}
	for _, perm := range []string{"hosts:enroll", "projects:pki"} {
		for role, granted := range adminGate {
			ok, err := db.Roles().HasPermission(ctx, role, perm)
			if err != nil {
				t.Fatal(err)
			}
			if ok != granted {
				t.Errorf("%s %s = %v, want %v", role, perm, ok, granted)
			}
		}
	}
	pat, err := db.AuthTokens().GetPAT(ctx, "old-pat")
	if err != nil {
		t.Fatal(err)
	}
	if pat.ScopesEnforced {
		t.Error("a token issued before the migration has its scopes enforced on REST; want the behaviour it was issued under")
	}
}
