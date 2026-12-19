package storage

import (
	"context"
	"database/sql"
	"io/fs"
	"path/filepath"
	"testing"
	"testing/fstest"
	"time"
)

// TestMigration049UpgradeWithReferences applies migration 49 to a
// version-48 database that already has an enrollment token referenced
// by a child table (the real schema has two such foreign keys). The
// rebuild must preserve the row and leave PRAGMA foreign_key_check clean.
func TestMigration049UpgradeWithReferences(t *testing.T) {
	oldFS := fstest.MapFS{}
	err := fs.WalkDir(migrationsFS, "migrations", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		base := filepath.Base(p)
		if len(base) >= 6 && base[:6] >= "000049" {
			return nil
		}
		b, err := fs.ReadFile(migrationsFS, p)
		if err != nil {
			return err
		}
		oldFS[p] = &fstest.MapFile{Data: b}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "upgrade.db")
	old, err := openWith(path, oldFS)
	if err != nil {
		t.Fatalf("open version 48 database: %v", err)
	}
	ctx := context.Background()
	sysID, err := EnsureSystemUser(ctx, old)
	if err != nil {
		t.Fatalf("system user: %v", err)
	}
	if _, err := EnsureDefaultProject(ctx, old, sysID); err != nil {
		t.Fatalf("default project: %v", err)
	}
	if _, err := old.ExecContext(ctx, `CREATE TABLE migration_child (
		id INTEGER PRIMARY KEY, token_id TEXT NOT NULL REFERENCES enrollment_tokens(token_id))`); err != nil {
		t.Fatalf("create child table: %v", err)
	}
	expires := time.Date(2030, 1, 2, 3, 4, 5, 0, time.UTC)
	maxUses := 7
	secretHash := []byte("01234567890123456789012345678901")
	if _, err := old.ExecContext(ctx, `
		INSERT INTO enrollment_tokens (
			token_id, secret_hash, project_id, issued_by_user, issued_at,
			expires_at, max_uses, uses, description, auto_approve, revoked
		) VALUES (?, ?, ?, ?, ?, ?, ?, 2, 'before upgrade', 1, 0)`,
		"plt_upgrade", secretHash, DefaultProjectID, sysID, time.Now().UTC(),
		expires, maxUses); err != nil {
		t.Fatalf("seed token: %v", err)
	}
	if _, err := old.ExecContext(ctx, `INSERT INTO migration_child (token_id) VALUES ('plt_upgrade')`); err != nil {
		t.Fatalf("seed child reference: %v", err)
	}
	if err := old.Close(); err != nil {
		t.Fatal(err)
	}

	db, err := openWith(path, migrationsFS)
	if err != nil {
		t.Fatalf("open upgraded database: %v", err)
	}
	defer func() { _ = db.Close() }()
	tok, err := db.EnrollmentTokens().Get(ctx, "plt_upgrade")
	if err != nil {
		t.Fatalf("token lost in migration: %v", err)
	}
	if tok.Description != "before upgrade" || tok.Uses != 2 || !tok.AutoApprove {
		t.Errorf("token row changed: %+v", tok)
	}
	if tok.ExpiresAt == nil || !tok.ExpiresAt.Equal(expires) || tok.MaxUses == nil || *tok.MaxUses != maxUses {
		t.Errorf("expiry/max_uses changed: %v/%v", tok.ExpiresAt, tok.MaxUses)
	}
	var childCount int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM migration_child`).Scan(&childCount); err != nil || childCount != 1 {
		t.Fatalf("child table rows = %d (%v); want 1", childCount, err)
	}
	if err := checkSQLiteForeignKeys(ctx, mustConn(t, db)); err != nil {
		t.Fatalf("foreign_key_check after migration: %v", err)
	}
	// NULL representations are accepted after the migration.
	if _, err := db.ExecContext(ctx, `
		INSERT INTO enrollment_tokens (
			token_id, secret_hash, project_id, issued_by_user, issued_at,
			expires_at, max_uses, uses, description, auto_approve, revoked
		) VALUES ('plt_null', ?, ?, ?, ?, NULL, NULL, 0, 'unlimited', 0, 0)`,
		secretHash, DefaultProjectID, sysID, time.Now().UTC()); err != nil {
		t.Fatalf("insert unlimited token: %v", err)
	}
}

func mustConn(t *testing.T, db *DB) *sql.Conn {
	t.Helper()
	conn, err := db.Conn(context.Background())
	if err != nil {
		t.Fatalf("db.Conn: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return conn
}
