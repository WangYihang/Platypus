package storage

import (
	"context"
	"database/sql"
	"runtime/debug"
	"sync/atomic"
	"time"
)

// connections hides *sql.DB in Pool: there is no way around Pool.BeginTx.
type connections = sql.DB

// Pool is the connections to a database. With PostgreSQL one of them is for
// write transactions only. They run one after the other in the whole database
// anyway, so they queue for it here, before they hold a connection: a wait
// for the write lock of another server would else take all of them, and reads
// had none. See docs/design/postgres.md.
type Pool struct {
	*connections
	// writer is the same as connections with SQLite.
	writer  *sql.DB
	waiting atomic.Int64
	held    *holding
	// next is held by the one write transaction that waits for writer. sql.DB
	// gives a free connection to any of those that wait, at random; behind
	// next they get it in the order in which they came.
	next chan struct{}
	// later is held by the one of the InBackground that stands behind next.
	later chan struct{}
}

type background struct{}

// InBackground marks the work for which nobody waits, such as an inventory.
// Its write transactions wait in a line of their own, and only the first of
// them stands in the one of everybody else. With thousands of hosts there is
// always a long line of them.
//
// They cannot starve: the first of them keeps its place in the common line, and
// whoever comes later is behind it. On a busy server they get at least one turn
// for each time that everybody who waits has had one.
func InBackground(ctx context.Context) context.Context {
	return context.WithValue(ctx, background{}, true)
}

func newPool(raw, writer *sql.DB, held *holding) *Pool {
	return &Pool{
		connections: raw, writer: writer, held: held,
		next: make(chan struct{}, 1), later: make(chan struct{}, 1),
	}
}

// ExecContext, QueryContext and QueryRowContext are those of sql.DB.
func (p *Pool) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	p.held.another()
	return p.connections.ExecContext(ctx, query, args...)
}

func (p *Pool) QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	p.held.another()
	return p.connections.QueryContext(ctx, query, args...)
}

func (p *Pool) QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row {
	p.held.another()
	return p.connections.QueryRowContext(ctx, query, args...)
}

// BeginTx is that of sql.DB. A write transaction waits for the one before it,
// so none may begin within another.
func (p *Pool) BeginTx(ctx context.Context, opts *sql.TxOptions) (*sql.Tx, error) {
	p.held.another()
	if opts != nil && opts.ReadOnly {
		return p.connections.BeginTx(ctx, opts)
	}
	p.waiting.Add(1)
	defer p.waiting.Add(-1)
	if StuckForTest > 0 {
		defer time.AfterFunc(StuckForTest, stuck).Stop()
	}
	if p.writer != p.connections {
		lines := []chan struct{}{p.later, p.next}
		if ctx.Value(background{}) == nil {
			lines = lines[1:]
		}
		for _, line := range lines {
			select {
			case line <- struct{}{}:
				defer func() { <-line }()
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
	}
	return p.writer.BeginTx(ctx, opts)
}

// Begin is BeginTx without a context.
func (p *Pool) Begin() (*sql.Tx, error) { return p.BeginTx(context.Background(), nil) }

// StuckForTest is how long a write transaction may wait to begin before the
// program ends with all stacks. Only tests set it: one that begins within
// another waits for ever.
var StuckForTest time.Duration

func stuck() {
	debug.SetTraceback("all")
	panic("storage: a write transaction waits for another that does not end; does one begin within the other?")
}

// PoolStats is how the connections are used. It is for counting only: a
// transaction begins with Pool.BeginTx.
type PoolStats struct {
	// Connections are all but Writer.
	Connections *sql.DB
	// Writer is the connection for write transactions, nil with SQLite.
	Writer *sql.DB
	// Waiting is how many write transactions wait to begin: for others of
	// this server, or for the lock that another server holds.
	Waiting func() int64
}

// PoolStats is for the metrics.
func (p *Pool) PoolStats() PoolStats {
	s := PoolStats{Connections: p.connections, Waiting: p.waiting.Load}
	if p.writer != p.connections {
		s.Writer = p.writer
	}
	return s
}

// Close closes all connections.
func (p *Pool) Close() error {
	if p.writer != p.connections {
		_ = p.writer.Close()
	}
	return p.connections.Close()
}

// LimitConnections changes how many connections are open at most, at least
// two with PostgreSQL. Calls beyond that wait for one.
func (p *Pool) LimitConnections(most int) {
	if p.writer != p.connections {
		limitConns(p.writer, 1)
		most = max(most-1, 1)
	}
	limitConns(p.connections, most)
}
