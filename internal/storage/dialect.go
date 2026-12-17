package storage

import "strings"

// Dialect isolates the handful of SQL constructs that differ between the
// backends the server supports (SQLite and PostgreSQL). Repositories ask the
// dialect for these instead of hard-coding one backend's spelling, so the
// same Go query runs on both. It is deliberately small — an explicit seam,
// not an ORM. See docs/design/postgres.md.
//
// The zero value is not usable; obtain one from a *DB, which carries the
// dialect it was opened with.
type Dialect interface {
	// Name is "sqlite" or "postgres"; used for dialect-specific branches
	// in query builders (e.g. the full-text predicate) and in diagnostics.
	Name() string

	// Rebind rewrites a query written with '?' positional placeholders into
	// the form the backend expects. SQLite keeps '?'; Postgres needs
	// $1, $2, … in order. A '?' inside a single-quoted string literal is
	// left alone.
	Rebind(query string) string

	// Now is the SQL expression for "current time as unix seconds
	// (integer)", matching what SQLite's unixepoch() yields, so
	// schema_migrations and any portable query store the same value on
	// both backends.
	Now() string
}

const (
	dialectSQLite   = "sqlite"
	dialectPostgres = "postgres"
)

// sqliteDialect is the default, keeping the server's historical behaviour
// exactly: '?' placeholders and unixepoch().
type sqliteDialect struct{}

func (sqliteDialect) Name() string           { return dialectSQLite }
func (sqliteDialect) Rebind(q string) string { return q }
func (sqliteDialect) Now() string            { return "unixepoch()" }

// postgresDialect rewrites placeholders to $N and uses now()-based time.
type postgresDialect struct{}

func (postgresDialect) Name() string { return dialectPostgres }
func (postgresDialect) Now() string  { return "extract(epoch from now())::bigint" }

// Rebind turns the '?' placeholders used throughout the repositories into
// PostgreSQL's $1, $2, … Positional order is preserved. Any '?' that falls
// inside a single-quoted string literal is passed through untouched so a
// literal question mark in data or a jsonb path operator is not mangled.
func (postgresDialect) Rebind(q string) string {
	var b strings.Builder
	b.Grow(len(q) + 8)
	inString := false
	arg := 0
	for i := 0; i < len(q); i++ {
		c := q[i]
		switch {
		case c == '\'':
			// Toggle string state; '' (an escaped quote) stays "in string"
			// because it toggles twice.
			inString = !inString
			b.WriteByte(c)
		case c == '?' && !inString:
			arg++
			b.WriteByte('$')
			b.WriteString(itoa(arg))
		default:
			b.WriteByte(c)
		}
	}
	return b.String()
}

// itoa is a tiny allocation-free positive-int formatter for Rebind's hot
// path (strconv.Itoa would do, but this keeps Rebind free of imports beyond
// strings and is trivially correct for arg counts).
func itoa(n int) string {
	if n < 10 {
		return string(rune('0' + n))
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}

// dialectForURL returns the dialect implied by a database URL/scheme, and
// whether the backend is SQLite. It does not validate the DSN.
func dialectForURL(url string) (Dialect, bool) {
	switch {
	case strings.HasPrefix(url, "postgres://"), strings.HasPrefix(url, "postgresql://"):
		return postgresDialect{}, false
	default:
		return sqliteDialect{}, true
	}
}
