package resumable

import (
	"context"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/plugincompat"
	"github.com/WangYihang/Platypus/internal/storage"
)

// addHost seeds a second approved host with a current agent in the
// fixture's project.
func (f *fixture) addHost(t *testing.T, name, agentID string) *storage.Host {
	t.Helper()
	ctx := context.Background()
	h, err := f.db.Hosts().Upsert(ctx, &storage.HostIdentity{
		ProjectID: f.project, MachineID: "m-" + name, Fingerprint: "fp-" + name, Hostname: name,
		SeenAt: time.Now(), AgentID: agentID, InitialApproval: storage.HostApprovalApproved,
	})
	if err != nil {
		t.Fatalf("host: %v", err)
	}
	if err := f.db.Hosts().SetAgentSupport(ctx, agentID, &plugincompat.Advertisement{
		Features: []string{plugincompat.FeatureContinuation},
	}); err != nil {
		t.Fatalf("agent support: %v", err)
	}
	return h
}

// Archiving a host cancels both its running and its waiting
// (agent-offline) jobs with the reason, and leaves other hosts' jobs
// alone. The waiting state must stay cancellable so #411 keeps
// working.
func TestRunner_CancelForHostCancelsRunningAndWaiting(t *testing.T) {
	t.Parallel()
	f := newFixture(t, 10)
	ctx := context.Background()
	other := f.addHost(t, "h2", "agent-2")

	running := f.start(t)
	f.step() // segment 1: running, waiting out its pause
	f.presence.set(f.agentID, false)
	waiting, err := f.r.Start(ctx, StartRequest{
		ProjectID: f.project, HostID: f.hostID, AgentID: f.agentID, PluginID: "com.example.scan", Method: "other",
	})
	if err != nil {
		t.Fatalf("start waiting: %v", err)
	}
	f.step() // agent offline: the due job parks as waiting
	untouched, err := f.r.Start(ctx, StartRequest{
		ProjectID: f.project, HostID: other.ID, AgentID: "agent-2", PluginID: "com.example.scan", Method: "scan",
	})
	if err != nil {
		t.Fatalf("start other host: %v", err)
	}
	if got := f.job(t, running.ID).State; got != storage.ResumableStateRunning {
		t.Fatalf("precondition: running job state = %s", got)
	}
	if got := f.job(t, waiting.ID).State; got != storage.ResumableStateWaiting {
		t.Fatalf("precondition: waiting job state = %s", got)
	}

	n, err := f.r.CancelForHost(ctx, f.hostID, ReasonHostArchived)
	if err != nil || n != 2 {
		t.Fatalf("CancelForHost = %d, %v; want 2", n, err)
	}
	for _, id := range []string{running.ID, waiting.ID} {
		got := f.job(t, id)
		if got.State != storage.ResumableStateCancelled || got.Error != "host archived" || got.FinishedAt == 0 {
			t.Fatalf("job %s after archive: %+v", id, got)
		}
	}
	if got := f.job(t, untouched.ID).State; got != storage.ResumableStateRunning {
		t.Fatalf("other host's job state = %s", got)
	}

	// The cancelled jobs never run again, even once the agent is back.
	f.presence.set(f.agentID, true)
	calls := len(f.inv.tokens())
	f.clock.Advance(time.Minute)
	f.step()
	for _, c := range f.inv.calls[calls:] {
		if c.AgentID == f.agentID {
			t.Fatalf("cancelled job ran a segment: %+v", c)
		}
	}
	if n, err := f.r.CancelForHost(ctx, f.hostID, ReasonHostArchived); err != nil || n != 0 {
		t.Fatalf("second CancelForHost = %d, %v; want 0", n, err)
	}
}

func TestRunner_CancelForHostAbortsInflightSegment(t *testing.T) {
	t.Parallel()
	f := newFixture(t, 5)
	f.inv.block = true
	f.inv.started = make(chan struct{}, 1)
	j := f.start(t)
	f.r.Tick(context.Background())
	<-f.inv.started
	if _, err := f.r.CancelForHost(context.Background(), f.hostID, ReasonHostArchived); err != nil {
		t.Fatalf("cancel: %v", err)
	}
	f.r.Wait() // returns because the segment's context was cancelled
	got := f.job(t, j.ID)
	if got.State != storage.ResumableStateCancelled || got.Error != "host archived" || got.Segments != 0 {
		t.Fatalf("state = %+v", got)
	}
}

// A project-wide schedule starts no job on an archived host, and a
// schedule pinned to an archived host's agent starts nothing.
func TestRunner_ScheduleSkipsArchivedHosts(t *testing.T) {
	t.Parallel()
	f := newFixture(t, 2)
	ctx := context.Background()
	gone := f.addHost(t, "h2", "agent-2")
	if err := f.db.Hosts().Archive(ctx, gone.ID, "u1", "decommissioned", f.clock.Now()); err != nil {
		t.Fatalf("archive: %v", err)
	}
	now := f.clock.Now().UnixMilli()
	for _, sc := range []*storage.ResumableJobSchedule{
		{ID: "all", ProjectID: f.project, PluginID: "com.example.scan", Method: "scan"},
		{ID: "pinned", ProjectID: f.project, AgentID: "agent-2", PluginID: "com.example.scan", Method: "other"},
	} {
		sc.RequestJSON, sc.Every, sc.Enabled, sc.NextRunAt, sc.CreatedAt = `{}`, storage.ScheduleEveryOnce, true, now, now
		if err := f.db.ResumableJobs().CreateSchedule(ctx, sc); err != nil {
			t.Fatalf("create schedule: %v", err)
		}
	}

	f.step()
	jobs, err := f.db.ResumableJobs().List(ctx, storage.AllHosts(), storage.ResumableJobFilter{ProjectID: f.project})
	if err != nil {
		t.Fatal(err)
	}
	if len(jobs) != 1 || jobs[0].HostID != f.hostID || jobs[0].ScheduleID != "all" {
		t.Fatalf("jobs = %+v, want one job on the live host", jobs)
	}
}
