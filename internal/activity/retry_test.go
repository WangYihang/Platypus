package activity

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/storage/pgtest"
	"github.com/WangYihang/Platypus/internal/user"
)

func TestMain(m *testing.M) { pgtest.Main(m) }

// store fails as often as fails says, or while down, and takes no row "bad".
type store struct {
	mu           sync.Mutex
	fails, tries int
	down         atomic.Bool
	rows         []string
}

func (s *store) write(_ context.Context, evs []*storage.Activity) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tries++
	var rows []string
	for _, ev := range evs {
		if ev.Action == "bad" {
			return fmt.Errorf("%w: bad", storage.ErrRefused)
		}
		rows = append(rows, ev.Action)
	}
	switch {
	case s.down.Load():
		return errors.New("connection refused")
	case s.fails > 0:
		s.fails--
		return context.DeadlineExceeded
	}
	s.rows = append(s.rows, rows...)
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
		if time.Since(began) != 0 {
			t.Errorf("it took %s", time.Since(began))
		}
	})
}

// With hundreds of hosts at work a turn at the database takes long. What waits
// goes with one, or a stop has no time for all.
func TestWhatWaitsIsWrittenTogether(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := &store{}
		r := start(func(ctx context.Context, evs []*storage.Activity) error {
			time.Sleep(time.Duration(len(evs)) * 40 * time.Millisecond) // two round trips for a row
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return s.write(ctx, evs)
		}, activityQueueCap, tryFor)
		want := make([]string, 2*atOnce+1)
		for i := range want {
			want[i] = fmt.Sprint(i)
		}
		record(r, want[0])
		synctest.Wait() // the writer has it
		record(r, want[1:]...)
		r.Close()
		s.want(t, strings.Join(want, " "))
		if s.tries != 3 {
			t.Errorf("%d turns for %d rows", s.tries, len(want))
		}
	})
}

// slowRow lets every write with a row "slow" run into its limit.
func slowRow(s *store) func(context.Context, []*storage.Activity) error {
	return func(ctx context.Context, evs []*storage.Activity) error {
		for _, ev := range evs {
			if ev.Action == "slow" {
				<-ctx.Done()
				return ctx.Err()
			}
		}
		return s.write(ctx, evs)
	}
}

func TestASlowRowHoldsNobodyBack(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := &store{}
		r := start(slowRow(s), activityQueueCap, tryFor)
		record(r, "a", "slow", "b")
		time.Sleep(15 * time.Second)
		s.want(t, "a b")
		record(r, "c") // while it is tried again
		time.Sleep(15 * time.Second)
		s.want(t, "a b c")
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		r.CloseWithin(ctx)
	})
}

// A stop has 35 s.
func TestASlowRowAmongManyInAStop(t *testing.T) {
	for _, at := range []int{0, 1, 100, atOnce - 1} {
		synctest.Test(t, func(t *testing.T) {
			s := &store{}
			r := start(slowRow(s), activityQueueCap, tryFor)
			evs := make([]string, atOnce)
			for i := range evs {
				evs[i] = fmt.Sprint(i)
			}
			evs[at] = "slow"
			for _, a := range evs {
				r.queue <- &storage.Activity{Action: a}
			}
			ctx, cancel := context.WithTimeout(t.Context(), 35*time.Second)
			defer cancel()
			r.CloseWithin(ctx)
			s.want(t, strings.Join(slices.Delete(evs, at, at+1), " "))
		})
	}
}

// While the database is away one row at a time asks for it.
func TestManyRowsWaitForTheDatabase(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := &store{}
		s.down.Store(true)
		r := start(s.write, activityQueueCap, tryFor)
		want := make([]string, atOnce)
		for i := range want {
			want[i] = fmt.Sprint(i)
		}
		record(r, want...)
		time.Sleep(time.Minute)
		synctest.Wait()
		if s.tries > 18 { // 6 in the first 6 s, then one each 5 s
			t.Errorf("%d tries in a minute", s.tries)
		}
		s.down.Store(false)
		r.Close()
		s.want(t, strings.Join(want, " "))
	})
}

func TestFlushWaitsForTheRows(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := &store{fails: 3}
		r := start(s.write, 10, tryFor)
		record(r, "a", "bad", "b")
		began := time.Now()
		ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
		defer cancel()
		if r.Flush(ctx); time.Since(began) != 200*time.Millisecond {
			t.Errorf("without the rows it took %s", time.Since(began))
		}
		r.Flush(t.Context())
		s.want(t, "a b")
		r.Close()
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

// The lock opens right when the time of the first try is up. The row and what
// channels are told of it come together then, each once.
func TestARealLock(t *testing.T) {
	t.Setenv("PLATYPUS_CA_KEK", strings.Repeat("ab", 32)) // what a channel has is sealed
	open, where, lock := storage.Open, filepath.Join(t.TempDir(), "platypus.db"), `DELETE FROM activities`
	if pgtest.Enabled() {
		open, where, lock = storage.OpenURL, pgtest.NewDatabase(t, ""), `LOCK TABLE activities`
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	var dbs [2]*storage.DB // as two servers have them
	for i := range dbs {
		db, err := open(where)
		must(err)
		t.Cleanup(func() { _ = db.Close() })
		dbs[i] = db
	}
	must(dbs[0].Users().Create(t.Context(), &user.User{ID: "u", Username: "lina", PasswordHash: "x", Role: "admin"}))
	project := &storage.Project{ID: "p", Name: "p", Slug: "p", CreatedBy: "u"}
	must(dbs[0].Projects().Create(t.Context(), project))
	must(dbs[0].Alerts().CreateChannel(t.Context(), &storage.AlertChannel{
		ID: "c", ProjectID: "p", Name: "c", Kind: "json", Enabled: true, Events: []string{storage.EventTerminalOpened},
	}, nil, 10, "u", time.Now()))
	other, err := dbs[0].BeginTx(t.Context(), nil)
	must(err)
	defer func() { _ = other.Rollback() }()
	_, err = other.Exec(lock)
	must(err)

	var tries []error
	r := start(func(ctx context.Context, evs []*storage.Activity) error {
		context.AfterFunc(ctx, func() { _ = other.Rollback() })
		err := dbs[1].Activities().RecordAll(ctx, evs)
		tries = append(tries, err)
		return err
	}, 10, 100*time.Millisecond)
	r.Record(Input{Category: storage.CategorySession, Action: "shell.open", ProjectID: &project.ID})
	record(r, "after")
	r.Close()

	if len(tries) < 2 || tries[0] == nil || storage.IsRefused(tries[0]) {
		t.Errorf("tries: %v", tries)
	}
	rows, _, err := dbs[0].Activities().List(t.Context(), storage.AllHosts(), storage.ActivityFilter{})
	must(err)
	if len(rows) != 2 || rows[0].Action != "after" || rows[1].Action != "shell.open" {
		t.Errorf("%d rows", len(rows))
	}
	told := 0
	must(dbs[0].QueryRow(`SELECT COUNT(*) FROM event_notices WHERE event = ?`, storage.EventTerminalOpened).Scan(&told))
	if told != 1 {
		t.Errorf("channels are told %d times", told)
	}
}
