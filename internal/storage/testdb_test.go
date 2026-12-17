package storage

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"sync"
	"testing"

	"github.com/WangYihang/Platypus/internal/storage/pgtest"
)

// openTestDB opens a fresh, fully migrated database for one test: SQLite
// at sqlitePath (":memory:" or a file) by default, or, when the run
// targets PostgreSQL (PLATYPUS_TEST_DB=postgres, see pgtest), a database
// of its own cloned from a migrated template. The handle is closed (and
// the Postgres database dropped) when the test ends.
func openTestDB(tb testing.TB, sqlitePath string) *DB {
	tb.Helper()
	var (
		db  *DB
		err error
	)
	if pgtest.Enabled() {
		db, err = OpenURL(pgtest.NewDatabase(tb, pgTemplate(tb)))
	} else {
		db, err = Open(sqlitePath)
	}
	if err != nil {
		tb.Fatalf("open test database: %v", err)
	}
	tb.Cleanup(func() { _ = db.Close() })
	return db
}

// onPostgres reports whether this run targets PostgreSQL.
func onPostgres() bool { return pgtest.Enabled() }

// skipOnPostgres skips a test of SQLite-only behaviour (query plans,
// pragmas, FTS5 internals) in a PostgreSQL run.
func skipOnPostgres(tb testing.TB, why string) {
	tb.Helper()
	if onPostgres() {
		tb.Skip("SQLite only: " + why)
	}
}

var (
	pgTemplateOnce sync.Once
	pgTemplateName string
	pgTemplateErr  error
)

// pgTemplate returns the name of a database migrated to the current
// schema, creating it once per schema. The name carries a hash of every
// embedded migration, so a changed migration gets a new template and test
// processes running in parallel (one per package) share an up-to-date one;
// creation is serialised across processes with an advisory lock.
func pgTemplate(tb testing.TB) string {
	tb.Helper()
	pgTemplateOnce.Do(func() { pgTemplateName, pgTemplateErr = createPGTemplate(tb) })
	if pgTemplateErr != nil {
		tb.Fatalf("postgres test template: %v", pgTemplateErr)
	}
	return pgTemplateName
}

func createPGTemplate(tb testing.TB) (string, error) {
	name := "platypus_tmpl_" + schemaHash(tb)
	ctx := context.Background()
	admin := pgtest.Admin(tb)
	defer admin.Close()

	conn, err := admin.Conn(ctx)
	if err != nil {
		return "", err
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, `SELECT pg_advisory_lock(7064)`); err != nil {
		return "", err
	}
	defer func() { _, _ = conn.ExecContext(ctx, `SELECT pg_advisory_unlock(7064)`) }()

	exists, err := pgtest.DatabaseExists(ctx, admin, name)
	if err != nil || exists {
		return name, err
	}
	build := name + "_build"
	if _, err := conn.ExecContext(ctx, `DROP DATABASE IF EXISTS "`+build+`" WITH (FORCE)`); err != nil {
		return "", err
	}
	if _, err := conn.ExecContext(ctx, `CREATE DATABASE "`+build+`"`); err != nil {
		return "", err
	}
	u, err := pgtest.WithDatabase(pgtest.AdminURL(tb), build)
	if err != nil {
		return "", err
	}
	db, err := OpenURL(u)
	if err != nil {
		return "", err
	}
	if err := db.Close(); err != nil {
		return "", err
	}
	// Renaming only once migrated means a crash never leaves a
	// half-built template under the final name.
	_, err = conn.ExecContext(ctx, `ALTER DATABASE "`+build+`" RENAME TO "`+name+`"`)
	return name, err
}

// schemaHash fingerprints every embedded migration.
func schemaHash(tb testing.TB) string {
	h := sha256.New()
	for _, fsys := range []fs.FS{migrationsFS, postgresBaselineFS} {
		err := fs.WalkDir(fsys, ".", func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			b, err := fs.ReadFile(fsys, p)
			h.Write([]byte(p))
			h.Write(b)
			return err
		})
		if err != nil {
			tb.Fatal(err)
		}
	}
	return hex.EncodeToString(h.Sum(nil))[:16]
}
