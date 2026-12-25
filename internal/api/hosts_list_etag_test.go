package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"sort"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/alerts"
	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
)

type hostListProbe struct {
	t     *testing.T
	r     http.Handler
	tok   string
	path  string
	etag  string
	hosts []hostResponse
}

// get polls the list the way the fleet page does: If-None-Match with
// the last ETag. It returns the status and remembers a new body/ETag.
func (p *hostListProbe) get() int {
	p.t.Helper()
	req := httptest.NewRequest("GET", p.path, nil)
	req.Header.Set("Authorization", "Bearer "+p.tok)
	if p.etag != "" {
		req.Header.Set("If-None-Match", p.etag)
	}
	w := httptest.NewRecorder()
	p.r.ServeHTTP(w, req)
	switch w.Code {
	case http.StatusNotModified:
		if w.Body.Len() != 0 {
			p.t.Fatalf("304 with a body: %q", w.Body.String())
		}
		if got := w.Header().Get("ETag"); got != p.etag {
			p.t.Fatalf("304 ETag = %s; want %s", got, p.etag)
		}
	case http.StatusOK:
		var resp struct {
			Hosts []hostResponse `json:"hosts"`
		}
		if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
			p.t.Fatal(err)
		}
		p.hosts = resp.Hosts
		p.etag = w.Header().Get("ETag")
		if p.etag == "" {
			p.t.Fatal("200 without ETag")
		}
	default:
		p.t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
	return w.Code
}

// The ETag changes with everything a fleet card shows (presence,
// approval, version, scan summary, archive) and nothing else, so an
// unchanged poll is a bodiless 304 and a changed one is a fresh 200.
func TestHosts_ListETag(t *testing.T) {
	r, db := hostsTestSetup(t)
	ctx := context.Background()
	admin := seedUserForAPITest(t, db, "admin", user.RoleAdmin)
	proj := seedProjectForAPITest(t, db, "prod", admin)
	other := seedProjectForAPITest(t, db, "other", admin)
	ident := &storage.HostIdentity{
		ProjectID: proj.ID, MachineID: "m1", Fingerprint: "fp1", Hostname: "alpha",
		AgentID: "agent-1", BuildVersion: "v2.0.0", SeenAt: time.Now().UTC(),
		InitialApproval: storage.HostApprovalApproved,
	}
	host, err := db.Hosts().Upsert(ctx, ident)
	if err != nil {
		t.Fatal(err)
	}
	p := &hostListProbe{t: t, r: r, tok: mintBearerForUserID(t, db, admin.ID, user.RoleAdmin),
		path: "/api/v1/projects/" + proj.ID + "/hosts"}

	if p.get() != http.StatusOK || len(p.hosts) != 1 || !p.hosts[0].Online {
		t.Fatalf("first poll: %+v", p.hosts)
	}
	unchanged := func(name string, fn func() error) {
		t.Helper()
		if err := fn(); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if code := p.get(); code != http.StatusNotModified {
			t.Fatalf("%s: status %d; want 304", name, code)
		}
	}
	changed := func(name string, fn func() error, check func(h []hostResponse) bool) {
		t.Helper()
		before := p.etag
		if err := fn(); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if code := p.get(); code != http.StatusOK || p.etag == before {
			t.Fatalf("%s: status %d etag %s -> %s; want 200 and a new ETag", name, code, before, p.etag)
		}
		if !check(p.hosts) {
			t.Fatalf("%s: body does not show the change: %+v", name, p.hosts)
		}
		if code := p.get(); code != http.StatusNotModified {
			t.Fatalf("%s: repeat poll status %d; want 304", name, code)
		}
	}

	unchanged("nothing", func() error { return nil })
	unchanged("heartbeat", func() error { return db.Hosts().TouchLastSeen(ctx, "agent-1", time.Now().UTC(), nil) })
	unchanged("other project's host", func() error {
		_, err := db.Hosts().Upsert(ctx, &storage.HostIdentity{ProjectID: other.ID, MachineID: "m9", Fingerprint: "fp9", SeenAt: time.Now().UTC()})
		return err
	})

	changed("approval", func() error {
		return db.Hosts().Approve(ctx, host.ID, admin.ID, "ok", time.Now().UTC())
	}, func(h []hostResponse) bool { return h[0].ApprovalStatus == "approved" })
	changed("version", func() error {
		ident.BuildVersion, ident.SeenAt = "v2.1.0", time.Now().UTC()
		_, err := db.Hosts().Upsert(ctx, ident)
		return err
	}, func(h []hostResponse) bool { return h[0].BuildVersion == "v2.1.0" })
	changed("scan summary", func() error {
		saveScan(t, db, proj.ID, host.ID, 100, storage.SeverityHigh)
		return nil
	}, func(h []hostResponse) bool {
		return h[0].SecuritySeverityCounts != nil && h[0].SecuritySeverityCounts.High == 1
	})
	changed("newer scan", func() error {
		saveScan(t, db, proj.ID, host.ID, 200, storage.SeverityCritical)
		return nil
	}, func(h []hostResponse) bool { return h[0].SecurityScannedAtUnix == 200 })
	changed("goes offline", func() error {
		return db.Hosts().TouchLastSeen(ctx, "agent-1", time.Now().Add(-2*hostOnlineWindow).UTC(), nil)
	}, func(h []hostResponse) bool { return !h[0].Online })
	changed("comes online", func() error {
		return db.Hosts().TouchLastSeen(ctx, "agent-1", time.Now().UTC(), nil)
	}, func(h []hostResponse) bool { return h[0].Online })
	latency := func(ms int64) func() error {
		return func() error { return db.Hosts().TouchLastSeen(ctx, "agent-1", time.Now().UTC(), &ms) }
	}
	shows := func(ms int64) func(h []hostResponse) bool {
		return func(h []hostResponse) bool { return h[0].LatencyMS != nil && *h[0].LatencyMS == ms }
	}
	changed("first latency", latency(42), shows(42))
	unchanged("another latency", latency(43))
	changed("latency and offline", func() error {
		return db.Hosts().TouchLastSeen(ctx, "agent-1", time.Now().Add(-2*hostOnlineWindow).UTC(), nil)
	}, func(h []hostResponse) bool { return h[0].LatencyMS == nil })
	changed("back online", latency(0), shows(0))
	changed("tag set", func() error {
		return db.HostAnnotations().SetTag(ctx, host.ID, proj.ID, "role", "dc", admin.ID, 1)
	}, func(h []hostResponse) bool { return len(h[0].Tags) == 1 && h[0].Tags[0].Value == "dc" })
	changed("tag value", func() error {
		return db.HostAnnotations().SetTag(ctx, host.ID, proj.ID, "role", "web", admin.ID, 2)
	}, func(h []hostResponse) bool { return len(h[0].Tags) == 1 && h[0].Tags[0].Value == "web" })
	changed("tag delete", func() error {
		_, err := db.HostAnnotations().DeleteTag(ctx, host.ID, "role")
		return err
	}, func(h []hostResponse) bool { return len(h[0].Tags) == 0 })
	changed("archive", func() error {
		return db.Hosts().Archive(ctx, host.ID, admin.ID, "gone", time.Now().UTC())
	}, func(h []hostResponse) bool { return len(h) == 0 })
	changed("restore", func() error {
		return db.Hosts().Restore(ctx, host.ID)
	}, func(h []hostResponse) bool { return len(h) == 1 })

	// The server stops; later the host is offline, as another was back.
	if err := db.Sessions().Begin(ctx, &storage.Session{ID: "s1", ProjectID: proj.ID, HostID: host.ID, ConnectedAt: time.Now().Add(-time.Hour).UTC()}, storage.SessionWay{}); err != nil {
		t.Fatal(err)
	}
	changed("server stops", func() error {
		_, err := db.Sessions().StampOpenAuditRowsClosed(ctx)
		return err
	}, func(h []hostResponse) bool { return !h[0].Online && h[0].Waiting })
	if _, err := db.ExecContext(ctx, `UPDATE sessions SET disconnected_at = ? WHERE id = 's1'`, time.Now().Add(-10*time.Minute).UTC()); err != nil {
		t.Fatal(err)
	}
	second, err := db.Hosts().Upsert(ctx, &storage.HostIdentity{ProjectID: proj.ID, MachineID: "m2", Fingerprint: "fp2", Hostname: "beta", SeenAt: time.Now().Add(-time.Hour).UTC(), InitialApproval: storage.HostApprovalApproved})
	if err != nil {
		t.Fatal(err)
	}
	p.get()
	changed("a minute after the first is back", func() error {
		return db.Sessions().Begin(ctx, &storage.Session{ID: "s2", ProjectID: proj.ID, HostID: second.ID, ConnectedAt: time.Now().Add(-5 * time.Minute).UTC()}, storage.SessionWay{})
	}, func(h []hostResponse) bool { return !h[0].Online && !h[0].Waiting })
}

// A list that shows latencies is a full response once per
// hostLatencyMaxAge; one that shows none is not.
func TestHostLatencyTick(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	seen := func(ago time.Duration, has bool) []storage.HostSeen {
		return []storage.HostSeen{{ID: "a", LastSeenAt: now}, {ID: "b", LastSeenAt: now.Add(-ago), HasLatency: has}}
	}
	for name, s := range map[string][]storage.HostSeen{
		"not measured": seen(0, false), "offline": seen(2*hostOnlineWindow, true), "empty": nil,
	} {
		if got := hostLatencyTick(s, now); got != 0 {
			t.Errorf("%s: tick %d; want 0", name, got)
		}
	}
	first := hostLatencyTick(seen(0, true), now)
	later := []storage.HostSeen{{ID: "b", LastSeenAt: now.Add(hostLatencyMaxAge), HasLatency: true}}
	if next := hostLatencyTick(later, now.Add(hostLatencyMaxAge)); first == 0 || next != first+1 {
		t.Errorf("ticks %d, %d; want the second one more", first, next)
	}
}

// The ETag of the places changes with the alerts there, which the host list
// does not show.
func TestHosts_PlacesETag(t *testing.T) {
	r, db := hostsTestSetup(t)
	ctx, now := context.Background(), time.Now().UTC()
	admin := seedUserForAPITest(t, db, "admin", user.RoleAdmin)
	proj := seedProjectForAPITest(t, db, "prod", admin)
	host, err := db.Hosts().Upsert(ctx, &storage.HostIdentity{ProjectID: proj.ID, MachineID: "m1", Fingerprint: "fp1", AgentID: "agent-1", SeenAt: now, InitialApproval: storage.HostApprovalApproved})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Alerts().EnsureBuiltinRules(ctx, "", alerts.BuiltinRules(), now); err != nil {
		t.Fatal(err)
	}
	rules, err := db.Alerts().EnabledRules(ctx)
	if err != nil || len(rules) == 0 {
		t.Fatalf("rules %v, %v", rules, err)
	}
	p := &hostListProbe{t: t, r: r, tok: mintBearerForUserID(t, db, admin.ID, user.RoleAdmin), path: "/api/v1/projects/" + proj.ID + "/hosts/places"}
	got := []int{p.get(), p.get()}
	if err := db.Hosts().TouchLastSeen(ctx, "agent-1", time.Now().UTC(), nil); err != nil {
		t.Fatal(err)
	}
	got = append(got, p.get())
	if err := db.Alerts().Apply(ctx, storage.AlertChanges{Raise: []storage.AlertRaise{{Rule: rules[0], HostID: host.ID, Subject: "s", Severity: "high", Title: "t"}}}, now); err != nil {
		t.Fatal(err)
	}
	got = append(got, p.get(), p.get())
	if want := []int{200, 304, 304, 200, 304}; !slices.Equal(got, want) {
		t.Errorf("answers %v, want %v: first, again, after a heartbeat, after an alert, again", got, want)
	}
}

func TestHosts_ListETag_IfNoneMatchForms(t *testing.T) {
	etag := `"hl-abc"`
	for header, want := range map[string]bool{
		`"hl-abc"`:             true,
		`W/"hl-abc"`:           true,
		`"x", "hl-abc"`:        true,
		`*`:                    true,
		`"hl-abd"`:             false,
		``:                     false,
		`hl-abc`:               false,
		`"x",W/"y" , "hl-abc"`: true,
	} {
		if got := etagMatches(header, etag); got != want {
			t.Errorf("etagMatches(%q) = %v; want %v", header, got, want)
		}
	}
}

// The notifier pushes hosts.changed for exactly the projects whose
// list ETag moved, stays quiet otherwise, and does no work while
// nobody is connected.
func TestHostListNotifier_PublishesChangedProjects(t *testing.T) {
	_, db := hostsTestSetup(t)
	ctx := context.Background()
	admin := seedUserForAPITest(t, db, "admin", user.RoleAdmin)
	a := seedProjectForAPITest(t, db, "a", admin)
	b := seedProjectForAPITest(t, db, "b", admin)
	hostA, err := db.Hosts().Upsert(ctx, &storage.HostIdentity{ProjectID: a.ID, MachineID: "ma", Fingerprint: "fa", AgentID: "ag-a", SeenAt: time.Now().UTC(), InitialApproval: storage.HostApprovalApproved})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Hosts().Upsert(ctx, &storage.HostIdentity{ProjectID: b.ID, MachineID: "mb", Fingerprint: "fb", AgentID: "ag-b", SeenAt: time.Now().UTC(), InitialApproval: storage.HostApprovalApproved}); err != nil {
		t.Fatal(err)
	}

	var published []string
	n := &HostListNotifier{feed: operations.NewHostListFeed(db), now: time.Now, listeners: func() int { return 1 },
		publish: func(pid string) { published = append(published, pid) }}
	tick := func() []string {
		t.Helper()
		published = nil
		if err := n.tick(ctx); err != nil {
			t.Fatal(err)
		}
		sort.Strings(published)
		return published
	}

	if got := tick(); len(got) != 0 {
		t.Fatalf("baseline tick published %v", got)
	}
	_ = db.Hosts().TouchLastSeen(ctx, "ag-a", time.Now().UTC(), nil)
	if got := tick(); len(got) != 0 {
		t.Fatalf("heartbeat published %v", got)
	}
	_ = db.Hosts().Approve(ctx, hostA.ID, admin.ID, "", time.Now().UTC())
	if got := tick(); len(got) != 1 || got[0] != a.ID {
		t.Fatalf("approval published %v; want [%s]", got, a.ID)
	}
	_ = db.Hosts().TouchLastSeen(ctx, "ag-b", time.Now().Add(-time.Hour).UTC(), nil)
	if got := tick(); len(got) != 1 || got[0] != b.ID {
		t.Fatalf("presence change published %v; want [%s]", got, b.ID)
	}

	// Run skips ticks while nobody listens and starts a new baseline.
	ctx2, cancel := context.WithCancel(ctx)
	n.interval = time.Millisecond
	n.listeners = func() int { return 0 }
	done := make(chan struct{})
	go func() { n.Run(ctx2); close(done) }()
	time.Sleep(20 * time.Millisecond)
	cancel()
	<-done
	if n.last != nil || n.seen != nil || len(published) != 1 {
		t.Fatalf("idle Run: last=%v seen=%v published=%v", n.last, n.seen, published)
	}
}

// The notifier emits host.online with the host's details exactly when
// an approved host moves offline -> online: not on the baseline tick,
// not for heartbeats while online, not for pending hosts, and once per
// transition.
func TestHostListNotifier_PublishesHostOnlineTransition(t *testing.T) {
	_, db := hostsTestSetup(t)
	ctx := context.Background()
	admin := seedUserForAPITest(t, db, "admin", user.RoleAdmin)
	proj := seedProjectForAPITest(t, db, "prod", admin)

	now := time.Now().UTC()
	approved, err := db.Hosts().Upsert(ctx, &storage.HostIdentity{
		ProjectID: proj.ID, MachineID: "m1", Fingerprint: "fp1",
		Hostname: "alpha", AgentID: "ag-approved",
		Platform: "ubuntu", PlatformVersion: "24.04", Arch: "amd64",
		CurrentUser: "root", PrimaryIP: "192.168.1.10",
		SeenAt:          now,
		InitialApproval: storage.HostApprovalApproved,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Hosts().Upsert(ctx, &storage.HostIdentity{
		ProjectID: proj.ID, MachineID: "m2", Fingerprint: "fp2",
		Hostname: "pending", AgentID: "ag-pending",
		SeenAt:          now.Add(-2 * hostOnlineWindow),
		InitialApproval: storage.HostApprovalPending,
	}); err != nil {
		t.Fatal(err)
	}

	type onlineEvent struct {
		pid  string
		host *storage.Host
		at   time.Time
	}
	var events []onlineEvent
	n := &HostListNotifier{
		feed: operations.NewHostListFeed(db), now: func() time.Time { return now }, listeners: func() int { return 1 },
		publish: func(string) {},
		publishOnline: func(pid string, h *storage.Host, at time.Time) {
			events = append(events, onlineEvent{pid: pid, host: h, at: at})
		},
	}
	tick := func() []onlineEvent {
		t.Helper()
		events = nil
		if err := n.tick(ctx); err != nil {
			t.Fatal(err)
		}
		return events
	}

	// Baseline: both hosts start online but no transition happened.
	if got := tick(); len(got) != 0 {
		t.Fatalf("baseline tick published %+v", got)
	}
	// A heartbeat keeps the host online and must not re-notify.
	if err := db.Hosts().TouchLastSeen(ctx, "ag-approved", now, nil); err != nil {
		t.Fatal(err)
	}
	if got := tick(); len(got) != 0 {
		t.Fatalf("heartbeat tick published %+v", got)
	}
	// Go offline: no online event.
	offlineAt := now.Add(-2 * hostOnlineWindow)
	if err := db.Hosts().TouchLastSeen(ctx, "ag-approved", offlineAt, nil); err != nil {
		t.Fatal(err)
	}
	if got := tick(); len(got) != 0 {
		t.Fatalf("offline tick published %+v", got)
	}
	// Pending host "comes online" (e.g. enroll writes last_seen_at):
	// must not notify.
	if err := db.Hosts().TouchLastSeen(ctx, "ag-pending", now, nil); err != nil {
		t.Fatal(err)
	}
	if got := tick(); len(got) != 0 {
		t.Fatalf("pending host tick published %+v", got)
	}
	// Approved host reconnects: exactly one event for it.
	if err := db.Hosts().TouchLastSeen(ctx, "ag-approved", now, nil); err != nil {
		t.Fatal(err)
	}
	got := tick()
	if len(got) != 1 || got[0].pid != proj.ID || got[0].host.ID != approved.ID || !got[0].at.Equal(now) {
		t.Fatalf("online transition published %+v; want one event for %s", got, approved.ID)
	}
	if got := tick(); len(got) != 0 {
		t.Fatalf("next tick re-published %+v", got)
	}
}

func TestHostOnlinePayload_HasDetailsAndGeoClass(t *testing.T) {
	host := &storage.Host{
		ID: "h1", ProjectID: "p1", Hostname: "alpha",
		ApprovalStatus: storage.HostApprovalApproved,
		Platform:       "ubuntu", PlatformVersion: "24.04", Arch: "amd64",
		CurrentUser: "root", PrimaryIP: "192.168.1.10",
		EgressIP: "203.0.113.7", PublicIPv4: "203.0.113.8",
	}
	at := time.Unix(1700000000, 0).UTC()
	p := hostOnlinePayload(host, at)
	if p.ProjectID != "p1" || p.HostID != "h1" || p.Hostname != "alpha" ||
		p.Platform != "ubuntu" || p.PlatformVersion != "24.04" || p.Arch != "amd64" ||
		p.CurrentUser != "root" || p.PrimaryIP != "192.168.1.10" ||
		p.EgressIP != "203.0.113.7" || p.PublicIPv4 != "203.0.113.8" ||
		!p.OnlineAt.Equal(at) {
		t.Fatalf("payload = %+v", p)
	}
	if p.PrimaryIPInfo == nil || !p.PrimaryIPInfo.IsPrivate || p.PrimaryIPInfo.IP != "192.168.1.10" {
		t.Fatalf("primary ip info = %+v; want private classification", p.PrimaryIPInfo)
	}
	if p.PublicIPv4Info == nil || p.PublicIPv4Info.IP != "203.0.113.8" {
		t.Fatalf("public v4 info = %+v", p.PublicIPv4Info)
	}
}

// A link that closes changes the list at once, although the host was
// seen just now; that a host is back is announced only if it was away
// for longer than the window.
func TestHostListNotifier_LinkClosed(t *testing.T) {
	_, db := hostsTestSetup(t)
	ctx := context.Background()
	proj := seedProjectForAPITest(t, db, "prod", seedUserForAPITest(t, db, "admin", user.RoleAdmin))
	host, err := db.Hosts().Upsert(ctx, &storage.HostIdentity{
		ProjectID: proj.ID, MachineID: "m1", Fingerprint: "fp1", AgentID: "ag-1",
		SeenAt: time.Now().UTC(), InitialApproval: storage.HostApprovalApproved,
	})
	if err != nil {
		t.Fatal(err)
	}
	link := func(id string) {
		t.Helper()
		if err := db.Sessions().Insert(ctx, &storage.Session{ID: id, ProjectID: proj.ID, HostID: host.ID, ConnectedAt: time.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	var changed, announced int
	n := &HostListNotifier{
		feed: operations.NewHostListFeed(db), now: time.Now,
		publish:       func(string) { changed++ },
		publishOnline: func(string, *storage.Host, time.Time) { announced++ },
	}
	tick := func(when string, wantChanged int) {
		t.Helper()
		changed = 0
		if err := n.tick(ctx); err != nil {
			t.Fatal(err)
		}
		if changed != wantChanged || announced != 0 {
			t.Fatalf("%s: %d changes, %d announced; want %d, 0", when, changed, announced, wantChanged)
		}
	}
	link("s1")
	tick("baseline", 0)
	if err := db.Sessions().End(ctx, "s1", storage.EndedByPeer, nil); err != nil {
		t.Fatal(err)
	}
	tick("link closed", 1)
	link("s2")
	tick("back at once", 1)
	tick("still there", 0)
}
