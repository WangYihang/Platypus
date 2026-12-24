package server

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/storage/pgtest"
	"github.com/WangYihang/Platypus/internal/user"
)

// `db migrate-to-postgres` copies a SQLite file into an empty PostgreSQL
// database, refuses to copy into it again, and replaces its data with
// --truncate. Skipped with a notice when no PostgreSQL server is
// available (see pgtest).
func TestMigrateToPostgres(t *testing.T) {
	target := pgtest.NewDatabase(t, "")
	from := t.TempDir() + "/platypus.db"
	src, err := storage.Open(from)
	if err != nil {
		t.Fatal(err)
	}
	if err := src.Users().Create(context.Background(), &user.User{ID: "u1", Username: "alice",
		PasswordHash: "h", Role: user.RoleAdmin, CreatedAt: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	if err := src.Close(); err != nil {
		t.Fatal(err)
	}

	cmd := migrateToPostgresCmd{From: from, To: target}
	var out bytes.Buffer
	if code := runDBMigrate(cmd, &out); code != 0 {
		t.Fatalf("first run exit %d: %s", code, out.String())
	}
	if !strings.Contains(out.String(), "copied users") || !strings.Contains(out.String(), "done:") {
		t.Fatalf("output = %s", out.String())
	}
	if code := runDBMigrate(cmd, &out); code == 0 {
		t.Fatal("second run into a populated target succeeded; want refusal")
	}
	cmd.Truncate = true
	if code := runDBMigrate(cmd, &out); code != 0 {
		t.Fatalf("--truncate run exit %d: %s", code, out.String())
	}

	dst, err := storage.OpenURL(target)
	if err != nil {
		t.Fatal(err)
	}
	defer dst.Close()
	u, err := dst.Users().GetByUsername(context.Background(), "alice")
	if err != nil || u.ID != "u1" {
		t.Fatalf("copied user = %+v, %v", u, err)
	}
	if code := runDBMigrate(migrateToPostgresCmd{From: from, To: "mysql://x"}, &out); code == 0 {
		t.Fatal("non-postgres --to accepted")
	}
}
