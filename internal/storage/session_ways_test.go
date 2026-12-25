package storage_test

import (
	"context"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
)

// The next link says when the one before was lost, and through whom it goes.
func TestSessions_Begin(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	proj, host := seedSessionDeps(t, db)
	other := seedAgentHost(t, db, proj.ID, "gw")
	start := time.Now().UTC().Truncate(time.Second).Add(-time.Hour)
	at := func(s int) time.Time { return start.Add(time.Duration(s) * time.Second) }
	begin := func(id string, sec int, way storage.SessionWay) {
		t.Helper()
		if err := db.Sessions().Begin(ctx, &storage.Session{ID: id, ProjectID: proj.ID, HostID: host.ID, IngressAddr: testIngressAddr, ConnectedAt: at(sec)}, way); err != nil {
			t.Fatal(err)
		}
	}
	check := func(id string, end int, by, via string) {
		t.Helper()
		var ended *time.Time
		var endedBy, through string
		if err := db.QueryRowContext(ctx, `SELECT disconnected_at, ended_by, via_host_id FROM sessions WHERE id = ?`, id).Scan(&ended, &endedBy, &through); err != nil {
			t.Fatal(err)
		}
		if ended == nil || !ended.Equal(at(end)) || endedBy != by || through != via {
			t.Errorf("%s ended %v by %q via %q, want %v by %q via %q", id, ended, endedBy, through, at(end), by, via)
		}
	}

	begin("direct", 0, storage.SessionWay{Why: "started"})
	begin("through", 100, storage.SessionWay{Through: "ag-gw", Why: "silent", Quiet: 7 * time.Second})
	check("direct", 93, storage.EndedByAgent, "")
	// The server that held it is late to see it end.
	ms := int64(12)
	if err := db.Sessions().End(ctx, "direct", storage.EndedByNotice, &ms); err != nil {
		t.Fatal(err)
	}
	check("direct", 93, storage.EndedByAgent, "")

	// Said to be silent since before the link began: it began, so not before that.
	begin("unknown", 200, storage.SessionWay{Through: "ag-nobody", Quiet: 150 * time.Second})
	check("through", 100, storage.EndedByAgent, other)
	check("direct", 93, storage.EndedByAgent, "")

	// A server that stopped is why, whenever that was.
	if _, err := db.Sessions().StampOpenAuditRowsClosed(ctx); err != nil {
		t.Fatal(err)
	}
	begin("after", 300, storage.SessionWay{Quiet: 10 * time.Second})
	check("unknown", 290, storage.EndedByServer, "ag-nobody")
	rev := func() int64 {
		revs, _, err := db.Hosts().AllHostListRevisions(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return revs[proj.ID]
	}
	before := rev()
	begin("last", 400, storage.SessionWay{})
	check("after", 400, storage.EndedByAgent, "")
	if rev() == before {
		t.Error("open pages do not hear of another way")
	}
}

func seedAgentHost(t *testing.T, db *storage.DB, projectID, name string) (id string) {
	t.Helper()
	ctx := context.Background()
	h, err := db.Hosts().Upsert(ctx, &storage.HostIdentity{ProjectID: projectID, MachineID: "m-" + name, Fingerprint: "fp-" + name, Hostname: name, OS: "linux", SeenAt: time.Now().UTC()})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE hosts SET agent_id = ? WHERE id = ?`, "ag-"+name, h.ID); err != nil {
		t.Fatal(err)
	}
	return h.ID
}
