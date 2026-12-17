package storage

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
)

// The PostgreSQL connection is the pgx stdlib driver wrapped so that the
// repositories, written for SQLite, run unchanged on Postgres:
//
//   - Placeholders. Every query is written with '?' positional
//     placeholders; queries that carry arguments are rebound to $1, $2, …
//     (postgresDialect.Rebind). Argument-less statements — migration
//     bodies with dollar-quoted PL/pgSQL — are passed through verbatim.
//
//   - Booleans. SQLite has no boolean type: flags are INTEGER 0/1 columns
//     and the Go code passes bool arguments, which modernc.org/sqlite
//     stores as 1/0. The Postgres schema keeps the same integer columns,
//     so bool arguments are converted to 1/0 here. Scanning an integer
//     back into a bool already works through database/sql.
//
//   - Timestamps. TIMESTAMPTZ keeps microseconds, Go times carry
//     nanoseconds, and PostgreSQL rounds the difference away. time.Time
//     arguments are truncated to the microsecond here instead, so a
//     stored time is always the Go time truncated — predictable for
//     callers comparing what they wrote with what they read back.
//
//   - Write serialisation. The SQLite DSN sets _txlock=immediate: every
//     BEGIN takes the database write lock up front, and several
//     read-modify-write transactions (activity coalescing, single-use
//     token redemption, …) rely on that. A Postgres write transaction
//     takes a transaction-scoped advisory lock right after BEGIN — the
//     same guarantee, database-wide and therefore across replicas.
//     Read-only transactions, plain reads and autocommit statements do
//     not take it and run concurrently. See docs/design/postgres.md.

// pgWriteLockKey is the advisory lock key every Postgres write
// transaction takes ("plat" in ASCII).
const pgWriteLockKey int64 = 0x706c6174

// pgConnector produces wrapped pgx connections.
type pgConnector struct{ inner driver.Connector }

func newPGConnector(url string) (driver.Connector, error) {
	cfg, err := pgx.ParseConfig(url)
	if err != nil {
		return nil, err
	}
	return pgConnector{inner: stdlib.GetConnector(*cfg)}, nil
}

func (c pgConnector) Connect(ctx context.Context) (driver.Conn, error) {
	conn, err := c.inner.Connect(ctx)
	if err != nil {
		return nil, err
	}
	return &pgConn{Conn: conn.(*stdlib.Conn)}, nil
}

func (c pgConnector) Driver() driver.Driver { return c.inner.Driver() }

// pgConn forwards to *stdlib.Conn, rewriting queries and arguments.
type pgConn struct{ *stdlib.Conn }

func (c *pgConn) Prepare(query string) (driver.Stmt, error) {
	return c.PrepareContext(context.Background(), query)
}

func (c *pgConn) PrepareContext(ctx context.Context, query string) (driver.Stmt, error) {
	st, err := c.Conn.PrepareContext(ctx, postgresDialect{}.Rebind(query))
	if err != nil {
		return nil, err
	}
	return &pgStmt{Stmt: st.(*stdlib.Stmt)}, nil
}

func (c *pgConn) ExecContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	return c.Conn.ExecContext(ctx, pgQuery(query, args), pgArgs(args))
}

func (c *pgConn) QueryContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	return c.Conn.QueryContext(ctx, pgQuery(query, args), pgArgs(args))
}

func (c *pgConn) Begin() (driver.Tx, error) {
	return c.BeginTx(context.Background(), driver.TxOptions{})
}

// BeginTx starts the transaction and, unless it is read-only, takes the
// write lock (see the package comment above).
func (c *pgConn) BeginTx(ctx context.Context, opts driver.TxOptions) (driver.Tx, error) {
	tx, err := c.Conn.BeginTx(ctx, opts)
	if err != nil || opts.ReadOnly {
		return tx, err
	}
	lock := []driver.NamedValue{{Ordinal: 1, Value: pgWriteLockKey}}
	if _, err := c.Conn.ExecContext(ctx, `SELECT pg_advisory_xact_lock($1)`, lock); err != nil {
		_ = tx.Rollback()
		return nil, err
	}
	return tx, nil
}

// pgStmt converts arguments of prepared statements the same way.
type pgStmt struct{ *stdlib.Stmt }

func (s *pgStmt) ExecContext(ctx context.Context, args []driver.NamedValue) (driver.Result, error) {
	return s.Stmt.ExecContext(ctx, pgArgs(args))
}

func (s *pgStmt) QueryContext(ctx context.Context, args []driver.NamedValue) (driver.Rows, error) {
	return s.Stmt.QueryContext(ctx, pgArgs(args))
}

// pgQuery rebinds placeholders when the statement carries arguments.
func pgQuery(query string, args []driver.NamedValue) string {
	if len(args) == 0 {
		return query
	}
	return postgresDialect{}.Rebind(query)
}

// pgArgs converts boolean arguments to the 0/1 integers the schema stores.
func pgArgs(args []driver.NamedValue) []driver.NamedValue {
	for i := range args {
		args[i].Value = pgValue(args[i].Value)
	}
	return args
}

func pgValue(v any) any {
	switch x := v.(type) {
	case bool:
		return boolInt(x)
	case *bool:
		if x == nil {
			return nil
		}
		return boolInt(*x)
	case sql.NullBool:
		if !x.Valid {
			return nil
		}
		return boolInt(x.Bool)
	case time.Time:
		return x.Truncate(time.Microsecond)
	case *time.Time:
		if x == nil {
			return nil
		}
		return x.Truncate(time.Microsecond)
	default:
		return v
	}
}

func boolInt(b bool) int64 {
	if b {
		return 1
	}
	return 0
}
