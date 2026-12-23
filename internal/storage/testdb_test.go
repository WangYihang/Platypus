package storage

import (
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
		db, err = OpenURL(newPGDatabase(tb))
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

// newPGDatabase returns the URL of a migrated PostgreSQL database of the
// test's own.
func newPGDatabase(tb testing.TB) string {
	tb.Helper()
	return pgtest.NewMigrated(tb, func(url string) error {
		db, err := OpenURL(url)
		if err != nil {
			return err
		}
		return db.Close()
	})
}
