package storage

import (
	"bytes"
	"context"
	"database/sql"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/log"
)

// twoServers are two handles of one PostgreSQL database.
func twoServers(t *testing.T) (db, other *DB) {
	t.Helper()
	if !onPostgres() {
		t.Skip("PostgreSQL run only (PLATYPUS_TEST_DB=postgres)")
	}
	url := newPGDatabase(t)
	var both [2]*DB
	for i := range both {
		var err error
		if both[i], err = OpenURL(url); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = both[i].Close() })
	}
	return both[0], both[1]
}

// lockWaiters is how many connections wait for the write lock.
func lockWaiters(t *testing.T, db *DB) (n int) {
	t.Helper()
	if err := db.QueryRowContext(t.Context(), `SELECT COUNT(*) FROM pg_locks WHERE locktype = 'advisory' AND NOT granted
		AND database = (SELECT oid FROM pg_database WHERE datname = current_database())`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); !ok(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("never: " + what)
		}
	}
}

// begin is as if another goroutine held the transaction, so the test may go on
// using the database (RefuseNestedForTest).
func begin(t *testing.T, ctx context.Context, db *DB) (tx *sql.Tx) { //nolint:revive // t first, as everywhere
	t.Helper()
	begun := make(chan error)
	go func() {
		var err error
		tx, err = db.BeginTx(ctx, nil)
		begun <- err
	}()
	if err := <-begun; err != nil {
		t.Fatal(err)
	}
	return tx
}

// kill ends the connections of the database that meet where, as a restart of
// PostgreSQL does.
func kill(t *testing.T, db *DB, where string) {
	t.Helper()
	var n int
	if err := db.QueryRowContext(t.Context(), `SELECT COUNT(pg_terminate_backend(pid)) FROM pg_stat_activity
		WHERE datname = current_database() AND pid <> pg_backend_pid() AND `+where).Scan(&n); err != nil || n != 1 {
		t.Fatalf("%d connections ended, want 1: %v", n, err)
	}
}

// However a write transaction ends, or gives up waiting, the next one of this
// server and of another can begin.
func TestWriterIsFreed(t *testing.T) {
	const holds = `pid IN (SELECT pid FROM pg_locks WHERE locktype = 'advisory' AND granted)`
	const waits = `pid IN (SELECT pid FROM pg_locks WHERE locktype = 'advisory' AND NOT granted)`
	// waiting begins a transaction that has to wait, and returns how it ended.
	waiting := func(ctx context.Context, db *DB) chan error {
		done := make(chan error, 1)
		go func() {
			tx, err := db.BeginTx(ctx, nil)
			if err == nil {
				_ = tx.Rollback()
			}
			done <- err
		}()
		return done
	}
	gaveUp := func(t *testing.T, done chan error) {
		t.Helper()
		select {
		case err := <-done:
			if err == nil {
				t.Error("it began")
			}
		case <-time.After(5 * time.Second):
			t.Fatal("it still waits")
		}
	}
	for name, use := range map[string]func(t *testing.T, db, other *DB){
		"commit": func(t *testing.T, db, _ *DB) {
			if err := begin(t, t.Context(), db).Commit(); err != nil {
				t.Error(err)
			}
		},
		"rollback": func(t *testing.T, db, _ *DB) {
			if err := begin(t, t.Context(), db).Rollback(); err != nil {
				t.Error(err)
			}
		},
		"dead connection while holding": func(t *testing.T, db, other *DB) {
			tx := begin(t, t.Context(), db)
			kill(t, other, holds)
			if tx.Commit() == nil {
				t.Error("committed on a dead connection")
			}
		},
		"dead connection while waiting for another server": func(t *testing.T, db, other *DB) {
			tx := begin(t, t.Context(), other)
			done := waiting(t.Context(), db)
			eventually(t, "it waits", func() bool { return lockWaiters(t, other) == 1 })
			kill(t, other, waits)
			gaveUp(t, done)
			_ = tx.Rollback()
		},
		"cancelled while holding": func(t *testing.T, db, _ *DB) {
			ctx, cancel := context.WithCancel(t.Context())
			tx := begin(t, ctx, db)
			cancel()
			if tx.Commit() == nil {
				t.Error("committed after the end of its context")
			}
		},
		"cancelled while waiting for this server": func(t *testing.T, db, _ *DB) {
			tx := begin(t, t.Context(), db)
			ctx, cancel := context.WithCancel(t.Context())
			done := waiting(ctx, db)
			eventually(t, "it waits", func() bool { return db.waiting.Load() == 1 })
			cancel()
			gaveUp(t, done)
			_ = tx.Rollback()
		},
		"cancelled while waiting for another server": func(t *testing.T, db, other *DB) {
			tx := begin(t, t.Context(), other)
			ctx, cancel := context.WithCancel(t.Context())
			done := waiting(ctx, db)
			eventually(t, "it waits", func() bool { return lockWaiters(t, other) == 1 })
			cancel()
			gaveUp(t, done)
			eventually(t, "PostgreSQL knows that it no longer waits", func() bool { return lockWaiters(t, other) == 0 })
			_ = tx.Rollback()
		},
	} {
		t.Run(name, func(t *testing.T) {
			db, other := twoServers(t)
			use(t, db, other)
			for _, next := range []*DB{db, other, db} {
				ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
				if err := begin(t, ctx, next).Commit(); err != nil {
					t.Error(err)
				}
				cancel()
			}
			if n := db.waiting.Load(); n != 0 {
				t.Errorf("%d wait", n)
			}
		})
	}
}

// While another server holds the write lock, writers wait without a
// connection: reads go on, and only one waits in PostgreSQL.
func TestReadsWhileWritersWait(t *testing.T) {
	db, other := twoServers(t)
	db.LimitConnections(5)
	if s := db.PoolStats(); s.Connections.Stats().MaxOpenConnections != 4 || s.Writer.Stats().MaxOpenConnections != 1 {
		t.Errorf("not 5 in all: %+v %+v", s.Connections.Stats(), s.Writer.Stats())
	}
	var said bytes.Buffer
	old := log.L
	log.L = slog.New(slog.NewTextHandler(&said, nil))
	defer func() { log.L = old }()

	const writers = 40
	held := begin(t, t.Context(), other)
	var wg sync.WaitGroup
	for range writers {
		wg.Go(func() {
			tx, err := db.BeginTx(t.Context(), nil)
			if err != nil {
				t.Error(err)
				return
			}
			if err := tx.Commit(); err != nil {
				t.Error(err)
			}
		})
	}
	eventually(t, "all wait", func() bool { return db.PoolStats().Waiting() == writers && lockWaiters(t, other) == 1 })
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	for range 20 {
		if _, err := db.Permissions().List(ctx); err != nil {
			t.Fatal(err)
		}
	}
	ro, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		t.Fatal("a transaction that only reads waits too:", err)
	}
	_ = ro.Rollback()
	time.Sleep(longLockWait)
	_ = held.Rollback()
	wg.Wait()
	if n := strings.Count(said.String(), "database.write_waited"); n != 1 {
		t.Errorf("%d lines about the wait, want 1: %s", n, said.String())
	}
}

// Write transactions begin in the order in which they were asked for: sql.DB
// alone picks one at random, and somebody waits many times as long as the rest.
func TestWritersKeepTheirOrder(t *testing.T) {
	db, _ := twoServers(t)
	first := begin(t, t.Context(), db)
	const n = 20
	began := make(chan int, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Go(func() {
			tx, err := db.BeginTx(t.Context(), nil)
			if err != nil {
				t.Error(err)
				return
			}
			began <- i
			_ = tx.Rollback()
		})
		eventually(t, "the next one waits", func() bool { return db.PoolStats().Waiting() == int64(i+1) })
		time.Sleep(2 * time.Millisecond) // from the count to the queue
	}
	_ = first.Rollback()
	wg.Wait()
	close(began)
	want := 0
	for got := range began {
		if got != want {
			t.Fatalf("number %d began as number %d", got, want)
		}
		want++
	}
}

// However many collections wait, a person's write is behind one of them only.
func TestBackgroundWritersLetOthersPass(t *testing.T) {
	db, _ := twoServers(t)
	first := begin(t, t.Context(), db)
	const n = 20
	began := make(chan bool, n+1)
	var wg sync.WaitGroup
	write := func(ctx context.Context, person bool) {
		wg.Go(func() {
			tx, err := db.BeginTx(ctx, nil)
			if err != nil {
				t.Error(err)
				return
			}
			began <- person
			_ = tx.Rollback()
		})
	}
	for range n {
		write(InBackground(t.Context()), false)
	}
	eventually(t, "all wait", func() bool { return db.PoolStats().Waiting() == n })
	time.Sleep(20 * time.Millisecond) // from the count to the queue
	write(t.Context(), true)
	eventually(t, "the person waits", func() bool { return db.PoolStats().Waiting() == n+1 })
	time.Sleep(20 * time.Millisecond)
	_ = first.Rollback()
	wg.Wait()
	for before := 0; ; before++ {
		if <-began {
			if before > 2 { // the one that has begun, and the one in the queue
				t.Errorf("%d collections came first", before)
			}
			return
		}
	}
}

// A server that always has people waiting stores the inventories all the same.
func TestBackgroundWritersDoNotStarve(t *testing.T) {
	db, _ := twoServers(t)
	stop := make(chan struct{})
	var people sync.WaitGroup
	defer people.Wait()
	defer close(stop)
	for range 5 {
		people.Go(func() {
			for {
				select {
				case <-stop:
					return
				default:
				}
				tx, err := db.BeginTx(t.Context(), nil)
				if err != nil {
					t.Error(err)
					return
				}
				time.Sleep(time.Millisecond)
				_ = tx.Rollback()
			}
		})
	}
	eventually(t, "people wait", func() bool { return db.PoolStats().Waiting() >= 3 })
	ctx, cancel := context.WithTimeout(InBackground(t.Context()), 20*time.Second)
	defer cancel()
	for i := range 50 {
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			t.Fatalf("inventory %d never had its turn: %v", i, err)
		}
		_ = tx.Rollback()
	}
}

// Who gives up while waiting leaves its line, and those behind it go on.
func TestWritersThatGiveUpLeaveTheLine(t *testing.T) {
	db, _ := twoServers(t)
	for _, all := range []func(context.Context) context.Context{
		func(ctx context.Context) context.Context { return ctx }, InBackground,
	} {
		first := begin(t, t.Context(), db)
		gone, leave := context.WithCancel(all(t.Context()))
		var left, stayed sync.WaitGroup
		wait := func(wg *sync.WaitGroup, ctx context.Context, ok bool) { //nolint:revive // the group first, as with Go
			n := db.PoolStats().Waiting()
			wg.Go(func() {
				tx, err := db.BeginTx(ctx, nil)
				if (err == nil) != ok {
					t.Errorf("error %v, want one: %v", err, !ok)
				}
				if err == nil {
					_ = tx.Rollback()
				}
			})
			eventually(t, "it waits", func() bool { return db.PoolStats().Waiting() > n })
			time.Sleep(2 * time.Millisecond)
		}
		// The first of a line, one in the middle, and others between them.
		for range 3 {
			wait(&left, gone, false)
			wait(&stayed, all(t.Context()), true)
		}
		leave()
		left.Wait() // while the lock is still held
		_ = first.Rollback()
		stayed.Wait()
		if n := db.PoolStats().Waiting(); n != 0 {
			t.Errorf("%d still wait", n)
		}
	}
}

// Each host that connects reports its plugins. With thousands of them at once
// that must not stand in line behind their inventories.
func TestReportedPluginsWaitForNoOtherWrite(t *testing.T) {
	db, _ := twoServers(t)
	defer func(tx *sql.Tx) { _ = tx.Rollback() }(begin(t, t.Context(), db))
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if err := db.HostPlugins().ReplaceReported(ctx, "h", nil, time.Now()); err != nil {
		t.Errorf("while another write goes on: %v", err)
	}
}
