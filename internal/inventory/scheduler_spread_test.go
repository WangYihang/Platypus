package inventory

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
)

// spreadRun runs a scheduler with one lane until all have started, and returns when
// each collection started after the first tick, and of which host. The hosts
// are due one after another, and all are overdue.
func spreadRun(t *testing.T, hosts int, l lane, takes time.Duration) (at []time.Duration, of []string) {
	t.Helper()
	db, _ := newInventoryTestDB(t)
	kind := l.kinds[0]
	var agents []string
	for i := range hosts {
		id := fmt.Sprintf("agent-%04d", i)
		h, err := db.Hosts().Upsert(t.Context(), &storage.HostIdentity{
			ProjectID: "p1", MachineID: id, Fingerprint: id, Hostname: id, OS: "linux", SeenAt: time.Now().UTC(),
		})
		if err != nil {
			t.Fatal(err)
		}
		setAgent(t, db, h, id)
		// A failed collection is due a fixed time after it.
		if err := db.InventoryStatuses().Record(t.Context(), h.ID, "p1", kind, storage.InventoryTriggerSchedule, int64(1000+i), "failed", nil); err != nil {
			t.Fatal(err)
		}
		agents = append(agents, id)
	}
	slices.Reverse(agents)
	type start struct {
		at time.Duration
		of string
	}
	starts := make(chan start, hosts)
	begin := time.Now()
	s := &Scheduler{
		db: db, settings: fixedInterval(time.Hour), logger: discardLogger(), tick: time.Minute,
		lanes: []lane{l}, now: time.Now, connected: func() []string { return agents },
		collect: func(ctx context.Context, h *storage.Host, kind, trigger string) error {
			starts <- start{time.Since(begin) - time.Minute, h.AgentID}
			time.Sleep(takes)
			return db.InventoryStatuses().Record(ctx, h.ID, h.ProjectID, kind, trigger, time.Now().Unix(), "", nil)
		},
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { s.Run(ctx); close(done) }()
	for range hosts {
		got := <-starts
		at, of = append(at, got.at), append(of, got.of)
	}
	cancel()
	<-done
	return at, of
}

// 60 collections that are due at once start one after another, the longest
// due first, and all within the tick.
func TestSchedulerSpreadsStarts(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		at, of := spreadRun(t, 60, lane{kinds: []string{storage.InventoryKindEnv}, concurrency: 40}, 5*time.Second)
		for i := range at {
			if want := time.Duration(i) * time.Second / 2; at[i] != want {
				t.Errorf("start %d after %s, want %s", i, at[i], want)
			}
		}
		if !slices.IsSorted(of) {
			t.Errorf("started in the order %v", of)
		}
	})
}

// With more than there is time for, nothing waits but for a free place.
func TestSchedulerSpread_ManyAreNotSlower(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		at, _ := spreadRun(t, 160, lane{kinds: []string{storage.InventoryKindEnv}, concurrency: 4}, time.Second)
		if last := at[len(at)-1]; last > 40*time.Second {
			t.Errorf("the last of 160 started after %s, four at once need 39 s", last)
		}
	})
}

// What is collected sooner starts at once.
func TestSchedulerSpread_NotSooner(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		db, host := newInventoryTestDB(t)
		setAgent(t, db, host, "agent-a")
		raiseLogin(t, db, time.Now(), "203.0.113.9", host)
		s := newSoonerScheduler(db, time.Now(), "agent-a")
		s.tick, s.now = time.Minute, time.Now
		begin := time.Now()
		at := make(chan time.Duration, 100)
		s.collect = func(_ context.Context, _ *storage.Host, _, trigger string) error {
			if trigger == storage.InventoryTriggerAlert {
				at <- time.Since(begin)
			}
			return nil
		}
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan struct{})
		go func() { s.Run(ctx); close(done) }()
		for range SoonerKinds {
			if got := <-at; got != time.Minute {
				t.Errorf("started after %s", got)
			}
		}
		cancel()
		<-done
	})
}
