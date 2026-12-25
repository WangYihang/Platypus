package storage_test

import (
	"context"
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/pluginbundle"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
)

// The installed-plugin snapshot: a host's reported list replaces
// its installed rows, keeping config, and a plugin no longer reported
// is marked removed.
func TestHostPlugins_ReplaceReported(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	admin := seedUser(t, db, "admin", user.RoleAdmin)
	proj := seedProject(t, db, "p1", "Project 1", admin)
	h := seedHost(t, db, proj.ID, "m1")
	repo := db.HostPlugins()

	// A row written by the old path keeps its config.
	if err := repo.Upsert(ctx, storage.HostPluginUpsert{
		HostID: h.ID, PluginID: "a", Version: "0.9", ConfigResolved: []byte(`{"k":1}`), SchemaVersion: 2,
		State: storage.HostPluginInstalled,
	}); err != nil {
		t.Fatal(err)
	}
	scopes := []pluginbundle.CapabilityScope{{Family: "log"}, {Family: "fs.read", Paths: []string{"/etc"}}}
	now := time.Unix(1_700_000_000, 0)
	if err := repo.ReplaceReported(ctx, h.ID, []storage.ReportedPlugin{
		{PluginID: "a", Version: "1.0.0", PublisherKeyID: "ABCD", Granted: []string{"fs.read"}, Scopes: scopes, Enabled: true},
		{PluginID: "b", Version: "2.0.0", PublisherKeyID: "ef01"},
	}, now); err != nil {
		t.Fatal(err)
	}
	got, err := repo.ReportedByHost(ctx, h.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("reported = %+v", got)
	}
	a := got[0]
	if a.PluginID != "a" || a.Version != "1.0.0" || a.PublisherKeyID != "abcd" || !a.Enabled ||
		!reflect.DeepEqual(a.Granted, []string{"fs.read"}) || !reflect.DeepEqual(a.Scopes, scopes) {
		t.Fatalf("a = %+v", a)
	}
	if b := got[1]; b.Enabled || b.Scopes != nil || b.Granted != nil {
		t.Fatalf("b = %+v", b)
	}
	row, err := repo.Get(ctx, h.ID, "a")
	if err != nil {
		t.Fatal(err)
	}
	if string(row.ConfigResolved) != `{"k":1}` || row.SchemaVersion != 2 {
		t.Fatalf("config not kept: %+v", row)
	}

	// b is gone from the next report; c appears.
	if err := repo.ReplaceReported(ctx, h.ID, []storage.ReportedPlugin{
		{PluginID: "a", Version: "1.1.0", Enabled: true}, {PluginID: "c", Version: "1.0.0", Enabled: true},
	}, now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if row, _ := repo.Get(ctx, h.ID, "b"); row.State != storage.HostPluginRemoved {
		t.Fatalf("b state = %s, want removed", row.State)
	}
	// An empty report removes everything.
	if err := repo.ReplaceReported(ctx, h.ID, nil, now.Add(2*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if got, _ := repo.ReportedByHost(ctx, h.ID); len(got) != 0 {
		t.Fatalf("after empty report: %+v", got)
	}
	// One plugin recorded alone leaves the others as they are.
	if err := repo.RecordReported(ctx, h.ID, storage.ReportedPlugin{PluginID: "a", Version: "1.2.0", Enabled: true}, now); err != nil {
		t.Fatal(err)
	}
	if err := repo.SetEnabled(ctx, h.ID, "a", false, now); err != nil {
		t.Fatal(err)
	}
	if got, _ := repo.ReportedByHost(ctx, h.ID); len(got) != 1 || got[0].Version != "1.2.0" || got[0].Enabled {
		t.Fatalf("after record: %+v", got)
	}
}

// An agent may name a plugin twice, or many of them.
func TestHostPlugins_ReplaceReportedAtOnce(t *testing.T) {
	db := newTestDB(t)
	p := seedProject(t, db, "p1", "Project 1", seedUser(t, db, "admin", user.RoleAdmin))
	h := seedHost(t, db, p.ID, "m1")
	plugins := []storage.ReportedPlugin{{PluginID: "twice", Version: "1"}}
	for i := range 2500 {
		plugins = append(plugins, storage.ReportedPlugin{PluginID: fmt.Sprint("p", i), Version: "1"})
	}
	plugins = append(plugins, storage.ReportedPlugin{PluginID: "twice", Version: "2"})
	if err := db.HostPlugins().ReplaceReported(t.Context(), h.ID, plugins, time.Now()); err != nil {
		t.Fatal(err)
	}
	var rows, second int
	if err := db.QueryRowContext(t.Context(), `SELECT COUNT(*), COUNT(CASE WHEN plugin_id = 'twice' AND version = '2' THEN 1 END)
		FROM host_plugins WHERE host_id = ? AND state = 'installed'`, h.ID).Scan(&rows, &second); err != nil || rows != 2501 || second != 1 {
		t.Errorf("%d rows, %d of the last version, %v", rows, second, err)
	}
}

// The project's plugins page by id; the counts group hosts by version
// and key, leaving out other projects, archived hosts and removed rows.
func TestHostPlugins_ProjectPluginVersions(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	admin := seedUser(t, db, "admin", user.RoleAdmin)
	p1 := seedProject(t, db, "p1", "Project 1", admin)
	p2 := seedProject(t, db, "p2", "Project 2", admin)
	h1 := seedHost(t, db, p1.ID, "m1")
	h2 := seedHost(t, db, p1.ID, "m2")
	h3 := seedHost(t, db, p1.ID, "m3")
	other := seedHost(t, db, p2.ID, "m4")
	now := time.Now()
	report := func(hostID string, ps ...storage.ReportedPlugin) {
		t.Helper()
		if err := db.HostPlugins().ReplaceReported(ctx, hostID, ps, now); err != nil {
			t.Fatal(err)
		}
	}
	x := func(v, key string) storage.ReportedPlugin {
		return storage.ReportedPlugin{PluginID: "x", Version: v, PublisherKeyID: key}
	}
	report(h1.ID, x("1.9.0", "k1"), storage.ReportedPlugin{PluginID: "y", Version: "1.0.0", PublisherKeyID: "k2"})
	report(h2.ID, x("1.10.0", "k1"), storage.ReportedPlugin{PluginID: "gone", Version: "1"})
	report(h2.ID, x("1.10.0", "k1"))
	report(h3.ID, x("1.9.0", "k1"), storage.ReportedPlugin{PluginID: "z", Version: "1"})
	report(other.ID, x("1.9.0", "k1"), storage.ReportedPlugin{PluginID: "w", Version: "1"})
	if err := db.Hosts().Archive(ctx, h3.ID, admin.ID, "", now); err != nil {
		t.Fatal(err)
	}

	ids, next, err := db.HostPlugins().ProjectPluginIDs(ctx, storage.AllHosts(), p1.ID, storage.PageOpts{Limit: 1})
	if err != nil || !reflect.DeepEqual(ids, []string{"x"}) || next == "" {
		t.Fatalf("page 1 = %v %q %v", ids, next, err)
	}
	ids, next, err = db.HostPlugins().ProjectPluginIDs(ctx, storage.AllHosts(), p1.ID, storage.PageOpts{Limit: 1, Cursor: next})
	if err != nil || !reflect.DeepEqual(ids, []string{"y"}) || next != "" {
		t.Fatalf("page 2 = %v %q %v", ids, next, err)
	}
	if _, _, err := db.HostPlugins().ProjectPluginIDs(ctx, storage.AllHosts(), p1.ID, storage.PageOpts{Cursor: "!"}); err == nil {
		t.Fatal("bad cursor accepted")
	}

	for id, seen := range map[string]time.Time{h1.ID: now, h2.ID: now.Add(-time.Hour)} {
		if _, err := db.ExecContext(ctx, `UPDATE hosts SET approval_status = 'approved', last_seen_at = ? WHERE id = ?`, seen.UTC(), id); err != nil {
			t.Fatal(err)
		}
	}
	got, err := db.HostPlugins().ProjectPluginVersions(ctx, storage.AllHosts(), p1.ID, []string{"x", "y", "z", "w"}, now.Add(-time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	want := []storage.PluginVersionCount{
		{PluginID: "x", PublisherKeyID: "k1", Version: "1.10.0", Hosts: 1},
		{PluginID: "x", PublisherKeyID: "k1", Version: "1.9.0", Hosts: 1, Online: 1},
		{PluginID: "y", PublisherKeyID: "k2", Version: "1.0.0", Hosts: 1, Online: 1},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("versions = %+v, want %+v", got, want)
	}
}

// ProjectPluginHosts names the hosts that run given versions of a
// plugin signed by one key, leaving out hosts without an agent,
// archived hosts and other projects.
func TestHostPlugins_ProjectPluginHosts(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	admin := seedUser(t, db, "admin", user.RoleAdmin)
	p1 := seedProject(t, db, "p1", "Project 1", admin)
	p2 := seedProject(t, db, "p2", "Project 2", admin)
	now := time.Now()
	host := func(projectID, name, agentID string, ps ...storage.ReportedPlugin) *storage.Host {
		t.Helper()
		h, err := db.Hosts().Upsert(ctx, &storage.HostIdentity{
			ProjectID: projectID, MachineID: name, Fingerprint: "fp-" + name, Hostname: name, AgentID: agentID, SeenAt: now,
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := db.HostPlugins().ReplaceReported(ctx, h.ID, ps, now); err != nil {
			t.Fatal(err)
		}
		return h
	}
	x := func(v, key string) storage.ReportedPlugin {
		return storage.ReportedPlugin{PluginID: "x", Version: v, PublisherKeyID: key}
	}
	m1 := host(p1.ID, "m1", "agent-b", x("1.0.0", "k1"))
	m2 := host(p1.ID, "m2", "agent-a", x("1.1.0", "k1"))
	host(p1.ID, "m3", "agent-c", x("2.0.0", "k1"))
	host(p1.ID, "m4", "agent-d", x("1.0.0", "k2"))
	host(p1.ID, "m5", "", x("1.0.0", "k1"))
	archived := host(p1.ID, "m6", "agent-e", x("1.0.0", "k1"))
	host(p2.ID, "m7", "agent-f", x("1.0.0", "k1"))
	if err := db.Hosts().Archive(ctx, archived.ID, admin.ID, "", now); err != nil {
		t.Fatal(err)
	}
	repo := db.HostPlugins()
	for limit, want := range map[int][]storage.PluginHost{
		10: {{ID: m2.ID, AgentID: "agent-a", Name: "m2"}, {ID: m1.ID, AgentID: "agent-b", Name: "m1"}},
		1:  {{ID: m2.ID, AgentID: "agent-a", Name: "m2"}},
	} {
		if got, err := repo.ProjectPluginHosts(ctx, storage.AllHosts(), p1.ID, "x", "k1", []string{"1.0.0", "1.1.0"}, limit); err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("at most %d: %v, %v", limit, got, err)
		}
	}
	if got, err := repo.ProjectPluginHosts(ctx, storage.AllHosts(), p1.ID, "x", "k1", nil, 10); err != nil || len(got) != 0 {
		t.Fatalf("no versions = %v, %v", got, err)
	}
}
