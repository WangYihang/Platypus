package api

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"google.golang.org/protobuf/proto"

	"github.com/WangYihang/Platypus/internal/activity"
	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/optoken"
	"github.com/WangYihang/Platypus/internal/plugincompat"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// fleetTestEnv is a project with an admin, an operator and a viewer,
// the fleet-upgrade routes, and a link registry test agents join.
type fleetTestEnv struct {
	db                               *storage.DB
	svc                              *core.AgentLinkService
	h                                *FleetUpgradesHandler
	srv                              *httptest.Server
	projectID                        string
	adminTok, operatorTok, viewerTok string

	actMu      sync.Mutex
	activities []activity.Input
}

func newFleetTestEnv(t *testing.T, latest string) *fleetTestEnv {
	t.Helper()
	db, err := storage.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return newFleetTestEnvWith(t, db, core.NewAgentLinkService(), latest)
}

func newFleetTestEnvWith(t *testing.T, db *storage.DB, svc *core.AgentLinkService, latest string) *fleetTestEnv {
	t.Helper()
	ctx := context.Background()
	admin := seedUserForAPITest(t, db, "fleet-admin", user.RoleAdmin)
	proj := seedProjectForAPITest(t, db, "fleet", admin)
	operator := seedUserForAPITest(t, db, "fleet-op", user.RoleOperator)
	viewer := seedUserForAPITest(t, db, "fleet-viewer", user.RoleViewer)
	_ = db.Projects().AddMember(ctx, proj.ID, operator.ID, user.RoleOperator)
	_ = db.Projects().AddMember(ctx, proj.ID, viewer.ID, user.RoleViewer)

	e := &fleetTestEnv{
		db: db, svc: svc, projectID: proj.ID,
		adminTok:    mintSessionForTest(t, db, admin),
		operatorTok: mintSessionForTest(t, db, operator),
		viewerTok:   mintSessionForTest(t, db, viewer),
	}
	e.h = NewFleetUpgradesHandler(db, svc)
	e.h.upg.Latest = func(context.Context) operations.AgentRelease { return operations.AgentRelease{Version: latest} }
	e.h.upg.Record = func(in activity.Input) {
		e.actMu.Lock()
		defer e.actMu.Unlock()
		e.activities = append(e.activities, in)
	}
	rbac := NewRBAC(db, NewTokenVerifier(db, optoken.NewCache(64, 30*time.Second)))
	gin.SetMode(gin.TestMode)
	r := gin.New()
	RegisterV1FleetUpgradeRoutes(r, e.h, rbac)
	hosts := NewHostsHandler(db)
	hosts.ops = operations.New(operations.Deps{DB: db, Links: svc, BulkTasks: e.h.tasks})
	RegisterV1HostsRoutes(r, hosts, rbac)
	e.srv = httptest.NewServer(r)
	t.Cleanup(e.srv.Close)
	return e
}

func (e *fleetTestEnv) addHost(t *testing.T, agentID, buildVersion string) *storage.Host {
	t.Helper()
	h, err := e.db.Hosts().Upsert(context.Background(), &storage.HostIdentity{
		ProjectID: e.projectID, MachineID: "m-" + agentID, Fingerprint: "fp-" + agentID,
		Hostname: "host-" + agentID, OS: "linux", SeenAt: time.Now().UTC(), AgentID: agentID,
		BuildVersion: buildVersion, InitialApproval: storage.HostApprovalApproved,
	})
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func (e *fleetTestEnv) block(t *testing.T, agentID, pluginID, version, reason string) {
	t.Helper()
	if _, err := e.db.PluginInstallBlocks().Record(context.Background(), storage.PluginInstallBlock{
		AgentID: agentID, PluginID: pluginID, Version: version, Reason: reason,
		Missing: []string{"host_fs_listdir_page"}, Source: storage.BlockSourceReconcile,
	}, time.Now()); err != nil {
		t.Fatal(err)
	}
}

// connect registers a fake agent link under agentID; onUpgrade serves
// each STREAM_TYPE_AGENT_UPGRADE. The returned func drops the link.
func (e *fleetTestEnv) connect(t *testing.T, agentID string, onUpgrade func(*v2pb.AgentUpgradeRequest, io.ReadWriteCloser)) func() {
	t.Helper()
	clientConn, serverConn := net.Pipe()
	serverCh := make(chan *link.Session, 1)
	go func() {
		s, err := link.NewServerSession(serverConn)
		if err != nil {
			t.Errorf("server session: %v", err)
			return
		}
		serverCh <- s
	}()
	sess, err := link.NewClientSession(clientConn)
	if err != nil {
		t.Fatalf("client session: %v", err)
	}
	peer := <-serverCh
	e.svc.Register(agentID, sess)
	go func() {
		for {
			hdr, stream, err := peer.Accept()
			if err != nil {
				return
			}
			if hdr.Type != v2pb.StreamType_STREAM_TYPE_AGENT_UPGRADE {
				_ = stream.Close()
				continue
			}
			var req v2pb.AgentUpgradeRequest
			_ = proto.Unmarshal(hdr.Metadata, &req)
			go func() {
				defer stream.Close()
				onUpgrade(&req, stream)
			}()
		}
	}()
	var once sync.Once
	drop := func() {
		once.Do(func() {
			e.svc.Unregister(agentID, sess)
			_ = sess.Close()
			_ = peer.Close()
		})
	}
	t.Cleanup(drop)
	return drop
}

func exitingUpgrade(version string) func(*v2pb.AgentUpgradeRequest, io.ReadWriteCloser) {
	return func(_ *v2pb.AgentUpgradeRequest, stream io.ReadWriteCloser) {
		_ = link.WriteFrame(stream, &v2pb.UpgradeProgress{Phase: v2pb.UpgradeProgress_PHASE_DOWNLOAD, BytesDone: 1, BytesTotal: 2})
		_ = link.WriteFrame(stream, &v2pb.UpgradeProgress{Phase: v2pb.UpgradeProgress_PHASE_EXITING, ResolvedVersion: version})
	}
}

func (e *fleetTestEnv) do(t *testing.T, method, path, tok, body string, out any) int {
	t.Helper()
	req, err := http.NewRequest(method, e.srv.URL+"/api/v1/projects/"+e.projectID+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if out != nil && resp.StatusCode < 300 {
		if err := json.Unmarshal(raw, out); err != nil {
			t.Fatalf("decode %s: %v", raw, err)
		}
	}
	return resp.StatusCode
}

func (e *fleetTestEnv) summary(t *testing.T) fleetUpgradeSummaryJSON {
	t.Helper()
	var s fleetUpgradeSummaryJSON
	if code := e.do(t, http.MethodGet, "/agent_upgrades/summary", e.viewerTok, "", &s); code != http.StatusOK {
		t.Fatalf("summary status = %d", code)
	}
	return s
}

func (e *fleetTestEnv) startBatch(t *testing.T, body string) upgradeBatchJSON {
	t.Helper()
	var b upgradeBatchJSON
	if code := e.do(t, http.MethodPost, "/agent_upgrades", e.adminTok, body, &b); code != http.StatusAccepted {
		t.Fatalf("bulk upgrade status = %d", code)
	}
	return b
}

func (e *fleetTestEnv) waitBatch(t *testing.T, id string) upgradeBatchJSON {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		var b upgradeBatchJSON
		if code := e.do(t, http.MethodGet, "/agent_upgrades/"+id, e.adminTok, "", &b); code != http.StatusOK {
			t.Fatalf("get batch status = %d", code)
		}
		if b.Done {
			return b
		}
		if time.Now().After(deadline) {
			t.Fatalf("batch never finished: %+v", b)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func (e *fleetTestEnv) actions(agentID string) []string {
	e.actMu.Lock()
	defer e.actMu.Unlock()
	var out []string
	for _, a := range e.activities {
		if a.TargetID == agentID {
			out = append(out, a.Action)
		}
	}
	return out
}

func itemsByAgent(b upgradeBatchJSON) map[string]upgradeBatchItemJSON {
	out := map[string]upgradeBatchItemJSON{}
	for _, it := range b.Items {
		out[it.AgentID] = it
	}
	return out
}

const needsUpgrade = plugincompat.NeedsUpgradePrefix + "missing host_fs_listdir_page"

// Polled summaries reuse the manifest version for latestVersionTTL
// instead of reading the release manifest on every request (#435).
func TestFleetUpgradeSummary_CachesLatestVersion(t *testing.T) {
	e := newFleetTestEnv(t, "")
	reads := 0
	e.h.upg.Latest = func(context.Context) operations.AgentRelease {
		reads++
		return operations.AgentRelease{Version: "1.6.0"}
	}
	for i := 0; i < 3; i++ {
		if s := e.summary(t); s.LatestAgentVersion != "1.6.0" {
			t.Fatalf("summary %d: latest = %q", i, s.LatestAgentVersion)
		}
	}
	if reads != 1 {
		t.Fatalf("manifest read %d times for 3 summaries; want 1", reads)
	}
}

// A host of a platform that the release has no agent for is not offered an
// upgrade, neither in the summary nor in a batch of all affected hosts, which reads it.
func TestFleetUpgrades_NoAgentForThePlatform(t *testing.T) {
	e := newFleetTestEnv(t, "")
	e.h.upg.Latest = func(context.Context) operations.AgentRelease {
		return operations.AgentRelease{Version: "1.6.0", Platforms: []string{"linux/amd64"}}
	}
	for agentID, arch := range map[string]string{"old": "amd64", "dropped": "mips", "unknown": ""} {
		if _, err := e.db.Hosts().Upsert(context.Background(), &storage.HostIdentity{
			ProjectID: e.projectID, MachineID: "m-" + agentID, Fingerprint: "fp-" + agentID, Hostname: agentID, OS: "linux", Arch: arch,
			SeenAt: time.Now().UTC(), AgentID: agentID, BuildVersion: "1.5.0", InitialApproval: storage.HostApprovalApproved,
		}); err != nil {
			t.Fatal(err)
		}
		e.block(t, agentID, "com.example.p", "1.0.0", needsUpgrade)
	}
	s := e.summary(t)
	names := []string{}
	for _, h := range s.Hosts {
		names = append(names, h.Hostname)
	}
	slices.Sort(names)
	if want := []string{"old", "unknown"}; !slices.Equal(names, want) || s.AffectedHosts != 2 || s.HeldBackPlugins[0].Hosts != 2 {
		t.Errorf("affected: %v (%d), held back on %d; want %v", names, s.AffectedHosts, s.HeldBackPlugins[0].Hosts, want)
	}
}

func TestFleetUpgradeSummary_Aggregates(t *testing.T) {
	e := newFleetTestEnv(t, "1.6.0")
	ctx := context.Background()
	e.addHost(t, "a", "1.6.0")     // held back on two plugins, online
	e.addHost(t, "b", "1.5.0")     // held back on one, and outdated
	e.addHost(t, "c", "1.6.0-rc1") // outdated only
	e.addHost(t, "d", "1.6.0")     // fine
	e.addHost(t, "e", "1.6.0")     // unsupported plugin only: an upgrade won't help
	arch := e.addHost(t, "f", "1.0.0")
	e.block(t, "a", "com.x.one", "1.1.0", needsUpgrade)
	e.block(t, "a", "com.x.two", "2.0.0", needsUpgrade)
	e.block(t, "b", "com.x.one", "1.1.0", needsUpgrade)
	e.block(t, "e", "com.x.odd", "1.0.0", "unsupported plugin: imports env.foo that no agent provides")
	e.block(t, "f", "com.x.one", "1.1.0", needsUpgrade)
	if err := e.db.Hosts().Archive(ctx, arch.ID, "u-fleet-admin", "gone", time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := e.db.Hosts().SetAgentSupport(ctx, "b", currentAdvertisement()); err != nil {
		t.Fatal(err)
	}
	for _, away := range []string{"b", "c", "d", "e"} {
		if err := e.db.Hosts().TouchLastSeen(ctx, away, time.Now().Add(-2*hostOnlineWindow), nil); err != nil {
			t.Fatal(err)
		}
	}

	s := e.summary(t)
	if s.LatestAgentVersion != "1.6.0" || s.AffectedHosts != 3 || s.OnlineAffectedHosts != 1 ||
		s.HeldBackHosts != 2 || s.OutdatedHosts != 2 || s.HeldBackPluginCount != 2 {
		t.Fatalf("counts = %+v", s)
	}
	if len(s.HeldBackPlugins) != 2 ||
		s.HeldBackPlugins[0].PluginID != "com.x.one" || s.HeldBackPlugins[0].Hosts != 2 ||
		s.HeldBackPlugins[0].Reasons[0] != needsUpgrade ||
		s.HeldBackPlugins[1].PluginID != "com.x.two" || s.HeldBackPlugins[1].Hosts != 1 {
		t.Fatalf("plugins = %+v", s.HeldBackPlugins)
	}
	got := map[string]fleetUpgradeHostJSON{}
	for _, h := range s.Hosts {
		got[h.AgentID] = h
	}
	if len(got) != 3 {
		t.Fatalf("hosts = %+v", s.Hosts)
	}
	if a := got["a"]; !a.Online || !a.HeldBack || a.Outdated || !a.LegacyAgent || len(a.Blocks) != 2 || a.Hostname != "host-a" {
		t.Fatalf("a = %+v", a)
	}
	if b := got["b"]; b.Online || !b.HeldBack || !b.Outdated || b.LegacyAgent {
		t.Fatalf("b = %+v", b)
	}
	if c := got["c"]; c.HeldBack || !c.Outdated || len(c.Blocks) != 0 {
		t.Fatalf("c = %+v", c)
	}

	// The host list's filter has the same rule, over all pages.
	var page hostListResponse
	if code := e.do(t, http.MethodGet, "/hosts?agent=outdated&limit=2", e.viewerTok, "", &page); code != http.StatusOK {
		t.Fatalf("hosts status = %d", code)
	}
	if page.Total != 3 || page.Hosts[0].Hostname != "host-a" || page.Hosts[1].Hostname != "host-b" {
		t.Fatalf("outdated hosts = %+v", page)
	}

	// Without a published build nothing is "outdated"; blocks still count.
	// (A fresh cache: the summary keeps the version for latestVersionTTL.)
	e.h.upg.Latest = func(context.Context) operations.AgentRelease { return operations.AgentRelease{} }
	e.h.upg.ResetVersionCache()
	if s := e.summary(t); s.AffectedHosts != 2 || s.OutdatedHosts != 0 {
		t.Fatalf("no distributor: %+v", s)
	}

	// Any project member may read it; strangers may not.
	if code := e.do(t, http.MethodGet, "/agent_upgrades/summary", e.operatorTok, "", nil); code != http.StatusOK {
		t.Fatalf("operator: %d", code)
	}
	if code := e.do(t, http.MethodGet, "/agent_upgrades/summary", "", "", nil); code != http.StatusUnauthorized {
		t.Fatalf("anonymous: %d", code)
	}
}

func TestAgentVersionOlder(t *testing.T) {
	for _, tc := range []struct {
		have, latest string
		want         bool
	}{
		{"1.5.0", "1.6.0", true},
		{"v1.5.9", "1.6.0", true},
		{"1.6.0", "1.6.0", false},
		{"1.7.0", "1.6.0", false},
		{"1.10.0", "1.9.0", false},
		{"1.6.0-rc1", "1.6.0", true},
		{"1.6.0", "1.6.0-rc1", false},
		{"v2.0.0-rc.1", "v2.0.0-rc.2", true},
		{"v2.0.0-rc.10", "v2.0.0-rc.9", false},
		{"1.6.0+abc", "1.6.0", false},
		{"dev", "1.6.0", true},
		{"", "1.6.0", false},
		{"1.5.0", "", false},
		{"1.5.0", "nightly", false},
	} {
		if got := agentVersionOlder(tc.have, tc.latest); got != tc.want {
			t.Errorf("agentVersionOlder(%q, %q) = %v; want %v", tc.have, tc.latest, got, tc.want)
		}
	}
}

// At most max_concurrency upgrades run at once; every host still gets
// its turn, and each one is audited like a single-host upgrade.
func TestFleetBulkUpgrade_ConcurrencyLimit(t *testing.T) {
	e := newFleetTestEnv(t, "1.6.0")
	e.h.upg.MaxConcurrency = 2
	var (
		active, peak, started atomic.Int32
		release               = make(chan struct{})
	)
	ids := []string{"n1", "n2", "n3", "n4", "n5"}
	for _, id := range ids {
		e.addHost(t, id, "1.5.0")
		e.connect(t, id, func(req *v2pb.AgentUpgradeRequest, stream io.ReadWriteCloser) {
			n := active.Add(1)
			started.Add(1)
			for {
				p := peak.Load()
				if n <= p || peak.CompareAndSwap(p, n) {
					break
				}
			}
			<-release
			active.Add(-1)
			exitingUpgrade(req.GetTargetVersion())(req, stream)
		})
	}

	// A request may lower the cap but not raise it.
	b := e.startBatch(t, `{"agent_ids":["n1","n2","n3","n4","n5","n1"],"target_version":"1.6.0","max_concurrency":10}`)
	if b.MaxConcurrency != 2 || len(b.Items) != 5 || b.Channel != "stable" {
		t.Fatalf("batch = %+v", b)
	}
	deadline := time.Now().Add(5 * time.Second)
	for started.Load() < 2 {
		if time.Now().After(deadline) {
			t.Fatal("upgrades never started")
		}
		time.Sleep(5 * time.Millisecond)
	}
	time.Sleep(100 * time.Millisecond)
	if n := started.Load(); n != 2 {
		t.Fatalf("%d upgrades started with a cap of 2", n)
	}
	// Progress is visible while the batch runs.
	var mid upgradeBatchJSON
	e.do(t, http.MethodGet, "/agent_upgrades/"+b.ID, e.adminTok, "", &mid)
	states := map[string]int{}
	for _, it := range mid.Items {
		states[it.State]++
	}
	if mid.Done || states[upgradeItemRunning] != 2 || states[upgradeItemQueued] != 3 {
		t.Fatalf("mid-batch = %+v", mid)
	}

	close(release)
	done := e.waitBatch(t, b.ID)
	if peak.Load() != 2 {
		t.Fatalf("peak concurrency = %d; want 2", peak.Load())
	}
	for _, it := range done.Items {
		if it.State != upgradeItemExited || it.ResolvedVersion != "1.6.0" || it.Phase != "PHASE_EXITING" ||
			it.FinishedAtMs == 0 || it.Hostname != "host-"+it.AgentID {
			t.Fatalf("item = %+v", it)
		}
		if got := e.actions(it.AgentID); len(got) != 2 || got[0] != "agent.upgrade.start" || got[1] != "agent.upgrade.end" {
			t.Fatalf("activities for %s = %v", it.AgentID, got)
		}
	}
	e.actMu.Lock()
	defer e.actMu.Unlock()
	for _, a := range e.activities {
		m, _ := a.Meta.(map[string]string)
		if m["batch_id"] != b.ID || a.ActorUser != "u-fleet-admin" {
			t.Fatalf("activity %s not tied to batch/actor: %+v", a.Action, a)
		}
	}
}

// Offline hosts are skipped and reported at once; online ones upgrade.
func TestFleetBulkUpgrade_SkipsOffline(t *testing.T) {
	e := newFleetTestEnv(t, "1.6.0")
	e.addHost(t, "up", "1.5.0")
	e.addHost(t, "down", "1.5.0")
	e.connect(t, "up", exitingUpgrade("1.6.0"))

	b := e.startBatch(t, `{"agent_ids":["up","down"]}`)
	if it := itemsByAgent(b)["down"]; it.State != upgradeItemSkippedOffline || it.ErrorMessage == "" {
		t.Fatalf("down = %+v", it)
	}
	done := e.waitBatch(t, b.ID)
	items := itemsByAgent(done)
	if items["up"].State != upgradeItemExited || items["down"].State != upgradeItemSkippedOffline {
		t.Fatalf("items = %+v", done.Items)
	}
	if got := e.actions("down"); len(got) != 0 {
		t.Fatalf("offline host audited as upgraded: %v", got)
	}
	if got := e.actions("up"); len(got) != 2 {
		t.Fatalf("online host activities = %v", got)
	}

	// All offline: the batch is born finished.
	b = e.startBatch(t, `{"agent_ids":["down"]}`)
	if !b.Done || b.Items[0].State != upgradeItemSkippedOffline {
		t.Fatalf("all-offline batch = %+v", b)
	}
}

// all_affected upgrades exactly the hosts the summary lists; a failure
// reported by one agent stays on its row.
func TestFleetBulkUpgrade_AllAffected(t *testing.T) {
	e := newFleetTestEnv(t, "1.6.0")
	e.addHost(t, "held", "1.6.0")
	e.addHost(t, "old", "1.5.0")
	e.addHost(t, "fine", "1.6.0")
	e.block(t, "held", "com.x.one", "1.1.0", needsUpgrade)
	var fineCalls atomic.Int32
	e.connect(t, "held", exitingUpgrade("1.6.0"))
	e.connect(t, "old", func(_ *v2pb.AgentUpgradeRequest, stream io.ReadWriteCloser) {
		_ = link.WriteFrame(stream, &v2pb.UpgradeProgress{
			Phase: v2pb.UpgradeProgress_PHASE_FAILED, ErrorCode: "signature_mismatch", ErrorMessage: "bad sig",
		})
	})
	e.connect(t, "fine", func(*v2pb.AgentUpgradeRequest, io.ReadWriteCloser) { fineCalls.Add(1) })

	done := e.waitBatch(t, e.startBatch(t, `{"all_affected":true,"target_version":"1.6.0"}`).ID)
	items := itemsByAgent(done)
	if len(items) != 2 || items["held"].State != upgradeItemExited ||
		items["old"].State != upgradeItemFailed || items["old"].ErrorCode != "signature_mismatch" {
		t.Fatalf("items = %+v", done.Items)
	}
	if fineCalls.Load() != 0 {
		t.Fatal("unaffected host was upgraded")
	}
}

// Starting and reading a bulk upgrade needs project admin; agents of
// another project are refused; one agent is never upgraded by two
// batches at once.
func TestFleetBulkUpgrade_Permissions(t *testing.T) {
	e := newFleetTestEnv(t, "1.6.0")
	e.addHost(t, "mine", "1.5.0")
	release := make(chan struct{})
	e.connect(t, "mine", func(req *v2pb.AgentUpgradeRequest, stream io.ReadWriteCloser) {
		<-release
		exitingUpgrade("1.6.0")(req, stream)
	})
	other := seedProjectForAPITest(t, e.db, "elsewhere", &user.User{ID: "u-fleet-admin"})
	if _, err := e.db.Hosts().Upsert(context.Background(), &storage.HostIdentity{
		ProjectID: other.ID, MachineID: "m-x", Fingerprint: "fp-x", Hostname: "x",
		SeenAt: time.Now(), AgentID: "theirs", InitialApproval: storage.HostApprovalApproved,
	}); err != nil {
		t.Fatal(err)
	}

	body := `{"agent_ids":["mine"]}`
	for name, tok := range map[string]string{"operator": e.operatorTok, "viewer": e.viewerTok} {
		if code := e.do(t, http.MethodPost, "/agent_upgrades", tok, body, nil); code != http.StatusForbidden {
			t.Fatalf("%s: status = %d; want 403", name, code)
		}
	}
	if code := e.do(t, http.MethodPost, "/agent_upgrades", e.adminTok, `{"agent_ids":["mine","theirs"]}`, nil); code != http.StatusForbidden {
		t.Fatalf("cross-project agent: status = %d; want 403", code)
	}
	if code := e.do(t, http.MethodPost, "/agent_upgrades", e.adminTok, `{}`, nil); code != http.StatusBadRequest {
		t.Fatalf("empty: status = %d; want 400", code)
	}

	first := e.startBatch(t, body)
	second := e.startBatch(t, body)
	if it := second.Items[0]; it.State != upgradeItemSkippedBusy || !strings.Contains(it.ErrorMessage, first.ID) {
		t.Fatalf("second batch = %+v", second)
	}
	if code := e.do(t, http.MethodGet, "/agent_upgrades/"+first.ID, e.operatorTok, "", nil); code != http.StatusForbidden {
		t.Fatalf("operator reading batch: status = %d", code)
	}
	if code := e.do(t, http.MethodGet, "/agent_upgrades/nope", e.adminTok, "", nil); code != http.StatusNotFound {
		t.Fatalf("unknown batch: status = %d", code)
	}
	close(release)
	if done := e.waitBatch(t, first.ID); done.Items[0].State != upgradeItemExited {
		t.Fatalf("first = %+v", done)
	}
	// Once finished, the agent can be upgraded again.
	if b := e.startBatch(t, body); b.Items[0].State != upgradeItemQueued {
		t.Fatalf("third batch = %+v", b)
	}
}

// fakeLinkAgent dials the real agent-link endpoint and answers what
// the server asks on connect: SysInfo (with or without the #406
// advertisement), plugin list / install, and an upgrade, after which
// it drops the link as the real agent exits with code 75.
type fakeLinkAgent struct {
	sess     *link.Session
	advert   *v2pb.AgentSupport
	mu       sync.Mutex
	plugins  map[string]string // id → installed version
	installs []string
}

func dialFakeLinkAgent(t *testing.T, srvURL string, pki *agentLinkTestPKI, advert *v2pb.AgentSupport, plugins map[string]string) *fakeLinkAgent {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	sess, err := link.Dial(ctx, pki.dialOptions(t, srvURL))
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	a := &fakeLinkAgent{sess: sess, advert: advert, plugins: plugins}
	t.Cleanup(func() { _ = sess.Close() })
	go a.serve()
	return a
}

func (a *fakeLinkAgent) serve() {
	for {
		hdr, stream, err := a.sess.Accept()
		if err != nil {
			return
		}
		go func() {
			defer stream.Close()
			switch hdr.Type {
			case v2pb.StreamType_STREAM_TYPE_RPC:
				var req v2pb.RpcRequest
				if link.ReadFrame(stream, &req) != nil || req.GetSysInfo() == nil {
					return
				}
				_ = link.WriteFrame(stream, &v2pb.RpcResponse{Payload: &v2pb.RpcResponse_SysInfo{
					SysInfo: &v2pb.SysInfoResponse{
						Os: "linux", Arch: "amd64", Hostname: "host-e2e", MachineId: "m-e2e",
						AgentSupport: a.advert,
					},
				}})
			case v2pb.StreamType_STREAM_TYPE_PLUGIN_MGMT:
				var req v2pb.PluginMgmtRequest
				_ = proto.Unmarshal(hdr.Metadata, &req)
				a.mgmt(&req, stream)
			case v2pb.StreamType_STREAM_TYPE_AGENT_UPGRADE:
				_ = link.WriteFrame(stream, &v2pb.UpgradeProgress{
					Phase: v2pb.UpgradeProgress_PHASE_EXITING, ResolvedVersion: "1.6.0",
				})
				_ = stream.Close()
				time.Sleep(50 * time.Millisecond)
				_ = a.sess.Close()
			}
		}()
	}
}

func (a *fakeLinkAgent) mgmt(req *v2pb.PluginMgmtRequest, stream io.ReadWriteCloser) {
	a.mu.Lock()
	defer a.mu.Unlock()
	switch {
	case req.GetList() != nil:
		var list []*v2pb.PluginInfo
		for id, v := range a.plugins {
			list = append(list, &v2pb.PluginInfo{Id: id, Version: v, Enabled: true})
		}
		_ = link.WriteFrame(stream, &v2pb.PluginMgmtResponse{
			Result: &v2pb.PluginMgmtResponse_List{List: &v2pb.PluginListResponse{Plugins: list}},
		})
	case req.GetInstall() != nil:
		for i := 0; i < 3; i++ {
			var c v2pb.PluginInstallChunk
			_ = link.ReadFrame(stream, &c)
		}
		in := req.GetInstall()
		a.plugins[in.GetPluginId()] = in.GetVersion()
		a.installs = append(a.installs, in.GetPluginId()+"@"+in.GetVersion())
		_ = link.WriteFrame(stream, &v2pb.PluginInstallProgress{Phase: v2pb.PluginInstallProgress_PHASE_INSTALLED})
	}
}

func (a *fakeLinkAgent) installed() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]string{}, a.installs...)
}

func eventually(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// The #408 loop end to end, through the real agent-link handler: a
// legacy agent connects and the reconcile holds the new plugin version
// back; the summary shows the host; a bulk upgrade of "all affected"
// runs; the agent comes back as a new build that advertises support;
// the reconcile installs the held-back version and the summary empties
// — with no manual step in between.
func TestFleetUpgrade_EndToEnd_BlocksClearAfterReadvertise(t *testing.T) {
	const (
		agentID  = "agent-e2e"
		pluginID = "com.example.paged"
	)
	ctx := context.Background()
	db, err := storage.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	svc := core.NewAgentLinkService()
	e := newFleetTestEnvWith(t, db, svc, "1.6.0")

	host, err := db.Hosts().Upsert(ctx, &storage.HostIdentity{
		ProjectID: e.projectID, MachineID: "m-e2e", Fingerprint: "m-e2e", Hostname: "host-e2e",
		OS: "linux", Arch: "amd64", SeenAt: time.Now().UTC(), AgentID: agentID,
		BuildVersion: "1.6.0", InitialApproval: storage.HostApprovalApproved,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Hosts().SetPluginSpecs(ctx, host.ID, specsOf(pluginID)); err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(t.TempDir(), "system-plugins")
	stagePublisherKey(t, root)
	stageBundle(t, root, pluginID, "1.1.0", nil)
	stageWasm(t, root, pluginID, "1.1.0", pagingWasm())

	pki := mintAgentLinkPKI(t, agentID, e.projectID)
	pki.recordIssued(t, db, agentID)
	linkSrv := pki.startLinkServer(t, pki.handler(svc).WithDB(db).WithSystemBundle(os.DirFS(root)))

	// 1. The legacy agent (no advertisement) keeps 1.0.0.
	old := dialFakeLinkAgent(t, linkSrv.URL, pki, nil, map[string]string{pluginID: "1.0.0"})
	eventually(t, "the held-back version to be recorded", func() bool {
		b, _ := db.PluginInstallBlocks().ListByAgent(ctx, agentID)
		return len(b) == 1
	})
	s := e.summary(t)
	if s.AffectedHosts != 1 || !s.Hosts[0].HeldBack || !s.Hosts[0].Online || s.HeldBackPluginCount != 1 ||
		s.HeldBackPlugins[0].Version != "1.1.0" {
		t.Fatalf("summary before upgrade = %+v", s)
	}
	if got := old.installed(); len(got) != 0 {
		t.Fatalf("legacy agent was sent %v", got)
	}

	// 2. Bulk-upgrade all affected hosts; the agent exits to restart.
	done := e.waitBatch(t, e.startBatch(t, `{"all_affected":true,"target_version":"1.6.0"}`).ID)
	if len(done.Items) != 1 || done.Items[0].State != upgradeItemExited {
		t.Fatalf("batch = %+v", done)
	}
	eventually(t, "the old link to drop", func() bool { _, ok := svc.Get(agentID); return !ok })

	// 3. The new build reconnects and advertises; nothing else happens
	//    by hand.
	adv := currentAdvertisement()
	fresh := dialFakeLinkAgent(t, linkSrv.URL, pki,
		&v2pb.AgentSupport{HostFunctions: adv.HostFunctions, Features: adv.Features},
		map[string]string{pluginID: "1.0.0"})
	eventually(t, "the block to clear", func() bool {
		b, _ := db.PluginInstallBlocks().ListByAgent(ctx, agentID)
		return len(b) == 0
	})
	if got := fresh.installed(); len(got) != 1 || got[0] != pluginID+"@1.1.0" {
		t.Fatalf("installs after re-advertise = %v", got)
	}
	if s := e.summary(t); s.AffectedHosts != 0 || len(s.Hosts) != 0 || len(s.HeldBackPlugins) != 0 {
		t.Fatalf("summary after upgrade = %+v", s)
	}
}
