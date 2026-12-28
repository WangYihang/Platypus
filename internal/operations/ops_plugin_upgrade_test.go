package operations

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/activity"
	"github.com/WangYihang/Platypus/internal/apierror"
	corepkg "github.com/WangYihang/Platypus/internal/core/plugin"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/pluginbundle"
	"github.com/WangYihang/Platypus/internal/plugincompat"
	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// Plugin upgrades: available updates, the upgrade preview, the
// single and bulk upgrade with their scope approval, the same check on
// an install over an installed plugin, and the system reconcile's
// record of a widening.

const upPlugin = "com.example.up"

// capsManifest is p's manifest of upPlugin@version with caps (YAML
// lines under capabilities:).
func (p testPublisher) capsManifest(version, caps string) []byte {
	m := string(p.manifest(upPlugin, version))
	if caps != "" {
		m = strings.Replace(m, "resources:", "capabilities:\n"+caps+"\nresources:", 1)
	}
	return []byte(m)
}

// upBuild is p's build of upPlugin@version.
func (p testPublisher) upBuild(version, caps string) *PluginBuild {
	return p.sign(upPlugin, version, p.capsManifest(version, caps), []byte("w"))
}

// installedAs is what an agent reports for p's upPlugin@version with
// caps, granted granted; legacy agents report no declared scopes.
func (p testPublisher) installedAs(t *testing.T, version, caps string, granted []string, legacy bool) *v2pb.PluginInfo {
	t.Helper()
	m, err := pluginbundle.ParseManifest(p.capsManifest(version, caps))
	if err != nil {
		t.Fatal(err)
	}
	info := &v2pb.PluginInfo{Id: upPlugin, Version: version, PublisherKeyId: p.id, Capabilities: granted, Enabled: true}
	if !legacy {
		info.DeclaredScopes = pluginbundle.ScopesToProto(m.CapabilityScopes())
	}
	return info
}

// pluginFleet is fake agents with installed plugins: list answers
// what each has, an install replaces it.
type pluginFleet struct {
	mu        sync.Mutex
	installed map[string][]*v2pb.PluginInfo
	pushed    map[string]*v2pb.PluginInstallRequest
	// hold, unless it is nil, keeps back how an install ended.
	hold chan struct{}
}

func newPluginFleet(t *testing.T, agents ...string) (*pluginFleet, Deps) {
	t.Helper()
	fl := &pluginFleet{installed: map[string][]*v2pb.PluginInfo{}, pushed: map[string]*v2pb.PluginInstallRequest{}}
	links := fakePluginAgents(t, func(agentID string, req *v2pb.PluginMgmtRequest, stream io.ReadWriteCloser) {
		switch {
		case req.GetList() != nil:
			fl.mu.Lock()
			list := slices.Clone(fl.installed[agentID])
			fl.mu.Unlock()
			_ = link.WriteFrame(stream, &v2pb.PluginMgmtResponse{Result: &v2pb.PluginMgmtResponse_List{
				List: &v2pb.PluginListResponse{Plugins: list},
			}})
		case req.GetUninstall() != nil:
			_ = link.WriteFrame(stream, &v2pb.PluginMgmtResponse{Result: &v2pb.PluginMgmtResponse_Uninstall{Uninstall: &v2pb.PluginUninstallResponse{}}})
		case req.GetInstall() != nil:
			in := req.GetInstall()
			fl.mu.Lock()
			fl.pushed[agentID] = in
			fl.mu.Unlock()
			if fl.hold != nil {
				<-fl.hold
			}
			installReply(stream, &v2pb.PluginInstallProgress{Phase: v2pb.PluginInstallProgress_PHASE_INSTALLED})
		}
	}, agents...)
	return fl, Deps{Links: links}
}

func (fl *pluginFleet) set(agentID string, ps ...*v2pb.PluginInfo) {
	fl.mu.Lock()
	defer fl.mu.Unlock()
	fl.installed[agentID] = ps
}

func (fl *pluginFleet) sent(agentID string) *v2pb.PluginInstallRequest {
	fl.mu.Lock()
	defer fl.mu.Unlock()
	return fl.pushed[agentID]
}

// upgradeFixture serves hostA (and the given extra agents) with a fake
// fleet and records activity.
func upgradeFixture(t *testing.T, extra ...string) (*fixture, *pluginFleet, *activity.Recorder) {
	t.Helper()
	f := newFixture(t)
	fl, deps := newPluginFleet(t, append([]string{f.hostA.AgentID}, extra...)...)
	deps.DB = f.db
	f.svc = New(deps)
	rec := activity.New(f.db)
	activity.SetRecorder(rec)
	t.Cleanup(func() { activity.SetRecorder(nil) })
	return f, fl, rec
}

func (f *fixture) upgrade(req *UpgradePluginRequest, b *PluginBuild) (*PluginUpgradeOutcome, error) {
	req.HostTarget = HostTarget{Project: "A", AgentID: f.hostA.AgentID}
	req.PluginID, req.Version = b.PluginID, b.Version
	req.Resolve = func(context.Context) (*PluginBuild, error) { return b, nil }
	return f.svc.UpgradePlugin.Do(context.Background(), f.callers["admin"], req)
}

func scopeRefusal(err error) *ScopeChange {
	var e *PluginScopeChangeNeedsApproval
	if errors.As(err, &e) && KindOf(err) == apierror.CodeScopeChangeNeedsApproval {
		return e.Change
	}
	return nil
}

const (
	capsV1 = "  fs.read: { paths: [/etc] }\n  exec: { commands: [/usr/bin/id] }"
	// capsV2 reads /home too and declares process, which stays
	// ungranted.
	capsV2 = "  fs.read: { paths: [/etc, /home] }\n  exec: { commands: [/usr/bin/id] }\n  process: { commands: [/bin/sh] }"
	// capsHome reads /home too, nothing else.
	capsHome = "  fs.read: { paths: [/etc, /home] }\n  exec: { commands: [/usr/bin/id] }"
	// capsV2Same changes nothing the plugin may do.
	capsV2Same = "  fs.read: { paths: [/etc] }\n  exec: { commands: [/usr/bin/id] }"
)

// An upgrade that widens the scope is refused without confirmation and
// pushed with it; the host keeps its grant (new families ungranted),
// and the audit row records the change.
func TestUpgradePluginWideningNeedsConfirm(t *testing.T) {
	f, fl, rec := upgradeFixture(t)
	p := newTestPublisher()
	p.trust(t, f.db)
	fl.set(f.hostA.AgentID, p.installedAs(t, "1.0.0", capsV1, []string{"fs.read"}, false))
	b := p.upBuild("1.1.0", capsV2)

	_, err := f.upgrade(&UpgradePluginRequest{}, b)
	ch := scopeRefusal(err)
	if ch == nil {
		t.Fatalf("err = %v, want scope_change_needs_approval", err)
	}
	if !ch.Known || ch.FromVersion != "1.0.0" || ch.ToVersion != "1.1.0" || len(ch.AddedFamilies) != 0 ||
		!slices.Equal(ch.Widened["fs.read"], []string{"/home"}) || !slices.Equal(ch.NewlyDeclared, []string{"process"}) ||
		!slices.Equal(ch.Granted, []string{"fs.read"}) || ch.Digest == "" {
		t.Fatalf("change = %+v", ch)
	}
	if fl.sent(f.hostA.AgentID) != nil {
		t.Fatal("pushed without approval")
	}
	// A digest of another change does not approve this one.
	if _, err := f.upgrade(&UpgradePluginRequest{Confirm: true, Digest: "0000"}, b); scopeRefusal(err) == nil {
		t.Fatalf("stale digest: %v", err)
	}
	out, err := f.upgrade(&UpgradePluginRequest{Confirm: true, Digest: ch.Digest}, b)
	if err != nil || out.Status != BulkInstallInstalled || out.FromVersion != "1.0.0" {
		t.Fatalf("confirmed upgrade: %+v, %v", out, err)
	}
	if got := fl.sent(f.hostA.AgentID).GetGrantedCapabilities(); !slices.Equal(got, []string{"fs.read"}) {
		t.Errorf("granted %v, want the kept grant [fs.read] (process stays ungranted)", got)
	}
	rec.Close()
	rows, _, err := f.db.Activities().List(context.Background(), storage.AllHosts(), storage.ActivityFilter{Actions: []string{"plugin.upgrade"}})
	if err != nil || len(rows) != 3 {
		t.Fatalf("plugin.upgrade rows = %d, %v", len(rows), err)
	}
	// The snapshot has the new version.
	got, _ := f.db.HostPlugins().ReportedByHost(context.Background(), f.hostA.ID)
	if len(got) != 1 || got[0].Version != "1.1.0" || got[0].PublisherKeyID != p.id {
		t.Errorf("snapshot = %+v", got)
	}
}

// An upgrade that changes nothing the plugin may do goes through; one
// that grants a new family counts as widening; a granted family the
// manifest does not request is refused.
func TestUpgradePluginGrants(t *testing.T) {
	f, fl, _ := upgradeFixture(t)
	p := newTestPublisher()
	p.trust(t, f.db)
	fl.set(f.hostA.AgentID, p.installedAs(t, "1.0.0", capsV1, []string{"fs.read", "exec"}, false))

	if out, err := f.upgrade(&UpgradePluginRequest{}, p.upBuild("1.0.1", capsV2Same)); err != nil || out.ScopeChange.Widens {
		t.Fatalf("same scope: %+v, %v", out, err)
	}
	fl.set(f.hostA.AgentID, p.installedAs(t, "1.0.0", capsV1, []string{"fs.read"}, false))
	_, err := f.upgrade(&UpgradePluginRequest{GrantedCapabilities: []string{"exec"}}, p.upBuild("1.0.1", capsV2Same))
	if ch := scopeRefusal(err); ch == nil || !slices.Equal(ch.AddedFamilies, []string{"exec"}) {
		t.Fatalf("granting exec: %v", err)
	}
	if _, err := f.upgrade(&UpgradePluginRequest{GrantedCapabilities: []string{"net.http"}}, p.upBuild("1.0.1", capsV2Same)); KindOf(err) != apierror.CodeInvalidArgument {
		t.Fatalf("undeclared grant: %v", err)
	}
	// A rollback that drops a granted family revokes it.
	fl.set(f.hostA.AgentID, p.installedAs(t, "1.1.0", capsV2, []string{"fs.read", "process"}, false))
	out, err := f.upgrade(&UpgradePluginRequest{}, p.upBuild("1.0.0", capsV1))
	if err != nil || !slices.Equal(out.ScopeChange.Revoked, []string{"process"}) || out.ScopeChange.Widens {
		t.Fatalf("rollback: %+v, %v", out, err)
	}
	if got := fl.sent(f.hostA.AgentID).GetGrantedCapabilities(); !slices.Equal(got, []string{"fs.read"}) {
		t.Errorf("rollback granted %v", got)
	}
}

// An agent that does not report declared scopes gives an unknown
// change, which needs approval and shows the whole new scope; the
// system publisher's builds need none; another publisher key needs
// approval; a plugin the agent lacks is not found.
func TestUpgradePluginUnknownScopeAndPublisher(t *testing.T) {
	f, fl, _ := upgradeFixture(t)
	p := newTestPublisher()
	p.trust(t, f.db)
	fl.set(f.hostA.AgentID, p.installedAs(t, "1.0.0", capsV1, []string{"fs.read"}, true))
	_, err := f.upgrade(&UpgradePluginRequest{}, p.upBuild("1.0.1", capsV2Same))
	ch := scopeRefusal(err)
	if ch == nil || ch.Known || !ch.Widens || len(ch.Scopes) != 2 {
		t.Fatalf("legacy agent: %+v, %v", ch, err)
	}

	other := newTestPublisher()
	other.trust(t, f.db)
	fl.set(f.hostA.AgentID, p.installedAs(t, "1.0.0", capsV1, []string{"fs.read"}, false))
	_, err = f.upgrade(&UpgradePluginRequest{}, other.upBuild("1.0.1", capsV1))
	if ch := scopeRefusal(err); ch == nil || !ch.PublisherChanged || ch.FromKeyID != p.id || ch.ToKeyID != other.id {
		t.Fatalf("other publisher: %+v, %v", ch, err)
	}

	fl.set(f.hostA.AgentID)
	if _, err := f.upgrade(&UpgradePluginRequest{}, p.upBuild("1.0.1", capsV1)); KindOf(err) != apierror.CodeNotFound {
		t.Fatalf("not installed: %v", err)
	}
}

// The system publisher's build of a plugin that every host has needs no
// approval. One that somebody chose asks again when a command changes, by an
// upgrade and by an install over it, and not when none does.
func TestSystemPluginUpgradeApproval(t *testing.T) {
	const command = "  commands:\n    - { name: redis, program: [/usr/bin/redis-cli], args: [%s], timeout_seconds: 8, max_output_kb: 16 }\nrequires_features: [fixed_commands]"
	info, keys := fmt.Sprintf(command, "INFO"), fmt.Sprintf(command, "KEYS")
	for _, tc := range []struct {
		name, caps        string
		mandatory, asking bool
	}{
		{"same commands", info, false, false},
		{"another command line", keys, false, true},
		{"one more permission, not granted", "  fs.read: { paths: [/etc] }\n" + info, false, false},
		{"another command line, on every host", keys, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.mandatory {
				all := MandatorySystemPlugins
				MandatorySystemPlugins = []string{upPlugin}
				t.Cleanup(func() { MandatorySystemPlugins = all })
			}
			f, fl, _ := upgradeFixture(t)
			sys := systemTestPublisher(t)
			was := sys.installedAs(t, "1.0.0", info, []string{"commands"}, false)
			fl.set(f.hostA.AgentID, was)
			b := sys.upBuild("1.0.1", tc.caps)
			b.GrantedCapabilities = []string{"commands"}

			_, err := installBuild(f, b, "system")
			if refused := scopeRefusal(err) != nil; refused != tc.asking || !refused && err != nil {
				t.Fatalf("install over it: %v, want asking = %v", err, tc.asking)
			}
			fl.set(f.hostA.AgentID, was)
			_, err = f.upgrade(&UpgradePluginRequest{}, b)
			ch := scopeRefusal(err)
			if (ch != nil) != tc.asking || ch == nil && err != nil {
				t.Fatalf("upgrade: %v, want asking = %v", err, tc.asking)
			}
			if ch != nil {
				if _, err := f.upgrade(&UpgradePluginRequest{ScopeApproval: ScopeApproval{Confirm: true, Digest: ch.Digest}}, b); err != nil {
					t.Fatalf("approved: %v", err)
				}
			}
			// The sync does the same by itself, and also waits for a new permission.
			granted, free, err := UpdateOfChosen(was, b.Manifest, sys.id)
			if err != nil || !slices.Equal(granted, []string{"commands"}) || free != (tc.caps == info) {
				t.Fatalf("by itself: %v with %v, %v", free, granted, err)
			}
		})
	}
}

// An uninstalled plugin that was chosen at the enrolment stays away, and the
// others that were chosen stay chosen.
func TestUninstallPluginUnchoosesIt(t *testing.T) {
	f, _, _ := upgradeFixture(t)
	ctx := t.Context()
	if err := f.db.Hosts().SetPluginSpecs(ctx, f.hostA.ID, []storage.PluginSpec{{PluginID: upPlugin}, {PluginID: "other"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.UninstallPlugin.Do(ctx, f.callers["admin"], &UninstallPluginRequest{
		HostTarget: HostTarget{Project: "A", AgentID: f.hostA.AgentID}, PluginID: upPlugin,
	}); err != nil {
		t.Fatal(err)
	}
	h, err := f.db.Hosts().GetByID(ctx, f.hostA.ID)
	if err != nil || len(h.PluginSpecs) != 1 || h.PluginSpecs[0].PluginID != "other" {
		t.Fatalf("chosen after the uninstall: %+v, %v", h.PluginSpecs, err)
	}
}

// The trust gate applies to an upgrade before the agent is asked.
func TestUpgradePluginTrustGate(t *testing.T) {
	f, fl, _ := upgradeFixture(t)
	p := newTestPublisher()
	fl.set(f.hostA.AgentID, p.installedAs(t, "1.0.0", capsV1, []string{"fs.read"}, false))
	_, err := f.upgrade(&UpgradePluginRequest{Confirm: true}, p.upBuild("1.0.1", capsV1))
	if refusedCode(err) != CodePublisherNotTrusted {
		t.Fatalf("err = %v, want publisher_not_trusted", err)
	}
	if fl.sent(f.hostA.AgentID) != nil {
		t.Fatal("pushed")
	}
}

// An install over an installed plugin is an upgrade: the same check.
func TestInstallPluginOverInstalledChecksScope(t *testing.T) {
	f, fl, _ := upgradeFixture(t)
	p := newTestPublisher()
	p.trust(t, f.db)
	fl.set(f.hostA.AgentID, p.installedAs(t, "1.0.0", capsV1, []string{"fs.read"}, false))
	b := p.upBuild("1.1.0", capsV2)
	b.GrantedCapabilities = []string{"fs.read"}
	_, err := installBuild(f, b, "inline")
	ch := scopeRefusal(err)
	if ch == nil || !slices.Equal(ch.Widened["fs.read"], []string{"/home"}) {
		t.Fatalf("err = %v", err)
	}
	if fl.sent(f.hostA.AgentID) != nil {
		t.Fatal("pushed without approval")
	}
	_, err = f.svc.InstallPlugin.Do(context.Background(), f.callers["admin"], &InstallPluginRequest{
		Project: "A", AgentID: f.hostA.AgentID, Source: "inline",
		Resolve: func(context.Context) (*PluginBuild, error) { return b, nil },
		Confirm: true,
	})
	if err != nil || fl.sent(f.hostA.AgentID) == nil {
		t.Fatalf("confirmed: %v", err)
	}
	// A fresh install needs no approval.
	fl.set(f.hostA.AgentID)
	if _, err := installBuild(f, b, "inline"); err != nil {
		t.Fatalf("fresh install: %v", err)
	}
}

// The preview reports the diff against the live installed plugin, the
// publisher's status (a refusal included), compatibility and the
// direction.
func TestPluginUpgradePreview(t *testing.T) {
	f, fl, _ := upgradeFixture(t)
	ctx := context.Background()
	p := newTestPublisher()
	fl.set(f.hostA.AgentID, p.installedAs(t, "1.10.0", capsV2, []string{"fs.read"}, false))
	b := p.upBuild("1.9.0", capsV1)
	b.Requirements = plugincompat.Requirements{Features: []string{"new_feature"}}
	preview := func(c *Caller) (*PluginUpgradePreview, error) {
		return f.svc.PluginUpgradePreview.Do(ctx, c, &PluginUpgradePreviewRequest{
			Project: "A", AgentID: f.hostA.AgentID, PluginID: upPlugin, Version: "1.9.0",
			Resolve: func(context.Context) (*PluginBuild, error) { return b, nil },
		})
	}
	out, err := preview(f.callers["admin"])
	if err != nil {
		t.Fatal(err)
	}
	if out.Direction != DirectionDowngrade || out.FromVersion != "1.10.0" || out.Publisher.Allowed ||
		out.Publisher.Code != CodePublisherNotTrusted || out.Publisher.KeyID != p.id || out.Compatible ||
		out.Incompatible.Code != "needs_agent_upgrade" || out.NeedsApproval ||
		!slices.Equal(out.ScopeChange.Narrowed["fs.read"], []string{"/home"}) {
		t.Fatalf("preview = %+v (change %+v)", out, out.ScopeChange)
	}
	for _, role := range []string{"viewer", "operator", "non-member"} {
		if _, err := preview(f.callers[role]); !Refused(err) {
			t.Errorf("%s: %v, want refused", role, err)
		}
	}
}

// A bulk upgrade resolves the build once, keeps each host's grant and
// reports each outcome: upgraded, up_to_date, needs_approval (also for
// a confirmation of another change), not installed, offline.
func TestBulkUpgradePluginOutcomes(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	same := mkTestHost(t, f, "A", "same", "ag-same")
	wide := mkTestHost(t, f, "A", "wide", "ag-wide")
	wide2 := mkTestHost(t, f, "A", "wide2", "ag-wide2")
	none := mkTestHost(t, f, "A", "none", "ag-none")
	current := mkTestHost(t, f, "A", "current", "ag-current")
	off := mkTestHost(t, f, "A", "off", "ag-off")
	fl, deps := newPluginFleet(t, same.AgentID, wide.AgentID, wide2.AgentID, none.AgentID, current.AgentID)
	deps.DB = f.db
	f.svc = New(deps)
	rec := activity.New(f.db)
	activity.SetRecorder(rec)
	t.Cleanup(func() { activity.SetRecorder(nil) })
	p := newTestPublisher()
	p.trust(t, f.db)
	fl.set(same.AgentID, p.installedAs(t, "1.0.0", capsHome, []string{"fs.read", "exec"}, false))
	fl.set(wide.AgentID, p.installedAs(t, "1.0.0", capsV1, []string{"fs.read"}, false))
	// Another base version: another change.
	fl.set(wide2.AgentID, p.installedAs(t, "0.9.0", capsV1, []string{"fs.read"}, true))
	fl.set(current.AgentID, p.installedAs(t, "1.1.0", capsV1, []string{"fs.read"}, false))
	b := p.upBuild("1.1.0", capsHome)
	var resolved atomic.Int32
	agents := []string{same.AgentID, wide.AgentID, wide2.AgentID, none.AgentID, current.AgentID, off.AgentID}
	run := func(a ScopeApproval) *BulkInstallResult {
		t.Helper()
		res, err := f.svc.BulkUpgradePlugin.Do(ctx, f.callers["admin"], &BulkUpgradePluginRequest{
			Project: "A", Agents: agents, PluginID: upPlugin, Version: "1.1.0", ScopeApproval: a,
			Resolve: func(context.Context) (*PluginBuild, error) { resolved.Add(1); return b, nil },
		})
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	res := run(ScopeApproval{})
	if resolved.Load() != 1 {
		t.Errorf("resolved %d times", resolved.Load())
	}
	status := func(res *BulkInstallResult) map[string]string {
		out := map[string]string{}
		for _, r := range res.Replies {
			out[r.AgentID] = r.Status
		}
		return out
	}
	want := map[string]string{
		same.AgentID: BulkInstallInstalled, wide.AgentID: BulkInstallNeedsApproval, wide2.AgentID: BulkInstallNeedsApproval,
		none.AgentID: BulkInstallFailed, current.AgentID: BulkInstallUpToDate, off.AgentID: BulkInstallOffline,
	}
	if got := status(res); !mapsEqual(got, want) {
		t.Fatalf("outcomes = %v, want %v", got, want)
	}
	if got := sortedSet(fl.sent(same.AgentID).GetGrantedCapabilities()); !slices.Equal(got, []string{"exec", "fs.read"}) {
		t.Errorf("same host granted %v, want its own grant", got)
	}
	if r := res.Replies[3]; r.Code != CodePluginNotInstalled {
		t.Errorf("not installed reply %+v", r)
	}
	digest := res.Replies[1].ScopeChange.Digest
	if digest == "" || digest == res.Replies[2].ScopeChange.Digest {
		t.Fatalf("digests %q / %q", digest, res.Replies[2].ScopeChange.Digest)
	}
	meta := auditMeta(t, f, rec, "plugin.upgrade.bulk")
	if meta["needs_approval"] != 2.0 || meta["up_to_date"] != 1.0 || meta["installed"] != 1.0 || meta["offline"] != 1.0 {
		t.Errorf("audit meta %v", meta)
	}

	// Confirming in bulk needs the digest of the change it approves.
	if _, err := f.svc.BulkUpgradePlugin.Do(ctx, f.callers["admin"], &BulkUpgradePluginRequest{
		Project: "A", Agents: agents, PluginID: upPlugin, Version: "1.1.0",
		Confirm: true,
		Resolve: func(context.Context) (*PluginBuild, error) { return b, nil },
	}); KindOf(err) != apierror.CodeInvalidArgument {
		t.Fatalf("confirm without digest: %v", err)
	}
	activity.SetRecorder(activity.New(f.db))
	fl.set(same.AgentID, p.installedAs(t, "1.1.0", capsV1, []string{"fs.read"}, false))
	res = run(ScopeApproval{Confirm: true, Digest: digest})
	want[same.AgentID], want[wide.AgentID] = BulkInstallUpToDate, BulkInstallInstalled
	if got := status(res); !mapsEqual(got, want) {
		t.Fatalf("confirmed outcomes = %v, want %v (wide2 has another change)", got, want)
	}
	if fl.sent(wide2.AgentID) != nil {
		t.Error("wide2 got the build")
	}
}

func mapsEqual(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}

// A bulk upgrade signed by an untrusted key reaches no agent.
func TestBulkUpgradePluginTrustGate(t *testing.T) {
	f, fl, _ := upgradeFixture(t)
	p := newTestPublisher()
	fl.set(f.hostA.AgentID, p.installedAs(t, "1.0.0", capsV1, []string{"fs.read"}, false))
	_, err := f.svc.BulkUpgradePlugin.Do(context.Background(), f.callers["admin"], &BulkUpgradePluginRequest{
		Project: "A", Agents: []string{f.hostA.AgentID}, PluginID: upPlugin, Version: "1.0.1",
		Resolve: func(context.Context) (*PluginBuild, error) { return p.upBuild("1.0.1", capsV1), nil },
	})
	if refusedCode(err) != CodePublisherNotTrusted || fl.sent(f.hostA.AgentID) != nil {
		t.Fatalf("err = %v", err)
	}
}

// A bulk install over hosts that have the plugin checks each one.
func TestBulkInstallPluginOverInstalled(t *testing.T) {
	f, fl, _ := upgradeFixture(t)
	p := newTestPublisher()
	p.trust(t, f.db)
	fl.set(f.hostA.AgentID, p.installedAs(t, "1.0.0", capsV1, []string{"fs.read"}, false))
	b := p.upBuild("1.1.0", capsV2)
	b.GrantedCapabilities = []string{"fs.read"}
	req := &BulkInstallPluginRequest{
		Project: "A", Agents: []string{f.hostA.AgentID}, Source: "inline",
		Resolve: func(context.Context) (*PluginBuild, error) { return b, nil },
	}
	res, err := f.svc.BulkInstallPlugin.Do(context.Background(), f.callers["admin"], req)
	if err != nil || res.Replies[0].Status != BulkInstallNeedsApproval || res.Replies[0].FromVersion != "1.0.0" {
		t.Fatalf("bulk install: %+v, %v", res, err)
	}
	// A dry run says also that the host's version was withdrawn.
	f.svc.market, req.DryRun = fakeMarket{withdrawn: map[string]string{"1.0.0": "sends data away"}}, true
	if res, err = f.svc.BulkInstallPlugin.Do(context.Background(), f.callers["admin"], req); err != nil || res.Replies[0].WithdrawnReason != "sends data away" {
		t.Errorf("dry run: %+v, %v", res, err)
	}
}

// fakeMarket is a marketplace index of fixed rows.
type fakeMarket struct {
	rows      []corepkg.PluginRow
	withdrawn map[string]string // by version, of plugin x and upPlugin
}

func (m fakeMarket) Search(context.Context, string) ([]corepkg.PluginRow, error) { return m.rows, nil }
func (m fakeMarket) Versions(_ context.Context, id string) ([]corepkg.PluginRow, error) {
	var out []corepkg.PluginRow
	for _, r := range m.rows {
		if r.PluginID == id {
			out = append(out, r)
		}
	}
	return out, nil
}
func (fakeMarket) LastRefresh(context.Context) (corepkg.RefreshStatus, bool, error) {
	return corepkg.RefreshStatus{}, false, nil
}
func (m fakeMarket) Withdrawn(_ context.Context, id string) (map[string]string, error) {
	if id != "x" && id != upPlugin {
		return nil, nil
	}
	return m.withdrawn, nil
}
func (fakeMarket) Configured() bool                     { return true }
func (fakeMarket) Official() (available, used bool)     { return false, false }
func (fakeMarket) Refresh(context.Context) (int, error) { return 0, nil }

// Available updates compare versions by semver and offer only versions
// signed by the installed key.
func TestPluginUpdates(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	p, other := newTestPublisher(), newTestPublisher()
	h2 := mkTestHost(t, f, "A", "h2", "ag-h2")
	h3 := mkTestHost(t, f, "A", "h3", "ag-h3")
	row := func(id, v string, pub testPublisher) corepkg.PluginRow {
		return corepkg.PluginRow{PluginID: id, Version: v, PublisherPubkey: []byte(pub.file), PublisherKeyID: pub.id}
	}
	f.svc = New(Deps{DB: f.db, Marketplace: fakeMarket{rows: []corepkg.PluginRow{
		row("x", "1.9.0", p), row("x", "1.10.0", p), row("x", "2.0.0", other), row("y", "3.0.0", other),
	}, withdrawn: map[string]string{"1.2.0": "sends data away"}}})
	report := func(h *storage.Host, ps ...storage.ReportedPlugin) {
		t.Helper()
		if err := f.db.HostPlugins().ReplaceReported(ctx, h.ID, ps, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	report(f.hostA, storage.ReportedPlugin{PluginID: "x", Version: "1.9.0", PublisherKeyID: p.id},
		storage.ReportedPlugin{PluginID: "y", Version: "1.0.0", PublisherKeyID: p.id})
	report(h2, storage.ReportedPlugin{PluginID: "x", Version: "1.10.0", PublisherKeyID: p.id})
	report(h3, storage.ReportedPlugin{PluginID: "x", Version: "1.2.0", PublisherKeyID: p.id})
	report(f.dbB, storage.ReportedPlugin{PluginID: "x", Version: "0.1.0", PublisherKeyID: p.id})

	// h3 went away: behind, but out of reach.
	if _, err := f.db.ExecContext(ctx, `UPDATE hosts SET last_seen_at = ? WHERE id = ?`, time.Now().Add(-time.Hour).UTC(), h3.ID); err != nil {
		t.Fatal(err)
	}

	out, err := f.svc.PluginUpdates.Do(ctx, f.callers["admin"], &PluginUpdatesRequest{Project: "A"})
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Plugins) != 2 || out.NextCursor != "" {
		t.Fatalf("updates = %+v", out)
	}
	x, y := out.Plugins[0], out.Plugins[1]
	if x.PluginID != "x" || x.LatestVersion != "1.10.0" || x.HostsBehind != 2 || x.OnlineHostsBehind != 1 || x.PublisherStatus != PublisherMarketplace ||
		len(x.Installed) != 3 || x.Installed[0].Version != "1.10.0" || x.Installed[2].Version != "1.2.0" {
		t.Errorf("x = %+v", x)
	}
	behind := []string{"ag-h3", f.hostA.AgentID}
	slices.Sort(behind)
	if !slices.Equal(x.BehindAgentIDs, behind) {
		t.Errorf("behind_agent_ids = %v, want %v", x.BehindAgentIDs, behind)
	}
	if x.Installed[2].WithdrawnReason != "sends data away" || x.Installed[0].WithdrawnReason != "" ||
		!slices.Equal(x.WithdrawnHosts, []HostRef{{ID: h3.ID, Name: "h3"}}) {
		t.Errorf("withdrawn: %+v, on %+v", x.Installed, x.WithdrawnHosts)
	}
	// y's only listed version is signed by another key: no update.
	if y.LatestVersion != "" || y.WithdrawnHosts != nil || y.HostsBehind != 0 || y.PublisherStatus != PublisherUnknown {
		t.Errorf("y = %+v", y)
	}
	// A plugin that comes with the server has its version from there, but not one
	// that every host gets anyway.
	f.svc.included = func(string) string { return "1.1.0" }
	sys := pluginbundle.SystemPublisherKeyID()
	report(f.dbB, storage.ReportedPlugin{PluginID: upPlugin, Version: "1.0.0", PublisherKeyID: sys},
		storage.ReportedPlugin{PluginID: MandatorySystemPlugins[0], Version: "1.0.0", PublisherKeyID: sys})
	own, err := f.svc.PluginUpdates.Do(ctx, f.callers["global-admin"], &PluginUpdatesRequest{Project: "B"})
	if err != nil || len(own.Plugins) != 2 || own.Plugins[0].LatestVersion != "1.1.0" || own.Plugins[0].HostsBehind != 1 || own.Plugins[1].LatestVersion != "" {
		t.Fatalf("of the server: %+v, %v", own, err)
	}
	page, err := f.svc.PluginUpdates.Do(ctx, f.callers["admin"], &PluginUpdatesRequest{Project: "A", Limit: "1"})
	if err != nil || len(page.Plugins) != 1 || page.NextCursor == "" {
		t.Fatalf("page = %+v, %v", page, err)
	}
	if _, err := f.svc.PluginUpdates.Do(ctx, f.callers["admin"], &PluginUpdatesRequest{Project: "A", Cursor: "!"}); KindOf(err) != apierror.CodeInvalidArgument {
		t.Errorf("bad cursor: %v", err)
	}
	for _, role := range []string{"viewer", "operator", "non-member"} {
		if _, err := f.svc.PluginUpdates.Do(ctx, f.callers[role], &PluginUpdatesRequest{Project: "A"}); !Refused(err) {
			t.Errorf("%s: %v, want refused", role, err)
		}
	}
}

// Listing, uninstalling and enabling keep the snapshot current.
func TestPluginSnapshotWrites(t *testing.T) {
	f, fl, _ := upgradeFixture(t)
	ctx := context.Background()
	p := newTestPublisher()
	fl.set(f.hostA.AgentID, p.installedAs(t, "1.0.0", capsV1, []string{"fs.read"}, false))
	target := HostTarget{Project: "A", AgentID: f.hostA.AgentID}
	if _, err := f.svc.ListPlugins.Do(ctx, f.callers["admin"], &PluginsRequest{HostTarget: target}); err != nil {
		t.Fatal(err)
	}
	got, _ := f.db.HostPlugins().ReportedByHost(ctx, f.hostA.ID)
	if len(got) != 1 || got[0].Version != "1.0.0" || len(got[0].Scopes) != 3 || !got[0].Enabled {
		t.Fatalf("after list: %+v", got)
	}
	snapshotEnabled(ctx, f.db, f.hostA.ID, upPlugin, false)
	snapshotRemoved(ctx, f.db, f.hostA.ID, upPlugin)
	if got, _ := f.db.HostPlugins().ReportedByHost(ctx, f.hostA.ID); len(got) != 0 {
		t.Fatalf("after remove: %+v", got)
	}
}

// list_plugins gives each plugin its publisher key's status, pages for
// bounded origins and records the read for them.
func TestListPluginsPublisherStatusAndPaging(t *testing.T) {
	f, fl, rec := upgradeFixture(t)
	ctx := context.Background()
	p := newTestPublisher()
	sys := &v2pb.PluginInfo{Id: "sys", Version: "1.0.0", PublisherKeyId: pluginbundle.SystemPublisherKeyID()}
	fl.set(f.hostA.AgentID, p.installedAs(t, "1.0.0", capsV1, nil, false), sys)
	if _, err := f.db.PluginPublishers().RecordSeen(ctx, p.id, "", "test", 1); err != nil {
		t.Fatal(err)
	}
	target := HostTarget{Project: "A", AgentID: f.hostA.AgentID}
	first, err := f.svc.ListPlugins.Do(ctx, f.callers["admin"], &PluginsRequest{HostTarget: target, Limit: 1})
	if err != nil {
		t.Fatal(err)
	}
	if len(first.Plugins) != 1 || first.NextCursor == "" || first.Plugins[0].PublisherStatus != PublisherUnknown {
		t.Fatalf("page 1 = %+v", first)
	}
	if len(first.Plugins[0].DeclaredScopes) == 0 || first.Plugins[0].GrantedCapabilities == nil {
		t.Fatalf("plugin view = %+v", first.Plugins[0])
	}
	second, err := f.svc.ListPlugins.Do(ctx, f.callers["admin"], &PluginsRequest{HostTarget: target, Cursor: first.NextCursor})
	if err != nil {
		t.Fatal(err)
	}
	if len(second.Plugins) != 1 || second.NextCursor != "" || second.Plugins[0].PublisherStatus != PublisherSystem {
		t.Fatalf("page 2 = %+v", second)
	}
	rec.Close()
	rows, _, err := f.db.Activities().List(ctx, storage.AllHosts(), storage.ActivityFilter{Actions: []string{"plugin.list"}})
	if err != nil || len(rows) != 2 {
		t.Fatalf("plugin.list activity = %d rows, %v", len(rows), err)
	}
	f.svc.market = fakeMarket{withdrawn: map[string]string{"1.0.0": "sends data away"}}
	fl.set(f.hostA.AgentID, &v2pb.PluginInfo{Id: "x", Version: "1.0.0"}, &v2pb.PluginInfo{Id: "sys", Version: "1.0.0"})
	marked, err := f.svc.ListPlugins.Do(ctx, f.callers["admin"], &PluginsRequest{HostTarget: target})
	if err != nil || marked.Plugins[0].WithdrawnReason != "sends data away" || marked.Plugins[1].WithdrawnReason != "" {
		t.Errorf("withdrawn = %+v, %v", marked, err)
	}
}
