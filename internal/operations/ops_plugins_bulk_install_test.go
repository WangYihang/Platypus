package operations

import (
	"context"
	"fmt"
	"io"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/jedisct1/go-minisign"
	"google.golang.org/protobuf/proto"

	"github.com/WangYihang/Platypus/internal/activity"
	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/pluginbundle"
	"github.com/WangYihang/Platypus/internal/plugincompat"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// fakePluginAgents registers agents whose plugin-management streams
// are answered by handle(agentID, request, stream).
func fakePluginAgents(t *testing.T, handle func(agentID string, req *v2pb.PluginMgmtRequest, stream io.ReadWriteCloser), agentIDs ...string) *core.AgentLinkService {
	t.Helper()
	svc := core.NewAgentLinkService()
	for _, id := range agentIDs {
		svc.Register(id, fakeStreamSession(t, func(hdr *v2pb.StreamHeader, stream io.ReadWriteCloser) {
			var req v2pb.PluginMgmtRequest
			_ = proto.Unmarshal(hdr.Metadata, &req)
			handle(id, &req, stream)
		}))
	}
	return svc
}

// emptyList answers a list request with no plugins, the agent's list
// before an install, and reports whether req was one.
func emptyList(req *v2pb.PluginMgmtRequest, stream io.Writer) bool {
	if req.GetList() == nil {
		return false
	}
	_ = link.WriteFrame(stream, &v2pb.PluginMgmtResponse{Result: &v2pb.PluginMgmtResponse_List{List: &v2pb.PluginListResponse{}}})
	return true
}

// readBuild reads a whole build off an install stream.
func readBuild(stream io.Reader) error {
	for {
		var c v2pb.PluginInstallChunk
		if err := link.ReadFrame(stream, &c); err != nil {
			return err
		}
		if c.GetLast() && c.GetKind() == v2pb.PluginInstallChunk_KIND_SIGNATURE {
			return nil
		}
	}
}

// installReply reads the build and answers with the given terminal frame.
func installReply(stream io.ReadWriteCloser, last *v2pb.PluginInstallProgress) {
	if readBuild(stream) != nil {
		return
	}
	_ = link.WriteFrame(stream, &v2pb.PluginInstallProgress{Phase: v2pb.PluginInstallProgress_PHASE_VERIFY_SIG})
	_ = link.WriteFrame(stream, last)
}

// testBuild resolves com.example.x@1.0.0 signed by bulkTestPublisher,
// which the tests that get past the publisher check trust.
func testBuild(resolved *atomic.Int32) func(context.Context) (*PluginBuild, error) {
	return func(context.Context) (*PluginBuild, error) {
		resolved.Add(1)
		b := bulkTestPublisher.sign("com.example.x", "1.0.0", bulkTestPublisher.manifest("com.example.x", "1.0.0"), []byte("w"))
		b.GrantedCapabilities = []string{"log"}
		b.Requirements = plugincompat.Requirements{Features: []string{"new_feature"}}
		return b, nil
	}
}

// countVerified counts how often a build's signature is checked.
func countVerified(t *testing.T, n *atomic.Int32) {
	t.Helper()
	verify := verifyPackage
	verifyPackage = func(pk minisign.PublicKey, manifest, wasm, sig []byte) (*pluginbundle.Manifest, error) {
		n.Add(1)
		return verify(pk, manifest, wasm, sig)
	}
	t.Cleanup(func() { verifyPackage = verify })
}

// A bulk install resolves and verifies the build once, sends it to every agent (a
// repeated one once), and reports each outcome: installed, failed with
// the agent's error code, offline, and incompatible (an agent that
// lacks a feature the build needs gets nothing). One activity row
// records the selector and the counts.
func TestBulkInstallPluginOutcomesAndAudit(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	conflict := mkTestHost(t, f, "A", "conflict-a", "ag-conflict-a")
	offline := mkTestHost(t, f, "A", "off-a", "ag-off-a")
	adv := &plugincompat.Advertisement{Features: []string{"new_feature"}}
	for _, id := range []string{f.hostA.AgentID, conflict.AgentID, offline.AgentID} {
		if err := f.db.Hosts().SetAgentSupport(ctx, id, adv); err != nil {
			t.Fatal(err)
		}
	}
	// f.dbA advertised nothing: a legacy agent without new_feature.

	var mu sync.Mutex
	var sent []string
	links := fakePluginAgents(t, func(agentID string, req *v2pb.PluginMgmtRequest, stream io.ReadWriteCloser) {
		if emptyList(req, stream) {
			return
		}
		in := req.GetInstall()
		mu.Lock()
		sent = append(sent, agentID)
		mu.Unlock()
		if in.GetPluginId() != "com.example.x" || !slices.Equal(in.GetGrantedCapabilities(), []string{"log"}) || in.GetActor() != "user:"+f.callers["admin"].UserID {
			t.Errorf("%s: install request %+v", agentID, in)
		}
		if agentID == conflict.AgentID {
			installReply(stream, &v2pb.PluginInstallProgress{
				Phase: v2pb.PluginInstallProgress_PHASE_FAILED, ErrorCode: "publisher_key_conflict", ErrorMessage: "key id pinned to another key",
			})
			return
		}
		installReply(stream, &v2pb.PluginInstallProgress{Phase: v2pb.PluginInstallProgress_PHASE_INSTALLED})
	}, f.hostA.AgentID, conflict.AgentID, f.dbA.AgentID)
	f.svc = New(Deps{DB: f.db, Links: links})
	bulkTestPublisher.trust(t, f.db)
	rec := activity.New(f.db)
	activity.SetRecorder(rec)
	t.Cleanup(func() { activity.SetRecorder(nil) })

	var resolved, verified atomic.Int32
	countVerified(t, &verified)
	agents := []string{f.hostA.AgentID, conflict.AgentID, offline.AgentID, f.dbA.AgentID, f.hostA.AgentID}
	// A dry run finds the same up to the push. That it sends and records
	// nothing shows in the checks of sent and of the one activity row.
	dry, err := f.svc.BulkInstallPlugin.Do(ctx, f.callers["admin"], &BulkInstallPluginRequest{
		Project: "A", Agents: agents, Source: "inline", Resolve: testBuild(new(atomic.Int32)), DryRun: true,
	})
	if err != nil || dry.Task != nil {
		t.Fatalf("dry run: %+v, %v", dry, err)
	}
	var found []string
	for _, r := range dry.Replies {
		found = append(found, r.AgentID+" "+r.Status)
	}
	if want := []string{
		f.hostA.AgentID + " ready", conflict.AgentID + " ready", offline.AgentID + " offline", f.dbA.AgentID + " incompatible",
	}; !slices.Equal(found, want) {
		t.Errorf("dry run found %v, want %v", found, want)
	}
	verified.Store(0)
	res, err := f.svc.BulkInstallPlugin.Do(ctx, f.callers["admin"], &BulkInstallPluginRequest{
		Project: "A", Agents: agents, Selector: "tag:env=prod",
		Source:  "inline",
		Resolve: testBuild(&resolved),
	})
	if err != nil {
		t.Fatal(err)
	}
	if resolved.Load() != 1 {
		t.Errorf("build resolved %d times, want once", resolved.Load())
	}
	if verified.Load() != 1 {
		t.Errorf("build verified %d times, want once", verified.Load())
	}
	if res.PluginID != "com.example.x" || res.Version != "1.0.0" {
		t.Errorf("result names %s@%s", res.PluginID, res.Version)
	}
	want := map[string]string{
		f.hostA.AgentID:  BulkInstallInstalled,
		conflict.AgentID: BulkInstallFailed,
		offline.AgentID:  BulkInstallOffline,
		f.dbA.AgentID:    BulkInstallIncompatible,
	}
	if len(res.Replies) != len(want) {
		t.Fatalf("%d replies, want %d: %+v", len(res.Replies), len(want), res.Replies)
	}
	for i, r := range res.Replies {
		if r.AgentID != agents[i] {
			t.Errorf("reply %d is %s, want %s (request order)", i, r.AgentID, agents[i])
		}
		if r.Status != want[r.AgentID] {
			t.Errorf("%s: status %q, want %q (%+v)", r.AgentID, r.Status, want[r.AgentID], r)
		}
	}
	if r := res.Replies[1]; r.Code != "publisher_key_conflict" || r.Error != "key id pinned to another key" || len(r.Progress) != 2 {
		t.Errorf("failed reply: %+v", r)
	}
	if r := res.Replies[3]; r.Code != "needs_agent_upgrade" || !slices.Equal(r.Missing, []string{"feature new_feature"}) {
		t.Errorf("incompatible reply: %+v", r)
	}
	slices.Sort(sent)
	if wantSent := []string{f.hostA.AgentID, conflict.AgentID}; !slices.Equal(sent, slices.Sorted(slices.Values(wantSent))) {
		t.Errorf("installs sent to %v, want %v (once each, none to the incompatible agent)", sent, wantSent)
	}

	meta := auditMeta(t, f, rec, "plugin.install.bulk")
	for k, v := range map[string]any{
		"selector": "tag:env=prod", "source": "inline", "plugin_id": "com.example.x", "version": "1.0.0",
		"agents": 4.0, "installed": 1.0, "failed": 1.0, "offline": 1.0, "incompatible": 1.0, "in_progress": 0.0,
		"publisher_key_id": bulkTestPublisher.id, "publisher_status": PublisherTrusted,
	} {
		if meta[k] != v {
			t.Errorf("audit meta %s = %v, want %v (%v)", k, meta[k], v, meta)
		}
	}
}

// A bulk install is refused as a whole, before the build is fetched,
// when the caller lacks plugins:manage in the project, names an agent
// of another project (by name), or names more than MaxBulkAgents.
func TestBulkInstallPluginRefusals(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	var resolved atomic.Int32
	do := func(c *Caller, agents []string) error {
		req := &BulkInstallPluginRequest{Project: "A", Agents: agents, Source: "inline", Resolve: testBuild(&resolved)}
		_, err := f.svc.BulkInstallPlugin.Do(ctx, c, req)
		req.DryRun = true
		if _, dry := f.svc.BulkInstallPlugin.Do(ctx, c, req); fmt.Sprint(dry) != fmt.Sprint(err) {
			t.Errorf("dry run: %v, want the refusal of the install: %v", dry, err)
		}
		return err
	}
	for _, role := range []string{"viewer", "operator", "non-member"} {
		if err := do(f.callers[role], []string{f.hostA.AgentID}); KindOf(err) != apierror.CodeForbidden {
			t.Errorf("%s: %v, want forbidden", role, err)
		}
	}
	err := do(f.callers["admin"], []string{f.hostA.AgentID, f.dbB.AgentID})
	if KindOf(err) != apierror.CodeForbidden || err.Error() != "agent "+f.dbB.AgentID+" not in project A" {
		t.Errorf("agent of B: %v, want it named", err)
	}
	many := make([]string, MaxBulkAgents+1)
	for i := range many {
		many[i] = "ag-" + strconv.Itoa(i)
	}
	if err := do(f.callers["admin"], many); KindOf(err) != apierror.CodeInvalidArgument {
		t.Errorf("%d agents: %v, want invalid argument", len(many), err)
	}
	if err := do(f.callers["admin"], nil); KindOf(err) != apierror.CodeInvalidArgument {
		t.Errorf("no agents: %v, want invalid argument", err)
	}
	if resolved.Load() != 0 {
		t.Errorf("build resolved %d times on refused calls", resolved.Load())
	}
}
