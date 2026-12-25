package operations

import (
	"context"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/ipinfo"
	"github.com/WangYihang/Platypus/internal/ipinfo/ipinfotest"
	"github.com/WangYihang/Platypus/internal/storage"
)

const suzhou = "CN|江苏省|苏州市"

func addHost(tb testing.TB, db *storage.DB, project, name, egress string, approval storage.HostApprovalStatus, seen time.Time) *storage.Host {
	tb.Helper()
	h, err := db.Hosts().Upsert(context.Background(), &storage.HostIdentity{
		ProjectID: project, MachineID: "mid-" + name, Fingerprint: "fp-" + name, Hostname: name,
		SeenAt: seen, InitialApproval: approval,
	})
	if err != nil {
		tb.Fatal(err)
	}
	if err := db.Hosts().SetEgressIP(context.Background(), h.ID, egress); err != nil {
		tb.Fatal(err)
	}
	return h
}

func TestHostPlaces(t *testing.T) {
	ipinfotest.Install(t, map[string]string{
		"1.1.1.0/24": "中国|江苏省|苏州市|电信|CN",
		"1.1.2.0/24": "中国|江苏省|0|电信|CN",
		"9.9.9.0/24": "Japan|0|0|0|JP",
	})
	f := newFixture(t)
	ctx := context.Background()
	if _, err := f.db.ExecContext(ctx, `DELETE FROM hosts WHERE project_id = 'A'`); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	approved := storage.HostApprovalApproved
	addHost(t, f.db, "A", "sz-1", "1.1.1.1", approved, now)
	addHost(t, f.db, "A", "sz-2", "1.1.1.2", approved, now.Add(-time.Hour))
	// Seen just now, but its only link is closed: offline.
	left := addHost(t, f.db, "A", "sz-3", "1.1.1.6", approved, now)
	if err := f.db.Sessions().Insert(ctx, &storage.Session{ID: "s1", ProjectID: "A", HostID: left.ID, ConnectedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := f.db.Sessions().End(ctx, "s1", storage.EndedByPeer, nil); err != nil {
		t.Fatal(err)
	}
	addHost(t, f.db, "A", "js", "1.1.2.1", approved, now)
	addHost(t, f.db, "A", "jp", "9.9.9.9", approved, now)
	addHost(t, f.db, "A", "lan", "10.0.0.1", approved, now)
	addHost(t, f.db, "A", "silent", "", approved, now.Add(-time.Hour))
	addHost(t, f.db, "A", "nowhere", "8.8.8.8", approved, now)
	addHost(t, f.db, "A", "waits", "1.1.1.3", storage.HostApprovalPending, now)
	gone := addHost(t, f.db, "A", "gone", "1.1.1.4", approved, now)
	if err := f.db.Hosts().Archive(ctx, gone.ID, f.callers["admin"].UserID, "", now); err != nil {
		t.Fatal(err)
	}
	addHost(t, f.db, "B", "other", "1.1.1.5", approved, now)

	viewer := f.callers["viewer"]
	res, err := f.svc.HostPlaces.Do(ctx, viewer, &ProjectRequest{Project: "A"})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, p := range res.Places {
		got[p.ID] = fmt.Sprintf("%s %d/%d", p.Precision, p.Online, p.Hosts)
	}
	want := map[string]string{suzhou: "city 1/3", "CN|江苏省|": "province 1/1", "JP||": "country 1/1"}
	if fmt.Sprint(got) != fmt.Sprint(want) || res.Places[0].ID != suzhou {
		t.Errorf("places = %v, want %v with Suzhou first", got, want)
	}
	if res.NoAddress != (HostCount{Hosts: 2, Online: 1}) || res.Unknown != (HostCount{Hosts: 1, Online: 1}) || !res.Database {
		t.Errorf("rest = %+v %+v %v", res.NoAddress, res.Unknown, res.Database)
	}

	// The host list finds the hosts of each, page by page.
	for place, want := range map[string][]string{
		suzhou: {"sz-1", "sz-2", "sz-3"}, "JP||": {"jp"}, PlaceNoAddress: {"lan", "silent"}, PlaceUnknown: {"nowhere"}, "FR||": nil,
	} {
		var names []string
		req := &ListHostsRequest{Project: "A", Place: place, States: []string{"online", "offline"}, Limit: 1}
		for {
			page, err := f.svc.ListHosts.Do(ctx, viewer, req)
			if err != nil {
				t.Fatal(err)
			}
			if page.Total != len(want) {
				t.Errorf("%s: total %d, want %d", place, page.Total, len(want))
			}
			for _, h := range page.Hosts {
				names = append(names, h.Hostname)
			}
			if req.Cursor = page.NextCursor; req.Cursor == "" {
				break
			}
		}
		if !slices.Equal(names, want) {
			t.Errorf("%s: hosts %v, want %v", place, names, want)
		}
	}

	// The list counts the same hosts online there.
	online, err := f.svc.ListHosts.Do(ctx, viewer, &ListHostsRequest{Project: "A", Place: suzhou, States: []string{"online"}})
	if err != nil || online.Total != 1 || online.Hosts[0].Hostname != "sz-1" {
		t.Errorf("online in Suzhou: %+v %v, want sz-1", online, err)
	}

	// Who may not see the project's hosts may not see where they are.
	if _, err := f.svc.HostPlaces.Do(ctx, f.callers["non-member"], &ProjectRequest{Project: "A"}); err == nil {
		t.Error("an outsider was answered")
	}
}

// The places count the open alerts of their hosts that the caller may read, and
// how many hosts are connected through others: only of the hosts that count.
func TestHostPlacesAlertsAndWays(t *testing.T) {
	ipinfotest.Install(t, map[string]string{"1.1.1.0/24": "中国|江苏省|苏州市|电信|CN", "9.9.9.0/24": "Japan|0|0|0|JP"})
	f, ids := alertFixture(t)
	ctx, now := context.Background(), time.Now().UTC()
	rules := map[string]*storage.AlertRule{}
	enabled, err := f.db.Alerts().EnabledRules(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range enabled {
		if r.ProjectID == "A" {
			rules[r.Kind] = r
		}
	}
	host := func(name, addr string, approval storage.HostApprovalStatus, next string) string {
		t.Helper()
		h := addHost(t, f.db, "A", name, addr, approval, now)
		if _, err := f.db.ExecContext(ctx, `UPDATE hosts SET agent_id = ? WHERE id = ?`, "agent-"+name, h.ID); err != nil {
			t.Fatal(err)
		}
		if err := f.db.Relay().SetReported(ctx, "agent-"+name, storage.RelayReport{Next: next}, now); err != nil {
			t.Fatal(err)
		}
		return h.ID
	}
	approved := storage.HostApprovalApproved
	raise := func(host, kind, severity string) storage.AlertRaise {
		return storage.AlertRaise{Rule: rules[kind], HostID: host, Subject: host, Severity: severity, Title: kind}
	}
	sz1, sz2 := host("sz-1", "1.1.1.1", approved, ""), host("sz-2", "1.1.1.2", approved, "agent-sz-1")
	jp := host("jp", "9.9.9.9", approved, "agent-sz-1")
	waits := host("waits", "1.1.1.3", storage.HostApprovalPending, "agent-sz-1")
	if err := f.db.Alerts().Apply(ctx, storage.AlertChanges{Raise: []storage.AlertRaise{
		raise(sz1, storage.AlertUsageHigh, "medium"), raise(sz2, storage.AlertUsageHigh, "high"), raise(sz2, storage.AlertOomKill, "low"),
		raise(jp, storage.AlertLoginFailures, "critical"), raise(waits, storage.AlertUsageHigh, "critical"),
	}}, now); err != nil {
		t.Fatal(err)
	}
	// Host web has an alert of every kind, and no address. One is acknowledged,
	// the others are muted, which leaves them open.
	if _, err := f.svc.AcknowledgeAlerts.Do(ctx, f.callers["operator"], &AcknowledgeAlertsRequest{Project: "A", IDs: []string{ids[storage.AlertUsageHigh]}}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.CreateAlertMute.Do(ctx, f.callers["operator"], &CreateAlertMuteRequest{Project: "A", HostID: f.hostA.ID, EndsAtMs: now.Add(time.Hour).UnixMilli()}); err != nil {
		t.Fatal(err)
	}
	places := func(caller, want string) {
		t.Helper()
		res, err := f.svc.HostPlaces.Do(ctx, f.callers[caller], &ProjectRequest{Project: "A"})
		if err != nil {
			t.Fatal(err)
		}
		got := ""
		for _, p := range res.Places {
			got += fmt.Sprintf("%s %d %s, ", p.ID, p.Alerts, p.WorstAlert)
		}
		got += fmt.Sprintf("no address %d, through %d", res.NoAddress.Alerts, res.ThroughOthers)
		if got != want {
			t.Errorf("%s:\n got %s\nwant %s", caller, got, want)
		}
	}
	// The viewer reads no logins, and nobody has a script's alert at a host.
	places("viewer", "CN|江苏省|苏州市 3 high, JP|| 0 , no address 13, through 2")
	places("operator", "CN|江苏省|苏州市 3 high, JP|| 1 critical, no address 15, through 2")

	// Whoever sees only some of the hosts gets nothing of the others: neither
	// their alerts nor that one of them is connected through a visible host.
	for _, id := range []string{sz1, jp} {
		if _, err := f.db.ExecContext(ctx, `INSERT INTO host_tags (host_id, project_id, key, value) VALUES (?, 'A', 'role', 'web')`, id); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := f.db.ExecContext(ctx, `UPDATE project_members SET host_tags = '["role=web"]' WHERE user_id = ?`, f.callers["operator"].UserID); err != nil {
		t.Fatal(err)
	}
	places("operator", "CN|江苏省|苏州市 1 medium, JP|| 1 critical, no address 0, through 1")
}

func TestHostPlacesWithoutDatabase(t *testing.T) {
	ipinfotest.Install(t, nil)
	f := newFixture(t)
	addHost(t, f.db, "A", "sz-1", "1.1.1.1", storage.HostApprovalApproved, time.Now().UTC())
	res, err := f.svc.HostPlaces.Do(context.Background(), f.callers["viewer"], &ProjectRequest{Project: "A"})
	if err != nil || res.Database || len(res.Places) != 0 || res.Unknown.Hosts != 1 {
		t.Fatalf("%+v %v, want no database and an unknown place", res, err)
	}
}

// BenchmarkHostPlaces is the map of 5,000 hosts at addresses all over the
// world, with the real database (`task data`): with no lookup cached, as
// after a start, and as a poll finds them; and one place's page of hosts.
func BenchmarkHostPlaces(b *testing.B) {
	path, err := filepath.Abs("../ipinfo/data/ip2region_v4.xdb")
	if err != nil {
		b.Fatal(err)
	}
	if _, err := os.Stat(path); err != nil {
		b.Skip("no location database (run `task data`)")
	}
	b.Setenv("PLATYPUS_IP2REGION_V4_XDB", path)
	f := newScaleFixture(b, 5000)
	ctx := context.Background()
	rng := rand.New(rand.NewPCG(1, 2))
	for _, h := range f.hosts() {
		if err := f.svc.db.Hosts().SetEgressIP(ctx, h.ID, fmt.Sprintf("%d.%d.%d.%d", 1+rng.IntN(222), rng.IntN(256), rng.IntN(256), rng.IntN(256))); err != nil {
			b.Fatal(err)
		}
	}
	places := func(b *testing.B) *HostPlacesResult {
		res, err := f.svc.HostPlaces.Do(ctx, f.mcp, &ProjectRequest{Project: f.project()})
		if err != nil || len(res.Places) < 100 {
			b.Fatalf("%+v %v", res, err)
		}
		return res
	}
	top := places(b).Places[0]
	b.Run("cold", func(b *testing.B) {
		for b.Loop() {
			ipinfo.SetDataDir("")
			places(b)
		}
	})
	b.Run("cached", func(b *testing.B) {
		for b.Loop() {
			b.ReportMetric(float64(len(places(b).Places)), "places")
		}
	})
	b.Run("hosts", func(b *testing.B) {
		for b.Loop() {
			res, err := f.svc.ListHosts.Do(ctx, f.mcp, &ListHostsRequest{Project: f.project(), Place: top.ID})
			if err != nil || res.Total != top.Hosts {
				b.Fatalf("%+v %v", res, err)
			}
		}
	})
}
