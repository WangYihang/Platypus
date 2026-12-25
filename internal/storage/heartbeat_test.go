package storage_test

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/storage/storagetest"
)

// A host whose agent has a link is online while the database takes no writes,
// wherever it is counted, listed or read, and the others are offline.
func TestOnlineWithoutWrites(t *testing.T) {
	db := storagetest.OpenDB(t)
	ctx := t.Context()
	hosts := storagetest.SeedFleet(t, db, 1, 3).Hosts[0]
	project := hosts[0].ProjectID
	for _, h := range hosts {
		if err := db.Hosts().TouchLastSeen(ctx, h.AgentID, time.Now().Add(-time.Hour), nil); err != nil {
			t.Fatal(err)
		}
	}
	allow := storagetest.BlockWrites(t, db)
	beat, gone := db.Heartbeat(hosts[0].AgentID), db.Heartbeat(hosts[1].AgentID)
	for _, b := range []*storage.Heartbeat{beat, gone} {
		if err := b.Beat(ctx, time.Now(), nil); err == nil {
			t.Fatal("the heartbeat was written")
		}
	}
	gone.End()

	onlineAfter := time.Now().Add(-time.Minute)
	all := storage.AllHosts()
	want := func(what string, n int) {
		t.Helper()
		opts := storage.HostListOpts{ProjectIDs: []string{project}, OnlineAfter: onlineAfter, Sort: storage.HostSortLastSeen, Desc: true, Limit: 1}
		page, err := db.Hosts().ListPage(ctx, all, opts)
		if err != nil {
			t.Fatal(err)
		}
		var order []string
		for {
			order = append(order, page.Hosts[0].ID)
			if opts.Cursor = page.NextCursor; opts.Cursor == "" {
				break
			}
			if page, err = db.Hosts().ListPage(ctx, all, opts); err != nil {
				t.Fatal(err)
			}
		}
		if len(order) != 3 || n == 1 && order[0] != hosts[0].ID {
			t.Errorf("%s: by last contact %v, want all three and %s first", what, order, hosts[0].ID)
		}
		online, err := db.Hosts().ListPage(ctx, all, storage.HostListOpts{ProjectIDs: []string{project}, OnlineAfter: onlineAfter, States: []storage.HostState{storage.HostStateOnline}})
		if err != nil {
			t.Fatal(err)
		}
		addresses, err := db.Hosts().ListAddresses(ctx, all, storage.HostListOpts{ProjectIDs: []string{project}})
		if err != nil {
			t.Fatal(err)
		}
		_, seen, err := db.Hosts().HostListRevision(ctx, all, project)
		if err != nil {
			t.Fatal(err)
		}
		first, err := db.Hosts().GetByID(ctx, hosts[0].ID)
		if err != nil {
			t.Fatal(err)
		}
		summary, err := db.Hosts().Summary(ctx, all, project, storage.HostSummaryOpts{OnlineAfter: onlineAfter, RecentAfter: onlineAfter, Names: 3})
		if err != nil {
			t.Fatal(err)
		}
		facets, err := db.Hosts().Facets(ctx, all, project, onlineAfter)
		if err != nil {
			t.Fatal(err)
		}
		inFacets := 0
		for _, f := range facets.Status {
			if f.Value == string(storage.HostStateOnline) {
				inFacets = f.Count
			}
		}
		byProject, err := db.Hosts().CountByProject(ctx, all, []string{project}, onlineAfter)
		if err != nil {
			t.Fatal(err)
		}
		counts, err := db.Counts(ctx, time.Minute)
		if err != nil {
			t.Fatal(err)
		}
		got := map[string]int{
			"list": online.Total, "summary": summary.Online, "facets": inFacets, "project": byProject[project].Online, "server": counts.LiveHosts,
			"addresses": len(slices.DeleteFunc(addresses, func(h *storage.Host) bool { return !h.OnlineSince(onlineAfter) })),
			"revision":  len(slices.DeleteFunc(seen, func(s storage.HostSeen) bool { return s.Unlinked || !s.LastSeenAt.After(onlineAfter) })),
		}
		for where, have := range got {
			if have != n {
				t.Errorf("%s: %d online in %s, want %d", what, have, where, n)
			}
		}
		if first.OnlineSince(onlineAfter) != (n == 1) {
			t.Errorf("%s: the host was last seen at %v", what, first.LastSeenAt)
		}
	}
	want("while nothing is written", 1)
	if !db.LastSeenUnsure() {
		t.Error("last_seen_at counts as right while nothing is written")
	}

	allow()
	if err := beat.Beat(ctx, time.Now(), nil); err != nil {
		t.Fatal(err)
	}
	want("written again", 1)
	beat.End()
	want("after the link", 1) // by last_seen_at
}

// The link that an agent opened anew counts, not the end of the one before.
func TestHeartbeatOfNewerLink(t *testing.T) {
	db := storagetest.OpenDB(t)
	h := storagetest.SeedFleet(t, db, 1, 1).Hosts[0][0]
	if err := db.Hosts().TouchLastSeen(t.Context(), h.AgentID, time.Now().Add(-time.Hour), nil); err != nil {
		t.Fatal(err)
	}
	storagetest.BlockWrites(t, db)
	before, now := db.Heartbeat(h.AgentID), db.Heartbeat(h.AgentID)
	_, _ = before.Beat(t.Context(), time.Now(), nil), now.Beat(t.Context(), time.Now(), nil)
	online := func() bool {
		got, err := db.Hosts().GetByAgentID(t.Context(), h.AgentID)
		return errors.Join(err) == nil && got.OnlineSince(time.Now().Add(-time.Minute))
	}
	if before.End(); !online() {
		t.Error("offline after the end of the older link")
	}
	if now.End(); online() {
		t.Error("online without a link")
	}
}

// After a stop of the server, a host that is connected does not wait, though its
// new link could not be stored.
func TestWaitingWithoutWrites(t *testing.T) {
	db := storagetest.OpenDB(t)
	ctx := t.Context()
	hosts := storagetest.SeedFleet(t, db, 1, 2).Hosts[0]
	for _, h := range hosts {
		if err := db.Sessions().Begin(ctx, &storage.Session{ID: "s-" + h.ID, ProjectID: h.ProjectID, HostID: h.ID, ConnectedAt: time.Now().Add(-time.Hour)}, storage.SessionWay{}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Sessions().StampOpenAuditRowsClosed(ctx); err != nil {
		t.Fatal(err)
	}
	storagetest.BlockWrites(t, db)
	if err := db.Heartbeat(hosts[0].AgentID).Beat(ctx, time.Now(), nil); err == nil {
		t.Fatal("the heartbeat was written")
	}
	waiting, err := db.Sessions().WaitingSince(ctx, storage.AllHosts(), hosts[0].ProjectID)
	if _, back := waiting[hosts[0].ID]; err != nil || back || len(waiting) != 1 {
		t.Errorf("%v wait, %v; want only %s", waiting, err, hosts[1].ID)
	}
}
