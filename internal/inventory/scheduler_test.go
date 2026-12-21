package inventory

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/storage"
)

func TestNextRun(t *testing.T) {
	const day = 24 * time.Hour
	if got := NextRun(nil, "h", "environment", day); got != 0 {
		t.Fatalf("never collected = %d; want 0", got)
	}
	ok := &storage.InventoryStatus{LastAttemptUnix: 1000, LastSuccessUnix: 1000}
	got := NextRun(ok, "h", "environment", day)
	if got < 1000+86400 || got >= 1000+86400+8640 {
		t.Fatalf("after success = %d; want within a tenth of a day after 1000+1d", got)
	}
	if got != NextRun(ok, "h", "environment", day) {
		t.Fatal("jitter is not stable")
	}
	for failures, want := range map[int]int64{1: 300, 2: 600, 3: 1200, 20: 86400} {
		st := &storage.InventoryStatus{LastAttemptUnix: 1000, LastSuccessUnix: 10, ConsecutiveFailures: failures}
		if got := NextRun(st, "h", "environment", day); got != 1000+want {
			t.Errorf("%d failures: next = %d; want %d", failures, got, 1000+want)
		}
	}
	// A short interval caps the backoff.
	st := &storage.InventoryStatus{LastAttemptUnix: 1000, ConsecutiveFailures: 5}
	if got := NextRun(st, "h", "environment", time.Minute); got != 1060 {
		t.Fatalf("capped backoff = %d; want 1060", got)
	}
}

type fixedInterval time.Duration

func (f fixedInterval) InventoryScheduleInterval() time.Duration { return time.Duration(f) }

func setAgent(t *testing.T, db *storage.DB, host *storage.Host, agentID string) {
	t.Helper()
	host.AgentID = agentID
	if _, err := db.ExecContext(context.Background(), `UPDATE hosts SET agent_id = ? WHERE id = ?`, agentID, host.ID); err != nil {
		t.Fatal(err)
	}
}

func TestSchedulerSweep(t *testing.T) {
	db, host := newInventoryTestDB(t)
	ctx := context.Background()
	setAgent(t, db, host, "agent-a")
	now := time.Unix(2_000_000_000, 0)

	var mu sync.Mutex
	ran := map[string]int{}
	s := &Scheduler{
		db: db, settings: fixedInterval(24 * time.Hour), logger: discardLogger(),
		concurrency: 2, now: func() time.Time { return now },
		connected: func() []string { return []string{"agent-a", "agent-unknown"} },
		collect: func(_ context.Context, h *storage.Host, kind string) error {
			mu.Lock()
			ran[kind]++
			mu.Unlock()
			return db.InventoryStatuses().Record(ctx, h.ID, h.ProjectID, kind, storage.InventoryTriggerSchedule, now.Unix(), "", nil)
		},
	}
	if n := s.Sweep(ctx); n != 2 || ran[storage.InventoryKindEnv] != 1 || ran[storage.InventoryKindHistory] != 1 {
		t.Fatalf("first sweep ran %d %v; want both kinds", n, ran)
	}
	if n := s.Sweep(ctx); n != 0 {
		t.Fatalf("second sweep ran %d; nothing is due", n)
	}
	now = now.Add(27 * time.Hour)
	// History collection switched off for the project.
	if err := db.InventoryPolicies().Put(ctx, &storage.InventoryPolicy{
		ProjectID: host.ProjectID, Mode: storage.InventoryModeFull, UpdatedAtUnix: 1, Skip: map[string]bool{storage.InventoryKindHistory: true},
	}); err != nil {
		t.Fatal(err)
	}
	if n := s.Sweep(ctx); n != 1 || ran[storage.InventoryKindEnv] != 2 || ran[storage.InventoryKindHistory] != 1 {
		t.Fatalf("third sweep ran %d %v; want env only", n, ran)
	}
	now = now.Add(27 * time.Hour)
	s.settings = fixedInterval(0)
	if n := s.Sweep(ctx); n != 0 {
		t.Fatalf("scheduling off: ran %d", n)
	}
}

func TestSchedulerBoundsConcurrency(t *testing.T) {
	db, _ := newInventoryTestDB(t)
	ctx := context.Background()
	var agents []string
	for i := range 6 {
		h, err := db.Hosts().Upsert(ctx, &storage.HostIdentity{
			ProjectID: "p1", MachineID: fmt.Sprintf("m-%d", i), Fingerprint: fmt.Sprintf("fp-%d", i),
			Hostname: fmt.Sprintf("h%d", i), OS: "linux", SeenAt: time.Now().UTC(),
		})
		if err != nil {
			t.Fatal(err)
		}
		setAgent(t, db, h, fmt.Sprintf("agent-%d", i))
		agents = append(agents, h.AgentID)
	}
	var inFlight, peak atomic.Int32
	s := &Scheduler{
		db: db, settings: fixedInterval(time.Hour), logger: discardLogger(),
		concurrency: 3, now: time.Now,
		connected: func() []string { return agents },
		collect: func(context.Context, *storage.Host, string) error {
			n := inFlight.Add(1)
			for {
				p := peak.Load()
				if n <= p || peak.CompareAndSwap(p, n) {
					break
				}
			}
			time.Sleep(20 * time.Millisecond)
			inFlight.Add(-1)
			return errors.New("plugin_not_installed")
		},
	}
	if n := s.Sweep(ctx); n != 12 {
		t.Fatalf("ran %d; want 12", n)
	}
	if p := peak.Load(); p > 3 || p < 2 {
		t.Fatalf("peak concurrency = %d; want at most 3", p)
	}
}

func TestRefreshRecordsStatus(t *testing.T) {
	db, host := newInventoryTestDB(t)
	ctx := context.Background()
	// No agent: offline, nothing recorded.
	if err := Refresh(ctx, nil, db, host, storage.InventoryKindEnv, storage.InventoryTriggerManual); !errors.Is(err, ErrNoAgent) {
		t.Fatalf("err = %v; want ErrNoAgent", err)
	}
	if got, _ := db.InventoryStatuses().ListByHost(ctx, host.ID); len(got) != 0 {
		t.Fatalf("offline attempt recorded: %v", got)
	}
	// Agent registered but not connected: offline too.
	setAgent(t, db, host, "agent-gone")
	err := Refresh(ctx, core.NewAgentLinkService(), db, host, storage.InventoryKindHistory, storage.InventoryTriggerManual)
	if !Offline(err) {
		t.Fatalf("err = %v; want offline", err)
	}
	if got, _ := db.InventoryStatuses().ListByHost(ctx, host.ID); len(got) != 0 {
		t.Fatalf("offline attempt recorded: %v", got)
	}
}

func discardLogger() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }
