package operations

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/storage/storagetest"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// upgradeAgents registers agents whose upgrade streams are served by
// serve.
func upgradeAgents(t *testing.T, links *core.AgentLinkService, serve func(agentID string, stream io.ReadWriteCloser), agentIDs ...string) {
	t.Helper()
	for _, id := range agentIDs {
		links.Register(id, fakeStreamSession(t, func(_ *v2pb.StreamHeader, stream io.ReadWriteCloser) { serve(id, stream) }))
	}
}

func sendProgress(stream io.Writer, p *v2pb.UpgradeProgress) { _ = link.WriteFrame(stream, p) }

func itemOf(t *testing.T, b *UpgradeBatch, agentID string) UpgradeBatchItem {
	t.Helper()
	for _, it := range b.Items {
		if it.AgentID == agentID {
			return it
		}
	}
	t.Fatalf("no item for %s in %+v", agentID, b)
	return UpgradeBatchItem{}
}

// What an upgrade came to, in the task's words and in those of the
// upgrade routes: the agent exits (success), reports a failure, loses
// its link half-way (unknown: it may still finish), could not be asked,
// or was offline. Its progress shows while it runs, on every replica.
func TestUpgradeBatchOutcomes(t *testing.T) {
	f := newFixtureOn(t, storagetest.OpenDB(t))
	ctx := context.Background()
	rows := recordActivities(t, f.db)
	links := core.NewAgentLinkService()
	ids := map[string]string{}
	var agents []string
	for _, n := range []string{"ok", "fail", "cut", "closed", "off"} {
		ids[n] = mkTestHost(t, f, "A", n, "ag-"+n).AgentID
		agents = append(agents, ids[n])
	}
	release := make(chan struct{})
	upgradeAgents(t, links, func(id string, stream io.ReadWriteCloser) {
		sendProgress(stream, &v2pb.UpgradeProgress{Phase: v2pb.UpgradeProgress_PHASE_DOWNLOAD, BytesDone: 5, BytesTotal: 10, ResolvedVersion: "2.0.0"})
		<-release
		switch id {
		case ids["ok"]:
			sendProgress(stream, &v2pb.UpgradeProgress{Phase: v2pb.UpgradeProgress_PHASE_EXITING, ResolvedVersion: "2.0.0"})
		case ids["fail"]:
			sendProgress(stream, &v2pb.UpgradeProgress{Phase: v2pb.UpgradeProgress_PHASE_FAILED, ErrorCode: "signature_mismatch", ErrorMessage: "bad sig"})
		case ids["cut"]:
			sess, _ := links.Get(id)
			_ = sess.Close()
		}
	}, ids["ok"], ids["fail"], ids["cut"])
	closed := fakeStreamSession(t, func(*v2pb.StreamHeader, io.ReadWriteCloser) {})
	_ = closed.Close()
	links.Register(ids["closed"], closed)

	svc := newBulkServer(f.db, links, "s/1", "").svc
	started, err := svc.StartUpgradeBatch.Do(ctx, f.callers["admin"], &StartUpgradeBatchRequest{Project: "A", AgentIDs: agents, TargetVersion: "2.0.0"})
	if err != nil {
		t.Fatal(err)
	}
	if started.Done || started.Channel != "stable" || itemOf(t, started, ids["ok"]).State != UpgradeItemQueued ||
		itemOf(t, started, ids["off"]).State != UpgradeItemSkippedOffline {
		t.Errorf("started = %+v", started)
	}
	get := func(s *Service) *UpgradeBatch {
		t.Helper()
		b, err := s.GetUpgradeBatch.Do(ctx, f.callers["admin"], &GetUpgradeBatchRequest{Project: "A", BatchID: started.ID})
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	peer := New(Deps{DB: f.db})
	within(t, "progress on another replica", func() bool {
		b, n := get(peer), 0
		for _, it := range b.Items {
			if it.State == UpgradeItemRunning && it.Phase == "PHASE_DOWNLOAD" && it.BytesDone == 5 && it.BytesTotal == 10 && it.StartedAtMs != 0 {
				n++
			}
		}
		return n == 3
	})
	close(release)
	got := ended(t, f.db, started.ID)
	for n, want := range map[string][2]string{
		"ok":     {storage.BulkSucceeded, ""},
		"fail":   {storage.BulkFailed, bulkCodeAgentError},
		"cut":    {storage.BulkUnknown, bulkCodeNoReply},
		"closed": {storage.BulkFailed, bulkCodeNotSent},
		"off":    {storage.BulkOffline, ""},
	} {
		if h := got[ids[n]]; h.State != want[0] || h.Code != want[1] {
			t.Errorf("%s = %s/%s (%s), want %v", n, h.State, h.Code, h.Error, want)
		}
	}
	done := get(peer)
	if !done.Done || done.FinishedAtMs == 0 || done.TargetVersion != "2.0.0" {
		t.Errorf("batch = %+v", done)
	}
	for n, want := range map[string]UpgradeBatchItem{
		"ok":     {State: UpgradeItemExited, Phase: "PHASE_EXITING", ResolvedVersion: "2.0.0"},
		"fail":   {State: UpgradeItemFailed, Phase: "PHASE_FAILED", ErrorCode: "signature_mismatch", ErrorMessage: "bad sig"},
		"cut":    {State: UpgradeItemInProgress, Phase: "PHASE_DOWNLOAD", ResolvedVersion: "2.0.0", BytesDone: 5, BytesTotal: 10},
		"closed": {State: UpgradeItemFailed, ErrorCode: "stream_open_failed"},
		"off":    {State: UpgradeItemSkippedOffline, ErrorMessage: "agent not connected"},
	} {
		it := itemOf(t, done, ids[n])
		if n == "closed" {
			want.ErrorMessage = it.ErrorMessage
		}
		want.AgentID, want.HostID, want.Hostname, want.StartedAtMs, want.FinishedAtMs = it.AgentID, it.HostID, n, it.StartedAtMs, it.FinishedAtMs
		if it != want {
			t.Errorf("%s = %+v, want %+v", n, it, want)
		}
	}
	// The agent's own rows are there as for one upgrade; an agent that
	// was not asked has none.
	for _, action := range []string{"agent.upgrade.start", "agent.upgrade.end"} {
		if r := rows(action, 4); len(r) != 4 || r[0].ActorUser != f.callers["admin"].UserID || !strings.Contains(r[0].Meta, started.ID) {
			t.Errorf("%s rows = %+v", action, r)
		}
	}
	if r := rows("agent.upgrade.bulk", 1); len(r) != 1 || !strings.Contains(r[0].Meta, `"batch_id":"`+started.ID) || !strings.Contains(r[0].Meta, `"queued":"4"`) {
		t.Errorf("start row = %+v", r)
	}

	// The task's own routes show the same; a retry by default repeats
	// what failed or was offline.
	page, err := svc.ListBulkTaskHosts.Do(ctx, f.callers["admin"], &ListBulkTaskHostsRequest{
		BulkTaskRequest: BulkTaskRequest{Project: "A", ID: started.ID}, State: storage.BulkUnknown,
	})
	if err != nil || len(page.Hosts) != 1 || page.Hosts[0].Upgrade == nil || page.Hosts[0].Upgrade.Phase != "PHASE_DOWNLOAD" {
		t.Errorf("unknown hosts = %+v, %v", page, err)
	}
	again, err := svc.RetryBulkTask.Do(ctx, f.callers["admin"], &RetryBulkTaskRequest{BulkTaskRequest: BulkTaskRequest{Project: "A", ID: started.ID}})
	if err != nil {
		t.Fatal(err)
	}
	if again.RetryOf != started.ID || again.Kind != bulkKindAgentUpgrade || again.Hosts != 3 || again.Title != "2.0.0 (stable)" ||
		string(again.Request) != `{"target_version":"2.0.0","channel":"stable"}` {
		t.Errorf("retry = %+v", again)
	}
	ended(t, f.db, again.ID)
}

// An agent another batch is upgrading is busy: whether the batch is a
// task, on whichever replica, or one of a replica from before bulk tasks
// that still runs. The batches of old replicas are still found.
func TestUpgradeBatchBusy(t *testing.T) {
	f := newFixtureOn(t, storagetest.OpenDB(t))
	ctx := context.Background()
	links := core.NewAgentLinkService()
	release := make(chan struct{})
	hosts := threeHosts(t, f)
	ids := agentsOf(hosts)
	upgradeAgents(t, links, func(_ string, stream io.ReadWriteCloser) {
		<-release
		sendProgress(stream, &v2pb.UpgradeProgress{Phase: v2pb.UpgradeProgress_PHASE_EXITING})
	}, ids...)

	now := time.Now().UTC()
	since := now.Add(-time.Minute)
	for id, beat := range map[string]time.Time{"live": now, "dead": now.Add(-time.Hour)} {
		if err := f.db.Replicas().Heartbeat(ctx, storage.Replica{ID: id, BootID: "1", StartedAt: now.Add(-2 * time.Hour), HeartbeatAt: beat}); err != nil {
			t.Fatal(err)
		}
		old, _ := json.Marshal(UpgradeBatch{ID: "old-" + id, ProjectID: "A", Items: []UpgradeBatchItem{
			{AgentID: map[string]string{"live": ids[1], "dead": ids[2]}[id], State: UpgradeItemRunning},
			{AgentID: ids[0], State: UpgradeItemExited},
		}})
		if _, err := f.db.ExecContext(ctx, `INSERT INTO agent_upgrade_batches (id, project_id, owner_replica, status, state, created_at, updated_at)
			VALUES (?, 'A', ?, 'running', ?, ?, ?)`, "old-"+id, id, string(old), since, since); err != nil {
			t.Fatal(err)
		}
	}
	a, b := newBulkServer(f.db, links, "a/1", ""), newBulkServer(f.db, links, "b/1", "")
	for _, s := range []*bulkServer{a, b} {
		s.svc.bulk.LiveSince = func() time.Time { return since }
	}
	start := func(s *bulkServer) *UpgradeBatch {
		t.Helper()
		got, err := s.svc.StartUpgradeBatch.Do(ctx, f.callers["admin"], &StartUpgradeBatchRequest{Project: "A", AgentIDs: ids})
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	first := start(a)
	for i, want := range []string{UpgradeItemQueued, UpgradeItemSkippedBusy, UpgradeItemQueued} {
		if it := first.Items[i]; it.State != want || (want == UpgradeItemSkippedBusy) != strings.HasSuffix(it.ErrorMessage, "old-live") {
			t.Errorf("first batch, item %d = %+v, want %s", i, it, want)
		}
	}
	second := start(b)
	if !second.Done || second.Items[0].State != UpgradeItemSkippedBusy || second.Items[0].ErrorMessage != "already being upgraded by batch "+first.ID {
		t.Errorf("second batch = %+v", second)
	}
	close(release)
	ended(t, f.db, first.ID)
	if third := start(b); third.Items[0].State != UpgradeItemQueued {
		t.Errorf("after the first ended = %+v", third)
	} else {
		ended(t, f.db, third.ID)
	}

	get := func(project, id string) (*UpgradeBatch, error) {
		return a.svc.GetUpgradeBatch.Do(ctx, f.callers["global-admin"], &GetUpgradeBatchRequest{Project: project, BatchID: id})
	}
	if old, err := get("A", "old-live"); err != nil || old.Done || old.Items[0].State != UpgradeItemRunning {
		t.Errorf("running old batch = %+v, %v", old, err)
	}
	if old, err := get("A", "old-dead"); err != nil || !old.Done || old.Items[0].State != UpgradeItemError || old.Items[1].State != UpgradeItemExited {
		t.Errorf("old batch of a dead replica = %+v, %v", old, err)
	}
	for _, c := range [][2]string{{"B", "old-live"}, {"B", first.ID}, {"A", "nope"}} {
		if _, err := get(c[0], c[1]); KindOf(err) != apierror.CodeNotFound {
			t.Errorf("get %v: %v, want not found", c, err)
		}
	}
	// A server running alone has no old replica beside it.
	a.svc.bulk.LiveSince = nil
	if busy, err := a.svc.bulk.oldUpgradesRunning(ctx); err != nil || len(busy) != 0 {
		t.Errorf("busy on a single server = %v, %v", busy, err)
	}
}

// all_affected with no host to upgrade is an empty, finished batch.
func TestUpgradeBatchNothingAffected(t *testing.T) {
	f := newFixtureOn(t, storagetest.OpenDB(t))
	f.svc.upg.Latest = func(context.Context) AgentRelease { return AgentRelease{} }
	b, err := f.svc.StartUpgradeBatch.Do(context.Background(), f.callers["admin"], &StartUpgradeBatchRequest{Project: "A", AllAffected: true})
	if err != nil || !b.Done || b.Items == nil || len(b.Items) != 0 {
		t.Fatalf("batch = %+v, %v", b, err)
	}
	if f.svc.bulk.runsHere(b.ID) {
		t.Error("a batch without hosts still runs")
	}
	if b, err = f.svc.GetUpgradeBatch.Do(context.Background(), f.callers["admin"], &GetUpgradeBatchRequest{Project: "A", BatchID: b.ID}); err != nil || !b.Done {
		t.Errorf("read again = %+v, %v", b, err)
	}
}

// An agent that says nothing more does not hold the upgrade past its
// time limit.
func TestUpgradeDrainTimeout(t *testing.T) {
	server, agent := net.Pipe()
	defer agent.Close()
	go sendProgress(agent, &v2pb.UpgradeProgress{Phase: v2pb.UpgradeProgress_PHASE_DOWNLOAD})
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	done := make(chan struct{})
	go func() {
		defer close(done)
		last, err := drainUpgradeProgress(ctx, server, nil)
		if err != context.DeadlineExceeded || last.GetPhase() != v2pb.UpgradeProgress_PHASE_DOWNLOAD {
			t.Errorf("drain = %v, %v", last, err)
		}
	}()
	waitClosed(t, "the drain to give up", done)
}
