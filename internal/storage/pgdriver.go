package storage

import (
	"context"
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
//   - Text is made storable (storableArg), as with SQLite.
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
	return c.Conn.PrepareContext(ctx, postgresDialect{}.Rebind(query))
}

func (c *pgConn) ExecContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	res, err := c.Conn.ExecContext(ctx, pgQuery(query, args), args)
	return res, c.saves.noted(err)
}

func (c *pgConn) QueryContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	rows, err := c.Conn.QueryContext(ctx, pgQuery(query, args), args)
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

// pgQuery rebinds placeholders when the statement carries arguments.
func pgQuery(query string, args []driver.NamedValue) string {
	if len(args) == 0 {
		return query
	}
	return postgresDialect{}.Rebind(query)
}

// CheckNamedValue converts each argument, also of prepared statements. What
// database/sql has no type for, such as a list, is for pgx, and so is its own
// option (planEach).
func (c *pgConn) CheckNamedValue(arg *driver.NamedValue) error {
	if _, ok := arg.Value.(pgx.QueryExecMode); ok {
		return nil
	}
	if v, err := storableArg(arg.Value); err == nil {
		arg.Value = pgValue(v)
	}
	return nil
}

// pgValue converts what the schema stores in another way.
func pgValue(v any) any {
	switch x := v.(type) {
	case bool:
		return boolInt(x)
	case time.Time:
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
