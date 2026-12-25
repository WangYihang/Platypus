package storage

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// openQueued opens a database whose busy_timeout is shorter than the
// writers in TestSQLiteWritersQueue take together, so that some fail unless
// they queue. A reader can take the write lock for a moment too, so it is
// not zero.
func openQueued(t *testing.T) *sql.DB {
	t.Helper()
	dsn := strings.Replace(buildDSN(filepath.Join(t.TempDir(), "q.db")), "busy_timeout(5000)", "busy_timeout(150)", 1)
	c, err := newSQLiteConnector(dsn, nil)
	if err != nil {
		t.Fatal(err)
	}
	db := sql.OpenDB(c)
	t.Cleanup(func() { _ = db.Close() })
	if _, err := db.Exec(`CREATE TABLE t (id INTEGER PRIMARY KEY, n INTEGER)`); err != nil {
		t.Fatal(err)
	}
	return db
}

// Writers wait for each other, whichever way they write.
func TestSQLiteWritersQueue(t *testing.T) {
	db := openQueued(t)
	ways := []func() error{
		func() error { _, err := db.Exec(`INSERT INTO t (n) VALUES (1)`); return err },
		func() error { return db.QueryRow(`INSERT INTO t (n) VALUES (1) RETURNING id`).Scan(new(int)) },
		func() error {
			tx, err := db.Begin()
			if err != nil {
				return err
			}
			defer func() { _ = tx.Rollback() }()
			if err := tx.QueryRow(`INSERT INTO t (n) VALUES (1) RETURNING id`).Scan(new(int)); err != nil {
				return err
			}
			time.Sleep(20 * time.Millisecond)
			return tx.Commit()
		},
	}
	var wg sync.WaitGroup
	for i := range 90 {
		wg.Go(func() {
			if err := ways[i%len(ways)](); err != nil {
				t.Errorf("way %d: %v", i%len(ways), err)
			}
		})
	}
	wg.Wait()
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM t`).Scan(&n); err != nil || n != 90 {
		t.Errorf("%d rows, %v; want 90", n, err)
	}
}

// Reads do not wait for a writer, a write waits no longer than its
// context, and a transaction that is given up lets the next one in.
func TestSQLiteWriterHoldsUpWritesOnly(t *testing.T) {
	db := openQueued(t)
	ctx, giveUp := context.WithCancel(t.Context())
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(`INSERT INTO t (n) VALUES (1)`); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM t`).Scan(new(int)); err != nil {
		t.Errorf("read beside a writer: %v", err)
	}
	read, err := db.BeginTx(t.Context(), &sql.TxOptions{ReadOnly: true})
	if err != nil {
		t.Fatalf("read transaction beside a writer: %v", err)
	}
	_ = read.Rollback()
	short, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	if _, err := db.ExecContext(short, `INSERT INTO t (n) VALUES (2)`); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("second writer: %v, want its deadline", err)
	}
	giveUp()
	if _, err := db.Exec(`INSERT INTO t (n) VALUES (3)`); err != nil {
		t.Errorf("after the first gave up: %v", err)
	}
}
