package storage

import (
	"database/sql"
	"database/sql/driver"
	"testing"
	"time"
)

func TestPostgresRebind(t *testing.T) {
	pg := postgresDialect{}
	cases := []struct{ in, want string }{
		{"SELECT 1", "SELECT 1"},
		{"SELECT ?", "SELECT $1"},
		{"INSERT INTO t(a,b,c) VALUES (?,?,?)", "INSERT INTO t(a,b,c) VALUES ($1,$2,$3)"},
		{"WHERE a=? AND b=?", "WHERE a=$1 AND b=$2"},
		// '?' inside a string literal must be left alone.
		{"WHERE note='what?' AND id=?", "WHERE note='what?' AND id=$1"},
		// many placeholders cross the single-digit boundary.
		{"?,?,?,?,?,?,?,?,?,?,?", "$1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11"},
		// escaped quotes keep the literal open.
		{"WHERE a='it''s?' AND b=?", "WHERE a='it''s?' AND b=$1"},
		// quoted identifiers, line and block comments are skipped, and
		// an apostrophe in a comment does not open a string.
		{`SELECT "odd?col" FROM t WHERE a=?`, `SELECT "odd?col" FROM t WHERE a=$1`},
		{"-- don't? bind\nSELECT ?", "-- don't? bind\nSELECT $1"},
		{"/* who's? */ SELECT ? /* ? */", "/* who's? */ SELECT $1 /* ? */"},
		// unterminated spans run to the end.
		{"SELECT ? -- trailing?", "SELECT $1 -- trailing?"},
		{"SELECT 'open?", "SELECT 'open?"},
		// dollar-quoted bodies are skipped; $n placeholders are not quotes.
		{"DO $$ BEGIN PERFORM '?'; END $$; SELECT ?", "DO $$ BEGIN PERFORM '?'; END $$; SELECT $1"},
		{"SELECT $fn$ a ? b $fn$, ?", "SELECT $fn$ a ? b $fn$, $1"},
		{"SELECT $1, ?", "SELECT $1, $1"},
		// every bare '?' is a placeholder, including a doubled one.
		{"SELECT ??", "SELECT $1$2"},
	}
	for _, c := range cases {
		if got := pg.Rebind(c.in); got != c.want {
			t.Errorf("Rebind(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestSQLiteRebindIsIdentity(t *testing.T) {
	s := sqliteDialect{}
	q := "INSERT INTO t(a,b) VALUES (?,?) ON CONFLICT(a) DO UPDATE SET b=excluded.b"
	if got := s.Rebind(q); got != q {
		t.Errorf("sqlite Rebind changed the query: %q", got)
	}
	if s.Now() != "unixepoch()" {
		t.Errorf("sqlite Now() = %q", s.Now())
	}
}

func TestDialectForURL(t *testing.T) {
	cases := []struct {
		url      string
		name     string
		isSQLite bool
	}{
		{"/var/lib/platypus.db", dialectSQLite, true},
		{":memory:", dialectSQLite, true},
		{"file:/tmp/x.db", dialectSQLite, true},
		{"sqlite:/tmp/x.db", dialectSQLite, true},
		{"postgres://u:p@h:5432/db", dialectPostgres, false},
		{"postgresql://u:p@h/db?sslmode=disable", dialectPostgres, false},
	}
	for _, c := range cases {
		d, isSQLite := dialectForURL(c.url)
		if d.Name() != c.name || isSQLite != c.isSQLite {
			t.Errorf("dialectForURL(%q) = (%s,%v), want (%s,%v)", c.url, d.Name(), isSQLite, c.name, c.isSQLite)
		}
	}
}

// TestOpenURLSQLiteMatchesOpen checks the SQLite path through OpenURL is the
// historical behaviour: a migrated handle with the sqlite dialect.
func TestOpenURLSQLiteMatchesOpen(t *testing.T) {
	db, err := OpenURL(t.TempDir() + "/probe.db")
	if err != nil {
		t.Fatalf("OpenURL sqlite: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if db.Dialect.Name() != dialectSQLite {
		t.Fatalf("dialect = %q, want sqlite", db.Dialect.Name())
	}
	v, err := db.SchemaVersion(t.Context())
	if err != nil {
		t.Fatalf("SchemaVersion: %v", err)
	}
	want, err := ExpectedSchemaVersion()
	if err != nil {
		t.Fatalf("ExpectedSchemaVersion: %v", err)
	}
	if v != want {
		t.Fatalf("schema version = %d, want %d", v, want)
	}
}

func TestPGArgsConvertBoolsAndTimes(t *testing.T) {
	yes := true
	ts := time.Date(2026, 1, 2, 3, 4, 5, 123456789, time.UTC)
	args := []driver.NamedValue{
		{Ordinal: 1, Value: true}, {Ordinal: 2, Value: false}, {Ordinal: 3, Value: &yes},
		{Ordinal: 4, Value: (*bool)(nil)}, {Ordinal: 5, Value: sql.NullBool{Bool: true, Valid: true}},
		{Ordinal: 6, Value: sql.NullBool{}}, {Ordinal: 7, Value: ts}, {Ordinal: 8, Value: "s"},
	}
	want := []any{int64(1), int64(0), int64(1), nil, int64(1), nil,
		time.Date(2026, 1, 2, 3, 4, 5, 123456000, time.UTC), "s"}
	for i, a := range args {
		if err := (&pgConn{}).CheckNamedValue(&a); err != nil || a.Value != want[i] {
			t.Errorf("arg %d = %#v; want %#v", i+1, a.Value, want[i])
		}
	}
	if q := pgQuery("SELECT ?", nil); q != "SELECT ?" {
		t.Errorf("argument-less statement rebound: %q", q)
	}
}
