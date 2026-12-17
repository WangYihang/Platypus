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
// PostgreSQL's $1, $2, … Positional order is preserved. A '?' inside a
// single-quoted string literal, a double-quoted identifier, a -- line
// comment, a /* block comment */ or a $tag$ dollar-quoted body is passed
// through untouched, and an apostrophe inside a comment does not start a
// string. Every other '?' is a placeholder, so PostgreSQL's jsonb ?, ?|
// and ?& operators cannot be written in repository SQL: use
// jsonb_exists() and friends.
func (postgresDialect) Rebind(q string) string {
	var b strings.Builder
	b.Grow(len(q) + 8)
	arg := 0
	for i := 0; i < len(q); {
		if end := skipSQLSpan(q, i); end > i {
			b.WriteString(q[i:end])
			i = end
			continue
		}
		if q[i] == '?' {
			arg++
			b.WriteByte('$')
			b.WriteString(itoa(arg))
		} else {
			b.WriteByte(q[i])
		}
		i++
	}
	return b.String()
}

// skipSQLSpan returns the end of the quoted string, quoted identifier or
// comment starting at q[i], or i when none starts there. An unterminated
// span runs to the end of q.
func skipSQLSpan(q string, i int) int {
	switch {
	case q[i] == '\'' || q[i] == '"':
		// A doubled quote ('' or "") is an escaped quote: the scan simply
		// closes and immediately reopens the span.
		if j := strings.IndexByte(q[i+1:], q[i]); j >= 0 {
			return i + 1 + j + 1
		}
		return len(q)
	case strings.HasPrefix(q[i:], "--"):
		if j := strings.IndexByte(q[i:], '\n'); j >= 0 {
			return i + j
		}
		return len(q)
	case strings.HasPrefix(q[i:], "/*"):
		if j := strings.Index(q[i+2:], "*/"); j >= 0 {
			return i + 2 + j + 2
		}
		return len(q)
	case q[i] == '$':
		return skipDollarQuoted(q, i)
	}
	return i
}

// skipDollarQuoted returns the end of a PostgreSQL dollar-quoted string
// ($$…$$ or $tag$…$tag$) starting at q[i], or i when q[i] does not open
// one ($1 is a placeholder, not a quote).
func skipDollarQuoted(q string, i int) int {
	j := i + 1
	for j < len(q) && (q[j] == '_' || isASCIILetter(q[j]) || (j > i+1 && q[j] >= '0' && q[j] <= '9')) {
		j++
	}
	if j >= len(q) || q[j] != '$' {
		return i
	}
	tag := q[i : j+1]
	if k := strings.Index(q[j+1:], tag); k >= 0 {
		return j + 1 + k + len(tag)
	}
	return len(q)
}

func isASCIILetter(c byte) bool { return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') }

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

// dialectOf names db's backend. A DB built without a Dialect (tests that
// wrap a raw SQLite handle) is SQLite.
func dialectOf(db *DB) string {
	if db == nil || db.Dialect == nil {
		return dialectSQLite
	}
	return db.Dialect.Name()
}
