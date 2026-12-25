package storage

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
)

// The state begins with the first write that fails and ends when small writes
// work and no other has failed for a while.
func TestSaving(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		full := fmt.Errorf("write: %w", &pgconn.PgError{Code: "53100"})
		var isFull atomic.Bool
		s := newSaving()
		_ = s.noted(full) // before the database is open
		s.try = func(context.Context) error {
			if isFull.Load() {
				return s.noted(full)
			}
			return nil
		}
		db := &DB{saving: s}
		want := func(what string, p SaveProblem) {
			t.Helper()
			synctest.Wait()
			if got := db.Saving(); got.Problem != p {
				t.Fatalf("%s: %q, want %q", what, got.Problem, p)
			}
		}
		_ = s.noted(errors.New("another error"))
		_ = s.noted(&pgconn.PgError{Code: "23505"})
		want("at first", "")

		isFull.Store(true)
		if err := s.noted(full); !errors.Is(err, full) {
			t.Fatalf("the error became %v", err)
		}
		want("full", SaveDiskFull)
		time.Sleep(time.Hour)
		want("still full", SaveDiskFull)

		isFull.Store(false)
		for range 5 { // only the small writes work
			time.Sleep(saveCalm / 2)
			_ = s.noted(full)
			want("near the limit", SaveDiskFull)
		}
		time.Sleep(saveCalm + 2*saveTryEvery)
		want("with room", "")
		if since := time.Since(s.lastFailure()); since < saveCalm {
			t.Errorf("over %v after a failure", since)
		}
	})
}

// A SQLite file at its largest size answers as a full disk does.
func TestSavingSQLiteFull(t *testing.T) {
	db, err := Open(t.TempDir() + "/full.db")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	db.LimitConnections(1)
	if _, err := db.Exec(`PRAGMA max_page_count = 1`); err != nil {
		t.Fatal(err)
	}
	err = db.SetState(t.Context(), "large", string(make([]byte, 1<<20)))
	if SaveProblemOf(err) != SaveDiskFull || db.Saving().Problem != SaveDiskFull {
		t.Errorf("the write failed with %v, and the server says %q", err, db.Saving().Problem)
	}
}
