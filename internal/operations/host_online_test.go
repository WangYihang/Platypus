package operations

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/WangYihang/Platypus/internal/storage"
)

// Everything that says whether a host is online says the same, and it is
// whether the agent has a link open, for as long as it is heard from.
func TestHostOnline_OneAnswer(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	viewer, h := f.callers["viewer"], f.hostA
	baseline, err := f.svc.HostSummary.Do(ctx, viewer, &ProjectRequest{Project: "A"})
	if err != nil {
		t.Fatal(err)
	}
	others := baseline.Online - 1

	open := func(host string) string {
		id := uuid.NewString()
		if err := f.db.Sessions().Insert(ctx, &storage.Session{ID: id, ProjectID: "A", HostID: host, Version: "v2", ConnectedAt: time.Now()}); err != nil {
			t.Fatal(err)
		}
		return id
	}
	closeLink := func(id string) {
		if err := f.db.Sessions().End(ctx, id, storage.EndedByPeer, nil); err != nil {
			t.Fatal(err)
		}
	}
	latency := int64(12)
	seen := func(ago time.Duration) {
		if err := f.db.Hosts().TouchLastSeen(ctx, h.AgentID, time.Now().Add(-ago), &latency); err != nil {
			t.Fatal(err)
		}
	}
	check := func(when string, want bool) {
		t.Helper()
		n := others
		if want {
			n++
		}
		got := map[string]bool{}
		one, err := f.svc.GetHost.Do(ctx, viewer, &GetHostRequest{Host: h.ID})
		if err != nil {
			t.Fatal(err)
		}
		got["get_host"] = one.Online
		got["get_host, latency"] = one.LatencyMS != nil
		for _, sort := range []string{"", "last_seen"} {
			list, err := f.svc.ListHosts.Do(ctx, viewer, &ListHostsRequest{Project: "A", States: []string{"online"}, Sort: sort})
			if err != nil {
				t.Fatal(err)
			}
			got["list_hosts, online, by "+sort] = slices.ContainsFunc(list.Hosts, func(v HostView) bool { return v.ID == h.ID && v.Online })
			if list.Total != n {
				t.Errorf("%s: %d online hosts listed, want %d", when, list.Total, n)
			}
		}
		sum, err := f.svc.HostSummary.Do(ctx, viewer, &ProjectRequest{Project: "A"})
		if err != nil {
			t.Fatal(err)
		}
		if sum.Online != n || sum.Waiting+sum.Offline != sum.Approved-n {
			t.Errorf("%s: %d online, %d waiting, %d offline of %d, want %d online", when, sum.Online, sum.Waiting, sum.Offline, sum.Approved, n)
		}
		// One that waits for the server is not online, and not gone.
		got["summary, just gone"] = !one.Waiting && !slices.ContainsFunc(sum.RecentlyOfflineHosts, func(r storage.HostRef) bool { return r.ID == h.ID })
		facets, err := f.db.Hosts().Facets(ctx, storage.AllHosts(), "A", time.Now().Add(-HostOnlineWindow))
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Contains(facets.Status, storage.HostFacet{Value: "online", Count: n}) {
			t.Errorf("%s: filters %v, want %d online", when, facets.Status, n)
		}
		places, err := f.svc.HostPlaces.Do(ctx, viewer, &ProjectRequest{Project: "A"})
		if err != nil {
			t.Fatal(err)
		}
		mapped := places.NoAddress.Online + places.Unknown.Online
		for _, p := range places.Places {
			mapped += p.Online
		}
		if mapped != n {
			t.Errorf("%s: %d online hosts on the map, want %d", when, mapped, n)
		}
		topo, err := f.svc.Topology.Do(ctx, viewer, &ProjectRequest{Project: "A"})
		if err != nil {
			t.Fatal(err)
		}
		got["topology"] = topo.Linked[h.AgentID]
		_, rows, err := f.db.Hosts().HostListRevision(ctx, storage.AllHosts(), "A")
		if err != nil {
			t.Fatal(err)
		}
		got["push"] = slices.ContainsFunc(rows, func(s storage.HostSeen) bool {
			return s.ID == h.ID && !s.Unlinked && SeenRecently(s.LastSeenAt, time.Now())
		})
		for what, online := range got {
			if online != want {
				t.Errorf("%s: %s says online %v, want %v", when, what, online, want)
			}
		}
	}

	seen(0)
	check("no link was ever recorded", true)
	first := open(h.ID)
	check("linked", true)
	// The agent reconnects before the server notices the old link end.
	second := open(h.ID)
	closeLink(first)
	check("one of two links closed", true)
	closeLink(second)
	check("the last link closed", false)
	open(h.ID)
	check("back", true)
	seen(2 * HostOnlineWindow)
	check("silent, link still open", false)
	seen(0)
	check("heard from again", true)
	// A killed server left the link open; the next one closes it.
	if _, err := f.db.Sessions().StampOpenAuditRowsClosed(ctx); err != nil {
		t.Fatal(err)
	}
	check("after a restart", false)
}
