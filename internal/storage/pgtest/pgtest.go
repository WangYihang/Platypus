// Package pgtest gives tests throwaway PostgreSQL databases.
//
// The suite runs against PostgreSQL when PLATYPUS_TEST_DB=postgres; the
// server to use is named by PLATYPUS_TEST_POSTGRES_URL, a URL whose role may
// create databases (scripts/test-postgres.sh starts a pinned postgres:17
// container and sets both). Each test gets its own database, cloned from a
// migrated template and dropped when the test ends, so tests stay isolated
// and may run in parallel. See docs/database.md.
package pgtest

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"fmt"
	"net/url"
	"os"
	"testing"

	_ "github.com/jackc/pgx/v5/stdlib" // registers the "pgx" driver for the admin connection
)

// Environment variables that select and locate the test server.
const (
	EnvBackend = "PLATYPUS_TEST_DB"
	EnvURL     = "PLATYPUS_TEST_POSTGRES_URL"
)

// Enabled reports whether this test run targets PostgreSQL.
func Enabled() bool { return os.Getenv(EnvBackend) == "postgres" }

// AdminURL returns the server URL from PLATYPUS_TEST_POSTGRES_URL, failing
// the test when it is unset: a run that asked for Postgres must not
// silently fall back to SQLite.
func AdminURL(tb testing.TB) string {
	tb.Helper()
	u := os.Getenv(EnvURL)
	if u == "" {
		tb.Fatalf("%s=postgres but %s is not set (scripts/test-postgres.sh sets both)", EnvBackend, EnvURL)
	}
	return u
}

// WithDatabase returns base with its database name replaced by name.
func WithDatabase(base, name string) (string, error) {
	u, err := url.Parse(base)
	if err != nil {
		return "", fmt.Errorf("parse postgres url: %w", err)
	}
	u.Path = "/" + name
	return u.String(), nil
}

// Admin opens a plain connection to the server's maintenance database.
func Admin(tb testing.TB) *sql.DB {
	tb.Helper()
	db, err := sql.Open("pgx", AdminURL(tb))
	if err != nil {
		tb.Fatalf("pgtest: open admin connection: %v", err)
	}
	return db
}

// DatabaseExists reports whether a database called name exists.
func DatabaseExists(ctx context.Context, admin *sql.DB, name string) (bool, error) {
	var n int
	err := admin.QueryRowContext(ctx, `SELECT count(*) FROM pg_database WHERE datname = $1`, name).Scan(&n)
	return n > 0, err
}

// NewDatabase creates an empty database, or a copy of template when it is
// not empty, drops it when the test ends, and returns its URL.
func NewDatabase(tb testing.TB, template string) string {
	tb.Helper()
	admin := Admin(tb)
	defer admin.Close()

	name := "platypus_t_" + randomSuffix(tb)
	stmt := `CREATE DATABASE ` + quote(name)
	if template != "" {
		stmt += ` TEMPLATE ` + quote(template)
	}
	if _, err := admin.Exec(stmt); err != nil {
		tb.Fatalf("pgtest: %s: %v", stmt, err)
	}
	tb.Cleanup(func() { Drop(tb, name) })

	u, err := WithDatabase(AdminURL(tb), name)
	if err != nil {
		tb.Fatal(err)
	}
	return u
}

// Drop removes a database, disconnecting anything still attached to it.
func Drop(tb testing.TB, name string) {
	tb.Helper()
	admin := Admin(tb)
	defer admin.Close()
	if _, err := admin.Exec(`DROP DATABASE IF EXISTS ` + quote(name) + ` WITH (FORCE)`); err != nil {
		tb.Errorf("pgtest: drop database %s: %v", name, err)
	}
}

func randomSuffix(tb testing.TB) string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		tb.Fatal(err)
	}
	return hex.EncodeToString(b[:])
}

// quote quotes an identifier. Names here are generated, but quoting keeps
// the statements correct for any template name a caller passes.
func quote(ident string) string {
	out := []byte{'"'}
	for i := 0; i < len(ident); i++ {
		if ident[i] == '"' {
			out = append(out, '"')
		}
		out = append(out, ident[i])
	}
	return string(append(out, '"'))
}
