package activity

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/storage/pgtest"
)

func TestMain(m *testing.M) { pgtest.Main(m) }

// store fails as often as fails says, or while down, and takes no row "bad".
type store struct {
	mu           sync.Mutex
	fails, tries int
	down         atomic.Bool
	rows         []string
}

func (s *store) write(_ context.Context, ev *storage.Activity) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tries++
	switch {
	case ev.Action == "bad":
		return fmt.Errorf("%w: bad", storage.ErrRefused)
	case s.down.Load():
		return errors.New("connection refused")
	case s.fails > 0:
		s.fails--
		return context.DeadlineExceeded
	}
	s.rows = append(s.rows, ev.Action)
	return nil
}

func (s *store) want(t *testing.T, rows string) {
	t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	if got := strings.Join(s.rows, " "); got != rows {
		t.Errorf("rows %q, want %q", got, rows)
	}
}

func record(r *Recorder, actions ...string) {
	for _, a := range actions {
		r.Record(Input{Category: storage.CategoryAgent, Action: a, ActorUser: "lina", TargetLabel: "web-1", FullCommand: "secret"})
	}
}

func TestARowIsTriedAgain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := &store{fails: 8}
		r := start(s.write, 10, tryFor)
		record(r, "a", "b")
		time.Sleep(16299 * time.Millisecond) // pauses of 0.1 0.2 0.4 0.8 1.6 3.2 5 5 s
		synctest.Wait()
		s.want(t, "")
		time.Sleep(time.Millisecond)
		synctest.Wait()
		s.want(t, "a b")
		r.Close()
	})
}

// logged keeps what goes to the server's log.
func logged(t *testing.T) (lines func() string) {
	var b bytes.Buffer
	old := log.L
	log.L = slog.New(slog.NewJSONHandler(&b, nil))
	t.Cleanup(func() { log.L = old })
	return b.String
}

// While the database is away the queue fills. Then a caller waits a little and
// their row is lost by name; what is queued comes in order.
func TestTheDatabaseIsAwayAndComesBack(t *testing.T) {
	lines := logged(t)
	synctest.Test(t, func(t *testing.T) {
		s := &store{}
		s.down.Store(true)
		r := start(s.write, 2, tryFor)
		record(r, "a")
		synctest.Wait() // the writer has it
		began := time.Now()
		record(r, "b", "c")
		if took := time.Since(began); took != 0 {
			t.Errorf("callers waited %s for a queue with room", took)
		}
		record(r, "d")
		if took := time.Since(began); took != queueWait {
			t.Errorf("the caller waited %s", took)
		}
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		r.RecordWithContext(ctx, Input{Category: storage.CategoryAgent, Action: "e"})
		if took := time.Since(began); took != queueWait+time.Second {
			t.Errorf("the caller with a second waited %s", took)
		}
		s.down.Store(false)
		time.Sleep(longestPause)
		synctest.Wait()
		record(r, "f")
		r.Close()
		s.want(t, "a b c f")
	})
	got := lines()
	if strings.Count(got, "activity.lost") != 2 || strings.Contains(got, "secret") {
		t.Error(got)
	}
	for _, want := range []string{"queue_full", `"action":"d"`, "web-1", "lina"} {
		if !strings.Contains(got, want) {
			t.Errorf("no %s in %s", want, got)
		}
	}
}

func TestARefusedRowHoldsNobodyBack(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := &store{}
		r := start(s.write, 10, tryFor)
		began := time.Now()
		record(r, "a", "bad", "b")
		r.Close()
		s.want(t, "a b")
		if s.tries != 3 || time.Since(began) != 0 {
			t.Errorf("%d tries in %s", s.tries, time.Since(began))
		}
	})
}

// The end of the server is no reason to lose rows, as long as there is time.
func TestTheServerEndsWhileTheDatabaseIsAway(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := &store{}
		s.down.Store(true)
		r := start(s.write, 10, tryFor)
		record(r, "a", "b")
		time.AfterFunc(3*time.Second, func() { s.down.Store(false) })
		ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
		defer cancel()
		r.CloseWithin(ctx)
		s.want(t, "a b")

		s.down.Store(true)
		r = start(s.write, 10, tryFor)
		record(r, "c")
		r.CloseWithin(ctx) // has ended by now, or soon
		s.want(t, "a b")
	})
}

func TestARealLock(t *testing.T) {
	open, where, lock := storage.Open, filepath.Join(t.TempDir(), "platypus.db"), `DELETE FROM activities`
	if pgtest.Enabled() {
		open, where, lock = storage.OpenURL, pgtest.NewDatabase(t, ""), `LOCK TABLE activities`
	}
	var dbs [2]*storage.DB // as two servers have them
	for i := range dbs {
		db, err := open(where)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = db.Close() })
		dbs[i] = db
	}
	other, err := dbs[0].BeginTx(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = other.Rollback() }()
	if _, err := other.Exec(lock); err != nil {
		t.Fatal(err)
	}
	failed := make(chan error, 100)
	r := start(func(ctx context.Context, ev *storage.Activity) error {
		err := dbs[1].Activities().Record(ctx, ev)
		if err != nil {
			failed <- err
		}
		return err
	}, 10, 100*time.Millisecond)
	record(r, "a", "b")
	for range 2 {
		if err := <-failed; storage.IsRefused(err) {
			t.Fatalf("a lock counts as a refusal: %v", err)
		}
	}
	if err := other.Rollback(); err != nil {
		t.Fatal(err)
	}
	r.Close()
	rows, _, err := dbs[0].Activities().List(t.Context(), storage.AllHosts(), storage.ActivityFilter{})
	if err != nil || len(rows) != 2 || rows[0].Action != "b" || rows[1].Action != "a" {
		t.Errorf("%d rows, %v", len(rows), err)
	}
}
