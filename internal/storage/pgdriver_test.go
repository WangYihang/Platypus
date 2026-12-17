package storage

import (
	"context"
	"database/sql"
	"testing"
)

// Write transactions take the advisory write lock (the counterpart of
// SQLite's BEGIN IMMEDIATE); read-only transactions and plain statements
// do not.
func TestPostgresWriteTxTakesAdvisoryLock(t *testing.T) {
	if !onPostgres() {
		t.Skip("PostgreSQL run only (PLATYPUS_TEST_DB=postgres)")
	}
	ctx := context.Background()
	db := openTestDB(t, "")
	held := func() int {
		t.Helper()
		var n int
		// A bigint advisory key shows as classid (high 32 bits) and
		// objid (low 32 bits) with objsubid 1.
		if err := db.QueryRowContext(ctx, `SELECT count(*) FROM pg_locks
			WHERE locktype = 'advisory' AND granted AND objsubid = 1
			  AND classid = ? AND objid = ? AND database = (SELECT oid FROM pg_database WHERE datname = current_database())`,
			pgWriteLockKey>>32, pgWriteLockKey&0xffffffff).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if n := held(); n != 0 {
		t.Fatalf("lock held with no transaction open: %d", n)
	}

	ro, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	if n := held(); n != 0 {
		t.Errorf("read-only transaction took the write lock")
	}
	_ = ro.Rollback()

	w, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if n := held(); n != 1 {
		t.Errorf("write transaction holds the lock %d times; want 1", n)
	}
	if err := w.Commit(); err != nil {
		t.Fatal(err)
	}
	if n := held(); n != 0 {
		t.Errorf("lock still held after commit")
	}
}

// Statements go through the wrapper: bool arguments land as 0/1 and
// times are stored truncated to the microsecond.
func TestPostgresDriverConvertsArguments(t *testing.T) {
	if !onPostgres() {
		t.Skip("PostgreSQL run only (PLATYPUS_TEST_DB=postgres)")
	}
	db := openTestDB(t, "")
	var flag int64
	if err := db.QueryRow(`SELECT CAST(? AS BIGINT) + CAST(? AS BIGINT)`, true, false).Scan(&flag); err != nil || flag != 1 {
		t.Fatalf("true + false = %d, %v; want 1", flag, err)
	}
}
