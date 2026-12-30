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
	"github.com/WangYihang/Platypus/internal/plugincompat"
	"github.com/WangYihang/Platypus/internal/storage"
)

func TestNextRun(t *testing.T) {
	const day = 24 * time.Hour
	if got := NextRun(nil, "h", "environment", day); got != 0 {
		t.Fatalf("never collected = %d; want 0", got)
	}
	ok := &storage.InventoryStatus{LastAttemptUnix: 1000, LastSuccessUnix: 1000}
	got := NextRun(ok, "h", "environment", day)
	if got < 1000+8640 || got >= 1000+8640+86400 {
		t.Fatalf("after success = %d; want the turn after a tenth of a day", got)
	}
	// A turn taken late does not move the next one.
	late := &storage.InventoryStatus{LastAttemptUnix: got + 7000, LastSuccessUnix: got + 7000}
	if next := NextRun(late, "h", "environment", day); next != got+86400 {
		t.Fatalf("after a late turn at %d: %d; want a day after the turn", got+7000, next)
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
func (f fixedInterval) InventoryAccessInterval() time.Duration   { return time.Duration(f) }
func (f fixedInterval) InventoryServicesInterval() time.Duration { return time.Duration(f) }

type twoIntervals struct{ all, access time.Duration }

func (i twoIntervals) InventoryScheduleInterval() time.Duration { return i.all }
func (i twoIntervals) InventoryAccessInterval() time.Duration   { return i.access }
func (i twoIntervals) InventoryServicesInterval() time.Duration { return i.access }

func TestInterval(t *testing.T) {
	for _, tc := range []struct {
		s         twoIntervals
		env, auth time.Duration
	}{
		{twoIntervals{24 * time.Hour, time.Hour}, 24 * time.Hour, time.Hour},
		{twoIntervals{24 * time.Hour, 0}, 24 * time.Hour, 0},
		// Whoever turned the schedule off wants nothing collected.
		{twoIntervals{0, time.Hour}, 0, 0},
	} {
		if env, auth := Interval(tc.s, storage.InventoryKindEnv), Interval(tc.s, storage.InventoryKindAuthEvents); env != tc.env || auth != tc.auth {
			t.Errorf("%+v: environment %v, logins %v; want %v, %v", tc.s, env, auth, tc.env, tc.auth)
		}
		if ports := Interval(tc.s, storage.InventoryKindNetworkSecurity); ports != tc.auth {
			t.Errorf("%+v: ports %v, want %v", tc.s, ports, tc.auth)
		}
	}
}

// However the hosts connected, their turns are spread over the interval.
func TestTurnsAreSpread(t *testing.T) {
	const hosts = 5000
	last := &storage.InventoryStatus{LastAttemptUnix: 2_000_000_000, LastSuccessUnix: 2_000_000_000}
	perMinute := map[int64]int{}
	for i := range hosts {
		for _, kind := range []string{storage.InventoryKindSSHAudit, storage.InventoryKindAuthEvents} {
			perMinute[NextRun(last, fmt.Sprintf("host-%d", i), kind, time.Hour)/60]++
		}
	}
	for minute, n := range perMinute {
		if n > 2*2*hosts/60 {
			t.Errorf("%d collections in minute %d, the average is %d", n, minute, 2*hosts/60)
		}
	}
	if len(perMinute) < 60 {
		t.Errorf("the turns are in %d minutes, want the whole hour", len(perMinute))
	}
}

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
	addBackupCheck(t, db, &storage.BackupCheck{Path: "/backup/*"})
	now := time.Unix(2_000_000_000, 0)

	var mu sync.Mutex
	ran := map[string]int{}
	s := &Scheduler{
		db: db, settings: fixedInterval(24 * time.Hour), logger: discardLogger(),
		lanes: lanes(), now: func() time.Time { return now },
		connected: func() []string { return []string{"agent-a", "agent-unknown"} },
		collect: func(_ context.Context, h *storage.Host, kind, trigger string) error {
			mu.Lock()
			ran[kind]++
			mu.Unlock()
			return db.InventoryStatuses().Record(ctx, h.ID, h.ProjectID, kind, trigger, now.Unix(), "", nil)
		},
	}
	if n := s.Sweep(ctx); n != len(defaultKinds) || len(ran) != n {
		t.Fatalf("first sweep ran %d %v; want every kind once", n, ran)
	}
	if n := s.Sweep(ctx); n != 0 {
		t.Fatalf("second sweep ran %d; nothing is due", n)
	}
	// Set to look only since: what it refuses is not asked again.
	now = now.Add(27 * time.Hour)
	set := func(features ...string) {
		if err := db.Hosts().SetAgentSupport(ctx, "agent-a", &plugincompat.Advertisement{Features: features}); err != nil {
			t.Fatal(err)
		}
	}
	set(plugincompat.FeatureLookOnly)
	if n := s.Sweep(ctx); n != len(defaultKinds)-3 || ran[storage.InventoryKindEnv] != 1 || ran[storage.InventoryKindHistory] != 1 || ran[storage.InventoryKindFileIntegrity] != 1 {
		t.Fatalf("look only: ran %d %v; want all but environment, history and file integrity", n, ran)
	}
	set()
	if n := s.Sweep(ctx); n != 3 {
		t.Fatalf("no longer look only: ran %d %v; want the three that are due", n, ran)
	}
	now = now.Add(27 * time.Hour)
	// History collection switched off for the project.
	if err := db.InventoryPolicies().Put(ctx, &storage.InventoryPolicy{
		ProjectID: host.ProjectID, Mode: storage.InventoryModeFull, UpdatedAtUnix: 1, Skip: map[string]bool{storage.InventoryKindHistory: true, storage.InventoryKindNeighbours: true},
	}); err != nil {
		t.Fatal(err)
	}
	if n := s.Sweep(ctx); n != len(defaultKinds)-1 || ran[storage.InventoryKindEnv] != 3 || ran[storage.InventoryKindHistory] != 2 {
		t.Fatalf("third sweep ran %d %v; want all but history", n, ran)
	}
	// Logins and the SSH audit have an interval of their own.
	s.settings = twoIntervals{24 * time.Hour, time.Hour}
	now = now.Add(67 * time.Minute)
	if n := s.Sweep(ctx); n < 2 || ran[storage.InventoryKindSSHAudit] != 4 || ran[storage.InventoryKindAuthEvents] != 4 {
		t.Fatalf("an hour later ran %d %v; want the SSH audit and the logins again", n, ran)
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
	addBackupCheck(t, db, &storage.BackupCheck{Path: "/backup/*"})
	var inFlight, peak atomic.Int32
	s := &Scheduler{
		db: db, settings: fixedInterval(time.Hour), logger: discardLogger(),
		lanes: []lane{{kinds: Kinds, concurrency: 3}}, now: time.Now,
		connected: func() []string { return agents },
		collect: func(context.Context, *storage.Host, string, string) error {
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
	if n := s.Sweep(ctx); n != 6*len(defaultKinds) {
		t.Fatalf("ran %d; want every kind on 6 hosts", n)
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
