package operations

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/objstore"
	"github.com/WangYihang/Platypus/internal/objstore/objstoretest"
	"github.com/WangYihang/Platypus/internal/plugincompat"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/storage/pgtest"
	"github.com/WangYihang/Platypus/internal/storage/storagetest"
)

func TestMain(m *testing.M) {
	code := m.Run()
	objstoretest.Cleanup()
	pgtest.Cleanup()
	os.Exit(code)
}

// pluginTaskFixture is a server with a store for builds, a trusted
// publisher and a fleet of agents with plugins.
func pluginTaskFixture(t *testing.T, agents ...string) (*fixture, *pluginFleet, testPublisher, objstore.Store) {
	t.Helper()
	f := newFixtureOn(t, storagetest.OpenDB(t))
	for _, id := range agents {
		mkTestHost(t, f, "A", strings.TrimPrefix(id, "ag-"), id)
	}
	fl, deps := newPluginFleet(t, agents...)
	store := localStore(t)
	deps.DB, deps.BulkTasks = f.db, NewBulkTasks(f.db, deps.Links, nil)
	deps.BulkTasks.Builds = store
	f.svc = New(deps)
	p := newTestPublisher()
	p.trust(t, f.db)
	return f, fl, p, store
}

func resolveTo(b *PluginBuild) func(context.Context) (*PluginBuild, error) {
	return func(context.Context) (*PluginBuild, error) { c := *b; return &c, nil }
}

func buildKeys(t *testing.T, store objstore.Store) []string {
	t.Helper()
	keys := []string{}
	if err := store.List(context.Background(), BuildsPrefix, func(o objstore.Info) error { keys = append(keys, o.Key); return nil }); err != nil {
		t.Fatal(err)
	}
	return keys
}

// An async bulk upgrade answers with its task. Hosts that need approval,
// cannot run the build or already do say so with enough to act on:
// approving one scope change repeats only the hosts that wait for it,
// with the same stored build.
func TestBulkPluginTaskApproveAndRetry(t *testing.T) {
	agents := []string{"ag-same", "ag-wide", "ag-wide2", "ag-legacy", "ag-current", "ag-none", "ag-off"}
	f, fl, p, store := pluginTaskFixture(t, agents[:6]...)
	mkTestHost(t, f, "A", "off", "ag-off")
	ctx, admin := context.Background(), f.callers["admin"]
	var verified atomic.Int32
	countVerified(t, &verified)
	rows := recordActivities(t, f.db)
	for _, id := range agents {
		if id != "ag-legacy" {
			if err := f.db.Hosts().SetAgentSupport(ctx, id, &plugincompat.Advertisement{Features: []string{"new_feature"}}); err != nil {
				t.Fatal(err)
			}
		}
	}
	fl.set("ag-same", p.installedAs(t, "1.0.0", capsHome, []string{"fs.read"}, false))
	fl.set("ag-wide", p.installedAs(t, "1.0.0", capsV1, []string{"fs.read"}, false))
	fl.set("ag-wide2", p.installedAs(t, "0.9.0", capsV1, []string{"fs.read"}, false))
	fl.set("ag-legacy", p.installedAs(t, "1.0.0", capsHome, []string{"fs.read"}, false))
	fl.set("ag-current", p.installedAs(t, "1.1.0", capsHome, []string{"fs.read"}, false))
	b := p.upBuild("1.1.0", capsHome)
	b.Requirements = plugincompat.Requirements{Features: []string{"new_feature"}}

	res, err := f.svc.BulkUpgradePlugin.Do(ctx, admin, &BulkUpgradePluginRequest{
		Project: "A", Agents: agents, Selector: "tag:env=prod", PluginID: upPlugin, Version: "1.1.0",
		Resolve: resolveTo(b), Async: true,
	})
	if err != nil || res.Task == nil || len(res.Replies) != 0 {
		t.Fatalf("async upgrade = %+v, %v", res, err)
	}
	task := res.Task
	if task.Kind != bulkKindPluginUpgrade || task.Title != upPlugin+"@1.1.0" || task.Hosts != 7 || task.MaxConcurrency != BulkInstallConcurrency || task.Selector != "tag:env=prod" {
		t.Errorf("task = %+v", task)
	}
	var req pluginTask
	if err := json.Unmarshal(task.Request, &req); err != nil || req.PluginID != upPlugin || req.Version != "1.1.0" ||
		req.PublisherKeyID != p.id || req.WasmSHA256 != sha256Hex([]byte("w")) || req.Source != "marketplace" {
		t.Errorf("stored request = %s, %v", task.Request, err)
	}
	got := ended(t, f.db, task.ID)
	want := map[string][2]string{
		"ag-same":    {storage.BulkSucceeded, ""},
		"ag-wide":    {storage.BulkFailed, "needs_approval"},
		"ag-wide2":   {storage.BulkFailed, "needs_approval"},
		"ag-legacy":  {storage.BulkFailed, "incompatible"},
		"ag-current": {storage.BulkSucceeded, "up_to_date"},
		"ag-none":    {storage.BulkFailed, "plugin_not_installed"},
		"ag-off":     {storage.BulkOffline, ""},
	}
	for id, w := range want {
		if h := got[id]; h.State != w[0] || h.Code != w[1] {
			t.Errorf("%s = %s/%s (%s), want %v", id, h.State, h.Code, h.Error, w)
		}
	}
	target := BulkTaskRequest{Project: "A", ID: task.ID}
	view, err := f.svc.GetBulkTask.Do(ctx, admin, &target)
	if err != nil || view.Codes["needs_approval"] != 2 || view.Codes["incompatible"] != 1 || view.Codes["up_to_date"] != 1 {
		t.Errorf("codes = %+v, %v", view, err)
	}
	list := func(code string) map[string]*BulkInstallReply {
		t.Helper()
		page, err := f.svc.ListBulkTaskHosts.Do(ctx, admin, &ListBulkTaskHostsRequest{BulkTaskRequest: target, Code: code})
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]*BulkInstallReply{}
		for _, h := range page.Hosts {
			out[h.AgentID] = h.Plugin
		}
		return out
	}
	waiting := list("needs_approval")
	wide := waiting["ag-wide"]
	if len(waiting) != 2 || wide == nil || wide.Status != "needs_approval" || wide.Code != CodeScopeChangeNeedsApproval ||
		wide.FromVersion != "1.0.0" || !slices.Equal(wide.ScopeChange.Widened["fs.read"], []string{"/home"}) {
		t.Fatalf("hosts waiting for approval = %+v", waiting)
	}
	if old := list("incompatible")["ag-legacy"]; old == nil || old.Code != "needs_agent_upgrade" || !slices.Equal(old.Missing, []string{"feature new_feature"}) {
		t.Errorf("incompatible = %+v", old)
	}

	retry := func(r RetryBulkTaskRequest) (*BulkTaskView, error) {
		r.BulkTaskRequest = target
		return f.svc.RetryBulkTask.Do(ctx, admin, &r)
	}
	for _, bad := range []RetryBulkTaskRequest{{Confirm: true}, {States: []string{storage.BulkSucceeded}}, {States: []string{"succeeded:up_to_date"}}, {States: []string{"failed:!"}}} {
		if _, err := retry(bad); KindOf(err) != apierror.CodeInvalidArgument {
			t.Errorf("retry %+v: %v, want invalid argument", bad, err)
		}
	}
	if _, err := retry(RetryBulkTaskRequest{Confirm: true, Digest: "00"}); KindOf(err) != apierror.CodeConflict {
		t.Errorf("approval of a change no host waits for: %v, want conflict", err)
	}
	approved, err := retry(RetryBulkTaskRequest{Confirm: true, Digest: wide.ScopeChange.Digest})
	if err != nil {
		t.Fatal(err)
	}
	if got := ended(t, f.db, approved.ID); len(got) != 1 || got["ag-wide"].State != storage.BulkSucceeded {
		t.Errorf("approved = %+v", got)
	}
	if fl.sent("ag-wide") == nil || fl.sent("ag-wide2") != nil {
		t.Error("the approval did not reach exactly the host waiting for it")
	}
	// The agent was upgraded meanwhile: repeat only what it held up.
	if err := f.db.Hosts().SetAgentSupport(ctx, "ag-legacy", &plugincompat.Advertisement{Features: []string{"new_feature"}}); err != nil {
		t.Fatal(err)
	}
	if rest, err := retry(RetryBulkTaskRequest{States: []string{"failed:!needs_approval"}}); err != nil {
		t.Error(err)
	} else if got := ended(t, f.db, rest.ID); len(got) != 2 || got["ag-legacy"] == nil || got["ag-none"] == nil {
		t.Errorf("retried without the hosts that wait = %+v", got)
	}
	again, err := retry(RetryBulkTaskRequest{Codes: []string{"incompatible"}})
	if err != nil {
		t.Fatal(err)
	}
	if got := ended(t, f.db, again.ID); len(got) != 1 || got["ag-legacy"].State != storage.BulkSucceeded {
		t.Errorf("retried = %+v", got["ag-legacy"])
	}
	if keys := buildKeys(t, store); len(keys) != 1 {
		t.Errorf("stored builds = %v, want one for four tasks", keys)
	}
	// Once for each of the four tasks, also when the build was loaded.
	if n := verified.Load(); n != 4 {
		t.Errorf("build verified %d times, want 4", n)
	}
	if r := rows("plugin.upgrade.bulk", 4); len(r) != 4 || !strings.Contains(r[0].Meta, `"retry_of":"`+task.ID) {
		t.Errorf("start rows = %+v", r)
	}
	if r := rows("bulk_task.end", 4); r[0].Category != storage.CategoryAgent {
		t.Errorf("end row = %+v", r[0])
	}
}

// Trust is checked again at each host's turn: a key that lost it while
// the task ran reaches no further host, and a retry is refused.
func TestBulkPluginTrustWithdrawn(t *testing.T) {
	for name, tc := range map[string]struct {
		listed   bool
		withdraw func(f *fixture, p testPublisher, listed *atomic.Pointer[[]byte]) error
	}{
		"untrusted by an admin": {withdraw: func(f *fixture, p testPublisher, _ *atomic.Pointer[[]byte]) error {
			return f.db.PluginPublishers().Untrust(context.Background(), p.id, "u", time.Now().Unix())
		}},
		"dropped by the marketplace": {listed: true, withdraw: func(_ *fixture, _ testPublisher, listed *atomic.Pointer[[]byte]) error {
			listed.Store(nil)
			return nil
		}},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixtureOn(t, storagetest.OpenDB(t))
			hosts := threeHosts(t, f)
			agents, links := newExecCounter(), newLinks()
			agents.connect(t, links, agentsOf(hosts)...)
			agents.hold[hosts[0].AgentID] = make(chan struct{})
			s := newBulkServer(f.db, links, "s/1", "")
			s.svc.bulk.Builds = localStore(t)
			p := newTestPublisher()
			var listed atomic.Pointer[[]byte]
			key := []byte(p.file)
			b := p.upBuild("1.0.0", capsV1)
			if tc.listed {
				listed.Store(&key)
				b.ListedPubkey = key
				s.svc.bulk.ListedKey = func(context.Context, string, string) []byte {
					if k := listed.Load(); k != nil {
						return *k
					}
					return nil
				}
			} else {
				p.trust(t, f.db)
			}
			c := &Call{Caller: f.callers["admin"], Hosts: hosts}
			c.Resource.ProjectID = "A"
			plan := &pushPlan{build: b, pub: vettedPublisher{KeyID: p.id}}
			s.svc.bulk.installs = 1
			task, err := s.svc.createPluginTask(context.Background(), c, &bulkPush{kind: bulkKindPluginInstall}, plan, taskHosts(hosts))
			if err != nil {
				t.Fatal(err)
			}
			s.svc.bulk.start(context.Background(), task.ID, nil)
			<-agents.started
			if err := tc.withdraw(f, p, &listed); err != nil {
				t.Fatal(err)
			}
			close(agents.hold[hosts[0].AgentID])
			got := ended(t, f.db, task.ID)
			if h := got[hosts[0].AgentID]; h.State != storage.BulkSucceeded {
				t.Errorf("running host = %+v", h)
			}
			for _, h := range hosts[1:] {
				if g := got[h.AgentID]; g.State != storage.BulkFailed || g.Code != CodePublisherNotTrusted || agents.count(h.AgentID) != 0 {
					t.Errorf("%s = %+v, installed %d times", h.AgentID, g, agents.count(h.AgentID))
				}
			}
			_, err = s.svc.RetryBulkTask.Do(context.Background(), f.callers["admin"], &RetryBulkTaskRequest{Project: "A", ID: task.ID})
			if refusedCode(err) != CodePublisherNotTrusted {
				t.Errorf("retry: %v, want publisher_not_trusted", err)
			}
		})
	}
}

// The caller of a synchronous install goes away: the hosts not started
// yet still get it.
func TestBulkPluginCallerDisconnects(t *testing.T) {
	f := newFixtureOn(t, storagetest.OpenDB(t))
	agents, links := newExecCounter(), newLinks()
	var ids []string
	for _, n := range []string{"1", "2", "3", "4", "5", "6"} {
		ids = append(ids, mkTestHost(t, f, "A", n, "ag-"+n).AgentID)
		agents.hold["ag-"+n] = make(chan struct{})
	}
	agents.connect(t, links, ids...)
	bulkTestPublisher.trust(t, f.db)
	s := newBulkServer(f.db, links, "s/1", "")
	ctx, disconnect := context.WithCancel(context.Background())
	go func() {
		<-agents.started
		disconnect()
		for _, id := range ids {
			close(agents.hold[id])
		}
	}()
	b, _ := testBuild(new(atomic.Int32))(ctx)
	b.Requirements = plugincompat.Requirements{}
	res, err := s.svc.BulkInstallPlugin.Do(ctx, f.callers["admin"], &BulkInstallPluginRequest{
		Project: "A", Agents: ids, Source: "inline", Resolve: resolveTo(b),
	})
	if err != nil || len(res.Replies) != 6 {
		t.Fatalf("res = %+v, %v", res, err)
	}
	for _, r := range res.Replies {
		if r.Status != BulkInstallInstalled || agents.count(r.AgentID) != 1 {
			t.Errorf("reply = %+v", r)
		}
	}
	if agents.highest > BulkInstallConcurrency {
		t.Errorf("%d installs at once, limit %d", agents.highest, BulkInstallConcurrency)
	}
}

// Builds are kept while a task refers to them, whatever its state, and
// removed after, also when the server stopped before it stored the task.
func TestBulkBuildSweep(t *testing.T) {
	stores := map[string]func(*testing.T) objstore.Store{
		"local": localStore,
		"s3":    func(t *testing.T) objstore.Store { return objstoretest.S3(t) },
	}
	for name, open := range stores {
		t.Run(name, func(t *testing.T) {
			f := newFixtureOn(t, storagetest.OpenDB(t))
			ctx := context.Background()
			bulkTestPublisher.trust(t, f.db)
			bulk := NewBulkTasks(f.db, newLinks(), nil)
			bulk.Builds = open(t)
			svc := New(Deps{DB: f.db, Links: newLinks(), BulkTasks: bulk})
			b, _ := testBuild(new(atomic.Int32))(ctx)
			b.RequirementsErr = errors.New("odd imports")
			install := func() string {
				t.Helper()
				res, err := svc.BulkInstallPlugin.Do(ctx, f.callers["admin"], &BulkInstallPluginRequest{
					Project: "A", Agents: []string{f.hostA.AgentID}, Source: "inline",
					Resolve: resolveTo(b), Async: true,
				})
				if err != nil {
					t.Fatal(err)
				}
				ended(t, f.db, res.Task.ID)
				return res.Task.ID
			}
			first, second := install(), install()
			task, err := f.db.BulkTasks().Get(ctx, storage.AllHosts(), first)
			if err != nil {
				t.Fatal(err)
			}
			back, err := bulk.loadBuild(ctx, task)
			if err != nil || string(back.Wasm) != "w" || string(back.Manifest) != string(b.Manifest) || back.RequirementsErr == nil ||
				!slices.Equal(back.Requirements.Features, b.Requirements.Features) || back.GrantedCapabilities != nil {
				t.Errorf("build read back = %+v, %v", back, err)
			}

			// A server stopped between storing this build and its task.
			orphan := *b
			orphan.Wasm = []byte("never used")
			if _, err := bulk.saveBuild(ctx, &orphan); err != nil {
				t.Fatal(err)
			}
			sweep := func(old time.Time, removed, left int) {
				t.Helper()
				if n, err := bulk.sweepBuilds(ctx, old); err != nil || n != removed {
					t.Errorf("removed %d builds, %v; want %d", n, err, removed)
				}
				if keys := buildKeys(t, bulk.Builds); len(keys) != left {
					t.Errorf("builds left = %v, want %d", keys, left)
				}
			}
			later := time.Now().Add(time.Hour)
			sweep(time.Now().Add(-time.Hour), 0, 2) // too new
			sweep(later, 1, 1)
			for i, id := range []string{first, second} {
				if _, err := f.db.ExecContext(ctx, `DELETE FROM bulk_tasks WHERE id = ?`, id); err != nil {
					t.Fatal(err)
				}
				sweep(later, i, 1-i)
			}
			if _, err := bulk.loadBuild(ctx, task); !errors.Is(err, errBuildGone) {
				t.Errorf("load of a removed build: %v", err)
			}
		})
	}
}

// flakyStore fails reads while down.
type flakyStore struct {
	objstore.Store
	down atomic.Bool
}

func (s *flakyStore) Get(ctx context.Context, key string, rng *objstore.Range) (io.ReadCloser, objstore.Info, error) {
	if s.down.Load() {
		return nil, objstore.Info{}, errors.New("connection refused")
	}
	return s.Store.Get(ctx, key, rng)
}

// The next server waits for an object store that is away, and fails the
// hosts, untouched, when the build is not there or is not what was
// stored.
func TestBulkPluginBuildUnreadable(t *testing.T) {
	ctx := context.Background()
	for name, tc := range map[string]struct {
		breakIt func(store *flakyStore, key string) error
		want    string
	}{
		"store away": {func(s *flakyStore, _ string) error {
			s.down.Store(true)
			time.AfterFunc(500*time.Millisecond, func() { s.down.Store(false) })
			return nil
		}, storage.BulkSucceeded},
		"build gone": {func(s *flakyStore, key string) error { return s.Delete(ctx, key) }, storage.BulkFailed},
		"build changed": {func(s *flakyStore, key string) error {
			return objstore.PutBytes(ctx, s, key, []byte(`{"wasm":"ZXZpbA=="}`), objstore.PutOptions{})
		}, storage.BulkFailed},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixtureOn(t, storagetest.OpenDB(t))
			agents, links := newExecCounter(), newLinks()
			agents.connect(t, links, f.hostA.AgentID)
			store := &flakyStore{Store: localStore(t)}
			a := newBulkServer(f.db, links, "s/1", bulkPointClaim)
			a.svc.bulk.Builds = store
			task := a.submitKind(t, f, bulkKindPluginInstall, 4, f.hostA)
			waitClosed(t, "the server to stop", a.killed)
			if err := tc.breakIt(store, task.BuildKey); err != nil {
				t.Fatal(err)
			}
			b := newBulkServer(f.db, links, "s/2", "")
			b.svc.bulk.Builds = store
			b.run(t)
			h := ended(t, f.db, task.ID)[f.hostA.AgentID]
			runs := map[string]int{storage.BulkSucceeded: 1}[tc.want]
			if h.State != tc.want || agents.count(h.AgentID) != runs || (runs == 0 && h.Code != bulkCodeUnreadable) {
				t.Errorf("host = %+v, installed %d times; want %s", h, agents.count(h.AgentID), tc.want)
			}
		})
	}
}

// Each kind has the permission of its operation: whoever may only run
// commands sees neither upgrades nor plugin tasks.
func TestBulkKindPermissions(t *testing.T) {
	f := newFixtureOn(t, storagetest.OpenDB(t))
	ctx := context.Background()
	links := newLinks()
	newExecCounter().connect(t, links, f.hostA.AgentID)
	s := newBulkServer(f.db, links, "s/1", "")
	seen := func(caller string) (kinds []string) {
		t.Helper()
		page, err := s.svc.ListBulkTasks.Do(ctx, f.callers[caller], &ListBulkTasksRequest{Project: "A"})
		if err != nil {
			t.Fatal(err)
		}
		for _, v := range page.Tasks {
			kinds = append(kinds, v.Kind)
		}
		slices.Sort(kinds)
		return kinds
	}
	all := []string{bulkKindAgentUpgrade, bulkKindExec, bulkKindPluginInstall, bulkKindPluginUpgrade}
	for _, kind := range all {
		id := s.submitKind(t, f, kind, 1, f.hostA).ID
		ended(t, f.db, id)
		req := &BulkTaskRequest{Project: "A", ID: id}
		_, err := s.svc.GetBulkTask.Do(ctx, f.callers["operator"], req)
		if kind == bulkKindExec && err != nil || kind != bulkKindExec && KindOf(err) != apierror.CodeForbidden {
			t.Errorf("operator reads %s: %v", kind, err)
		}
		if _, err := s.svc.GetBulkTask.Do(ctx, f.callers["admin"], req); err != nil {
			t.Errorf("admin reads %s: %v", kind, err)
		}
	}
	if got := seen("admin"); !slices.Equal(got, all) {
		t.Errorf("admin sees %v", got)
	}
	if got := seen("operator"); !slices.Equal(got, []string{bulkKindExec}) {
		t.Errorf("operator sees %v", got)
	}
}

// An upgrade of one host is refused at once for what the host or the approval
// does not allow. Then it is a task: who asked may leave, and who asks again
// for the same gets the same.
func TestPluginOnOneHostAsTask(t *testing.T) {
	f, fl, p, _ := pluginTaskFixture(t, "ag-1")
	fl.hold = make(chan struct{})
	fl.set("ag-1", p.installedAs(t, "1.0.0", capsV1, []string{"fs.read"}, false))
	upgrade := func(approval ScopeApproval) (*PluginUpgradeOutcome, error) {
		ctx, leave := context.WithCancel(t.Context())
		return f.svc.UpgradePlugin.Do(ctx, f.callers["admin"], &UpgradePluginRequest{
			HostTarget: HostTarget{Project: "A", AgentID: "ag-1"}, PluginID: upPlugin, Version: "1.1.0", ScopeApproval: approval, Async: true,
			Resolve: func(context.Context) (*PluginBuild, error) { leave(); return p.upBuild("1.1.0", capsHome), nil },
		})
	}
	_, err := upgrade(ScopeApproval{})
	change := scopeRefusal(err)
	if change == nil {
		t.Fatalf("a wider scope: %v", err)
	}
	var ids [2]string
	for i := range ids {
		out, err := upgrade(ScopeApproval{Confirm: true, Digest: change.Digest})
		if err != nil || out.Task == nil || out.Task.Kind != bulkKindPluginUpgrade {
			t.Fatalf("upgrade = %+v, %v", out, err)
		}
		ids[i] = out.Task.ID
	}
	if ids[0] != ids[1] {
		t.Error("asked twice, it is two tasks")
	}
	close(fl.hold)
	if h := ended(t, f.db, ids[0])["ag-1"]; h.State != storage.BulkSucceeded || fl.sent("ag-1") == nil {
		t.Errorf("the host = %+v", h)
	}
	// Another version than the one that is there, or that one again.
	fl.set("ag-1", p.installedAs(t, "1.1.0", capsHome, []string{"fs.read"}, false))
	if out, err := upgrade(ScopeApproval{}); err != nil || out.Task.Kind != bulkKindPluginInstall || ended(t, f.db, out.Task.ID)["ag-1"].Code != "" {
		t.Errorf("installed again = %+v, %v", out, err)
	}
}
