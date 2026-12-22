package storage

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestReplicasAndPresence(t *testing.T) {
	db := openTestDB(t, ":memory:")
	ctx := context.Background()
	now := time.Now().UTC()
	for _, r := range []Replica{
		{ID: "a", BootID: "1", Addr: "a:9444", StartedAt: now, HeartbeatAt: now},
		{ID: "b", BootID: "1", Addr: "b:9444", StartedAt: now, HeartbeatAt: now.Add(-time.Minute)},
	} {
		if err := db.Replicas().Heartbeat(ctx, r); err != nil {
			t.Fatal(err)
		}
	}
	live, err := db.Replicas().Live(ctx, now.Add(-10*time.Second))
	if err != nil || len(live) != 1 || live[0].ID != "a" {
		t.Fatalf("live = %+v, %v", live, err)
	}

	pres := db.AgentPresence()
	must(t, pres.Upsert(ctx, AgentPresence{AgentID: "ag1", ReplicaID: "a", LinkSessionID: "s1", ConnectedAt: now}))
	must(t, pres.Upsert(ctx, AgentPresence{AgentID: "ag2", ReplicaID: "b", LinkSessionID: "s2", ConnectedAt: now}))
	p, err := pres.Lookup(ctx, "ag1", now.Add(-10*time.Second))
	if err != nil || p.ReplicaAddr != "a:9444" || p.LinkSessionID != "s1" {
		t.Fatalf("lookup = %+v, %v", p, err)
	}
	if _, err := pres.Lookup(ctx, "ag2", now.Add(-10*time.Second)); !errors.Is(err, ErrNotFound) {
		t.Fatalf("agent on a dead replica: %v", err)
	}
	rows, err := pres.LiveRemote(ctx, now.Add(-10*time.Second), "b")
	if err != nil || len(rows) != 1 || rows[0].AgentID != "ag1" || rows[0].ReplicaAddr != "a:9444" {
		t.Fatalf("live remote = %+v, %v", rows, err)
	}
	// A reconnect to b takes the row over; a's late disconnect keeps it.
	must(t, pres.Upsert(ctx, AgentPresence{AgentID: "ag1", ReplicaID: "b", LinkSessionID: "s3", ConnectedAt: now}))
	must(t, pres.Delete(ctx, "ag1", "a", "s1"))
	if n, err := pres.SweepDead(ctx, now.Add(-10*time.Second)); err != nil || n != 2 {
		t.Fatalf("sweep = %d, %v", n, err)
	}
	dead, err := db.Replicas().DeleteDead(ctx, now.Add(-10*time.Second))
	if err != nil || len(dead) != 1 || dead[0] != "b" {
		t.Fatalf("dead = %v, %v", dead, err)
	}
}

func TestLeases(t *testing.T) {
	db := openTestDB(t, ":memory:")
	ctx := context.Background()
	l := db.Leases()
	now := time.Now().UTC()
	ttl := 10 * time.Second
	e1, ok, err := l.TryAcquire(ctx, "leader", "a", ttl, now)
	if err != nil || !ok || e1 != 1 {
		t.Fatalf("acquire a = %d %v %v", e1, ok, err)
	}
	if _, ok, _ := l.TryAcquire(ctx, "leader", "b", ttl, now.Add(time.Second)); ok {
		t.Fatal("b took a held lease")
	}
	if ok, err := l.Renew(ctx, "leader", "a", e1, ttl, now.Add(5*time.Second)); err != nil || !ok {
		t.Fatalf("renew = %v %v", ok, err)
	}
	// Expired: b takes it with a new epoch, a can no longer renew.
	later := now.Add(time.Minute)
	e2, ok, err := l.TryAcquire(ctx, "leader", "b", ttl, later)
	if err != nil || !ok || e2 != 2 {
		t.Fatalf("acquire b = %d %v %v", e2, ok, err)
	}
	if ok, _ := l.Renew(ctx, "leader", "a", e1, ttl, later); ok {
		t.Fatal("stale holder renewed")
	}
	must(t, l.Release(ctx, "leader", "b", e2, later))
	if _, ok, _ := l.TryAcquire(ctx, "leader", "a", ttl, later); !ok {
		t.Fatal("released lease not free")
	}
}

func TestWSTicketsShared(t *testing.T) {
	db := openTestDB(t, ":memory:")
	ctx := context.Background()
	r := db.WSTickets()
	now := time.Now().UTC()
	must(t, r.Insert(ctx, "h1", "tok", "u1", `{"UserID":"u1"}`, now.Add(time.Minute)))
	must(t, r.Insert(ctx, "h2", "tok", "u1", "", now.Add(time.Minute)))
	p, ok, err := r.Consume(ctx, "h1", now)
	if err != nil || !ok || p != `{"UserID":"u1"}` {
		t.Fatalf("consume = %q %v %v", p, ok, err)
	}
	if _, ok, _ := r.Consume(ctx, "h1", now); ok {
		t.Fatal("ticket consumed twice")
	}
	must(t, r.DeleteByToken(ctx, "tok"))
	if _, ok, _ := r.Consume(ctx, "h2", now); ok {
		t.Fatal("revoked ticket consumed")
	}
	must(t, r.Insert(ctx, "h3", "", "", "", now.Add(-time.Second)))
	if _, ok, _ := r.Consume(ctx, "h3", now); ok {
		t.Fatal("expired ticket consumed")
	}
}

func TestReclaimableRecordingsAndSessions(t *testing.T) {
	db := openTestDB(t, ":memory:")
	ctx := context.Background()
	now := time.Now().UTC()
	must(t, db.Replicas().Heartbeat(ctx, Replica{ID: "a", BootID: "1", StartedAt: now, HeartbeatAt: now}))
	must(t, db.Replicas().Heartbeat(ctx, Replica{ID: "b", BootID: "1", StartedAt: now, HeartbeatAt: now}))
	must(t, db.Replicas().Heartbeat(ctx, Replica{ID: "dead", BootID: "1", StartedAt: now, HeartbeatAt: now.Add(-time.Hour)}))
	pid := seedProjectForCluster(t, db)
	for _, owner := range []string{"a", "b", "dead"} {
		h := *db
		h.ReplicaID = owner
		must(t, h.TerminalRecordings().Create(ctx, &TerminalRecording{
			ID: "rec-" + owner, ProjectID: pid, HostID: "h", FilePath: "x",
			Status: RecordingStatusRecording, StartedAt: now,
		}))
	}
	n, err := db.TerminalRecordings().MarkAbandonedReclaimable(ctx, "restart", now, "a", now.Add(-30*time.Second))
	if err != nil || n != 2 {
		t.Fatalf("marked %d, %v (want a's and dead's)", n, err)
	}
	rec, err := db.TerminalRecordings().Get(ctx, "rec-b")
	if err != nil || rec.Status != RecordingStatusRecording {
		t.Fatalf("b's live recording touched: %+v %v", rec, err)
	}
}

func seedProjectForCluster(t *testing.T, db *DB) string {
	t.Helper()
	ctx := context.Background()
	uid, err := EnsureSystemUser(ctx, db)
	must(t, err)
	p, err := EnsureDefaultProject(ctx, db, uid)
	must(t, err)
	return p.ID
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestDeadReplicaCleanup(t *testing.T) {
	db := openTestDB(t, ":memory:")
	ctx := context.Background()
	now := time.Now().UTC()
	must(t, db.Replicas().Heartbeat(ctx, Replica{ID: "live", BootID: "1", StartedAt: now, HeartbeatAt: now}))
	must(t, db.Replicas().Heartbeat(ctx, Replica{ID: "dead", BootID: "1", StartedAt: now, HeartbeatAt: now.Add(-time.Hour)}))
	pid := seedProjectForCluster(t, db)
	for _, owner := range []string{"live", "dead", ""} {
		h := *db
		h.ReplicaID = owner
		must(t, h.TerminalRecordings().Create(ctx, &TerminalRecording{
			ID: "rec-" + owner, ProjectID: pid, HostID: "h", FilePath: "x",
			Status: RecordingStatusRecording, StartedAt: now,
		}))
	}
	n, err := db.TerminalRecordings().MarkDeadReplicasAbandoned(ctx, "gone", now, now.Add(-time.Minute))
	if err != nil || n != 1 {
		t.Fatalf("marked %d, %v (want only the dead replica's)", n, err)
	}
}

// The batches of replicas from before bulk tasks are still found, and
// count as running only while the process that started them does.
func TestOldUpgradeBatches(t *testing.T) {
	db := openTestDB(t, ":memory:")
	ctx := context.Background()
	now := time.Now().UTC()
	pid := seedProjectForCluster(t, db)
	for id, r := range map[string]Replica{
		"live":      {StartedAt: now.Add(-time.Hour), HeartbeatAt: now},
		"dead":      {StartedAt: now.Add(-2 * time.Hour), HeartbeatAt: now.Add(-time.Hour)},
		"restarted": {StartedAt: now, HeartbeatAt: now},
	} {
		r.ID, r.BootID = id, "1"
		must(t, db.Replicas().Heartbeat(ctx, r))
	}
	at := now.Add(-time.Minute)
	for _, b := range [][3]string{{"b-live", "live", "running"}, {"b-dead", "dead", "running"}, {"b-restarted", "restarted", "queued"}, {"b-done", "live", "done"}} {
		_, err := db.ExecContext(ctx, `INSERT INTO agent_upgrade_batches (id, project_id, owner_replica, status, state, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?)`, b[0], pid, b[1], b[2], b[0], at, at)
		must(t, err)
	}
	since := now.Add(-time.Second)
	for id, running := range map[string]bool{"b-live": true, "b-dead": false, "b-restarted": false, "b-done": false} {
		b, err := db.UpgradeBatches().Get(ctx, id, since)
		if err != nil || b.State != id || b.ProjectID != pid || b.Running != running {
			t.Errorf("%s = %+v, %v; want running %v", id, b, err, running)
		}
	}
	if _, err := db.UpgradeBatches().Get(ctx, "nope", since); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown batch: %v", err)
	}
	open, err := db.UpgradeBatches().Unfinished(ctx, since)
	if err != nil || len(open) != 3 {
		t.Errorf("unfinished = %+v, %v", open, err)
	}
}
