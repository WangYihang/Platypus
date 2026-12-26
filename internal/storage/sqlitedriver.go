package storage

import (
	"context"
	"database/sql/driver"
	"errors"
	"strings"
	"sync"
	"time"

	"modernc.org/sqlite"
)

// SQLite has one writer at a time and no queue: writers retry until
// busy_timeout, and under load some give up while later ones get through. So
// the writers of this process queue here. That also keeps the log (WAL) small,
// as SQLite can start it again only when a checkpoint at the end of a commit
// catches up, which it does while the others wait.
//
// busy_timeout stays for other processes, such as a command of
// platypus-server.

// maxWriterWait bounds the wait of a caller without a deadline, so that a
// write inside another write's transaction fails instead of hanging.
const maxWriterWait = time.Minute

var errWriterBusy = errors.New("sqlite: another write did not end in time")

// sqliteConnector opens connections that share one writer's place.
type sqliteConnector struct {
	driver.Connector
	writer chan struct{}
	saves  *saving
}

func newSQLiteConnector(dsn string, saves *saving) (driver.Connector, error) {
	inner, err := sqlite.NewConnector(dsn)
	if err != nil {
		return nil, err
	}
	return &sqliteConnector{Connector: inner, writer: make(chan struct{}, 1), saves: saves}, nil
}

func (c *sqliteConnector) Connect(ctx context.Context) (driver.Conn, error) {
	conn, err := c.Connector.Connect(ctx)
	if err != nil {
		return nil, err
	}
	return &sqliteConn{sqliteDriverConn: conn.(sqliteDriverConn), writer: c.writer, saves: c.saves}, nil
}

// sqliteDriverConn is what a connection of the driver offers database/sql.
type sqliteDriverConn interface {
	driver.Conn
	driver.ConnBeginTx
	driver.ConnPrepareContext
	driver.ExecerContext
	driver.QueryerContext
	driver.Pinger
	driver.SessionResetter
	driver.Validator
}

// sqliteConn takes the writer's place for what writes. Statements prepared
// outside a transaction do not queue; nothing uses them.
type sqliteConn struct {
	sqliteDriverConn
	writer chan struct{}
	saves  *saving
	// writing is set in a write transaction, which has the place already.
	writing bool
}

// CheckNamedValue converts each argument, also of prepared statements.
func (c *sqliteConn) CheckNamedValue(arg *driver.NamedValue) (err error) {
	arg.Value, err = storableArg(arg.Value)
	return err
}

// write waits for the writer's place and returns the function that gives it
// back.
func (c *sqliteConn) write(ctx context.Context) (done func(), err error) {
	if c.writing {
		return func() {}, nil
	}
	timeout := time.NewTimer(maxWriterWait)
	defer timeout.Stop()
	select {
	case c.writer <- struct{}{}:
		return sync.OnceFunc(func() { <-c.writer }), nil
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-timeout.C:
		return nil, errWriterBusy
	}
}

func (c *sqliteConn) BeginTx(ctx context.Context, opts driver.TxOptions) (driver.Tx, error) {
	if opts.ReadOnly {
		return c.sqliteDriverConn.BeginTx(ctx, opts)
	}
	done, err := c.write(ctx)
	if err != nil {
		return nil, err
	}
	tx, err := c.sqliteDriverConn.BeginTx(ctx, opts)
	if err != nil {
		done()
		return nil, c.saves.noted(err)
	}
	c.writing = true
	free := c.saves.holding().begin(ctx)
	return &sqliteTx{Tx: tx, saves: c.saves, end: func() { c.writing = false; free(); done() }}, nil
}

func (c *sqliteConn) ExecContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	done, err := c.write(ctx)
	if err != nil {
		return nil, err
	}
	defer done()
	res, err := c.sqliteDriverConn.ExecContext(ctx, query, args)
	return res, c.saves.noted(err)
}

// QueryContext queues only for a write that returns rows; it ends when they
// are closed.
func (c *sqliteConn) QueryContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	if c.writing || !strings.Contains(query, "RETURNING") {
		return c.sqliteDriverConn.QueryContext(ctx, query, args)
	}
	done, err := c.write(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := c.sqliteDriverConn.QueryContext(ctx, query, args)
	if err != nil {
		done()
		return nil, c.saves.noted(err)
	}
	return &sqliteWriteRows{Rows: rows, end: done}, nil
}

type sqliteTx struct {
	driver.Tx
	saves *saving
	end   func()
}

func (t *sqliteTx) Commit() error {
	defer t.end()
	return t.saves.noted(t.Tx.Commit())
}

func (t *sqliteTx) Rollback() error {
	defer t.end()
	return t.Tx.Rollback()
}

type sqliteWriteRows struct {
	driver.Rows
	end func()
}

func (r *sqliteWriteRows) Close() error {
	defer r.end()
	return r.Rows.Close()
}
