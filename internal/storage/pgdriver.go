package storage

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"

	"github.com/WangYihang/Platypus/internal/log"
)

// The pgx driver, wrapped so that the repositories, written for SQLite, run on
// PostgreSQL:
//
//   - '?' placeholders become $1, $2, … (postgresDialect.Rebind), except in
//     statements without arguments, such as migrations.
//   - bool arguments become 1 or 0: the flags are integer columns, as in
//     SQLite.
//   - Times are truncated to microseconds, which PostgreSQL would round.
//   - A write transaction takes one advisory lock right after BEGIN, as
//     _txlock=immediate does in SQLite: several transactions that read and
//     then write rely on it. It holds for all replicas. Reads and single
//     statements do not take it. See docs/design/postgres.md.

// pgWriteLockKey is the advisory lock key every Postgres write
// transaction takes ("plat" in ASCII).
const pgWriteLockKey int64 = 0x706c6174

// longLockWait is worth a line in the log. The writers of one server wait for
// each other in Pool, so whoever waits here waits for another server, and it is
// one line however many wait behind it.
const longLockWait = 2 * time.Second

// pgConnector produces wrapped pgx connections.
type pgConnector struct {
	inner driver.Connector
	saves *saving
}

func newPGConnector(url string, saves *saving) (driver.Connector, error) {
	cfg, err := pgx.ParseConfig(url)
	if err != nil {
		return nil, err
	}
	return pgConnector{inner: stdlib.GetConnector(*cfg), saves: saves}, nil
}

func (c pgConnector) Connect(ctx context.Context) (driver.Conn, error) {
	conn, err := c.inner.Connect(ctx)
	if err != nil {
		return nil, err
	}
	return &pgConn{Conn: conn.(*stdlib.Conn), saves: c.saves}, nil
}

func (c pgConnector) Driver() driver.Driver { return c.inner.Driver() }

// pgConn forwards to *stdlib.Conn, rewriting queries and arguments.
type pgConn struct {
	*stdlib.Conn
	saves *saving
}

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
	res, err := c.Conn.ExecContext(ctx, pgQuery(query, args), pgArgs(args))
	return res, c.saves.noted(err)
}

func (c *pgConn) QueryContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	rows, err := c.Conn.QueryContext(ctx, pgQuery(query, args), pgArgs(args))
	return rows, c.saves.noted(err)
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
	start := time.Now()
	_, err = c.Conn.ExecContext(ctx, `SELECT pg_advisory_xact_lock($1)`, lock)
	if waited := time.Since(start); waited >= longLockWait {
		log.L.WarnContext(ctx, "database.write_waited", "waited", waited.Round(100*time.Millisecond).String(), "got_lock", err == nil,
			"hint", "another server or program held the write lock; writes of this server wait behind this one, reads do not")
	}
	if err != nil {
		_ = tx.Rollback()
		return nil, err
	}
	return &pgTx{Tx: tx, saves: c.saves, end: c.saves.holding().begin(ctx)}, nil
}

type pgTx struct {
	driver.Tx
	saves *saving
	end   func()
}

func (t *pgTx) Commit() error {
	defer t.end()
	return t.saves.noted(t.Tx.Commit())
}

func (t *pgTx) Rollback() error {
	defer t.end()
	return t.Tx.Rollback()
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
