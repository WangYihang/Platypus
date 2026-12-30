package operations

import (
	"context"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// The script runs once on a host that comes later: after its approval, when it
// can run commands, as who saved the script. It outlives a stopped server, and
// stops when that person may no longer.
func TestScriptOnNewHosts(t *testing.T) {
	f := newScripted(t)
	ctx, op, on := context.Background(), f.callers["operator"], true
	if _, err := f.svc.UpdateScript.Do(ctx, op, &UpdateScriptRequest{
		ScriptRequest: f.named(), Revision: 1, ScriptFields: ScriptFields{NewHosts: &on, Schedule: &storage.Schedule{}},
	}); err != nil {
		t.Fatal(err)
	}
	look := func(s *Service) {
		t.Helper()
		if err := s.startOnNewHosts(ctx); err != nil {
			t.Fatal(err)
		}
	}
	runs := func(h *storage.Host, n int) []NewHostRunView {
		t.Helper()
		res, err := f.svc.NewHostRuns.Do(ctx, op, &NewHostRunsRequest{HostTarget{Project: "A", Host: h.ID}})
		if err != nil || len(res.Runs) != n {
			t.Fatalf("runs on %s: %+v, %v, want %d", h.Hostname, res, err, n)
		}
		return res.Runs
	}
	arrive := func(name string) *storage.Host {
		t.Helper()
		h := mkTestHost(t, f.fixture, "A", name, "ag-"+name)
		if err := f.db.HostPlugins().Upsert(ctx, storage.HostPluginUpsert{HostID: h.ID, PluginID: "com.platypus.sys-process", State: storage.HostPluginInstalled}); err != nil {
			t.Fatal(err)
		}
		return h
	}
	approve := func(h *storage.Host) {
		t.Helper()
		if err := f.db.Hosts().Approve(ctx, h.ID, "u-a-admin", "", f.now); err != nil {
			t.Fatal(err)
		}
	}
	connect := func(h *storage.Host) {
		f.server.links.Register(h.AgentID, fakeAgentSession(t, func(req *v2pb.RpcRequest) *v2pb.RpcResponse {
			f.mu.Lock()
			defer f.mu.Unlock()
			f.runs = append(f.runs, req.GetExec())
			return execReply(0, "ok")
		}))
	}

	look(f.svc)
	first := arrive("new-1")
	connect(first)
	look(f.svc)
	runs(first, 0)
	approve(first)
	// The server stops before it sends anything; the next one goes on.
	dying := newBulkServer(f.db, f.server.links, "s/2", bulkPointClaim)
	look(dying.svc)
	waitClosed(t, "the server to stop", dying.killed)
	task := runs(first, 1)[0].TaskID
	f.server.run(t)
	if h := ended(t, f.db, task)["ag-new-1"]; h.State != storage.BulkSucceeded {
		t.Errorf("ended %+v", h)
	}
	look(f.svc)
	if v := runs(first, 1)[0]; v.TaskID != task || v.State != storage.BulkSucceeded || v.ScriptID != f.script.ID || len(f.runs) != 1 {
		t.Errorf("run %+v, sent %d times", v, len(f.runs))
	}
	if last := f.get(t).LastRun; last == nil || !last.NewHosts || last.Scheduled || last.CreatedBy != "u-a-operator" {
		t.Errorf("last run %+v", last)
	}

	// A look-only one has no plugin for commands. The task says once that nothing runs.
	looks := mkTestHost(t, f.fixture, "A", "looks", "ag-looks")
	setLookOnly(t, f.db, looks.AgentID)
	connect(looks)
	approve(looks)
	for range 2 {
		look(f.svc)
		if v := runs(looks, 1)[0]; v.State != storage.BulkCancelled || v.Code != bulkCodeLookOnly || v.Waiting || len(f.runs) != 1 {
			t.Errorf("on a look-only host %+v, sent %d times", v, len(f.runs))
		}
		f.now = f.now.Add(24 * time.Hour)
	}

	// One that is perhaps an old host waits for a decision.
	again := f.enrollAs(t, "ag-again", first.MachineID, storage.HostApprovalApproved)
	if again.ConflictHostID != first.ID {
		t.Fatalf("not marked: %+v", again)
	}
	offline := arrive("new-2")
	approve(offline)
	look(f.svc)
	runs(offline, 0)

	if err := f.db.Projects().RemoveMember(ctx, "A", "u-a-operator"); err != nil {
		t.Fatal(err)
	}
	connect(offline)
	look(f.svc)
	if v, err := f.db.Scripts().Get(ctx, f.script.ID); err != nil || v.StoppedAt != f.now.UnixMilli() || !v.NewHosts {
		t.Fatalf("after the right was gone %+v, %v", v, err)
	}
	// Whoever saves it lets it catch up.
	op = f.callers["admin"]
	if _, err := f.svc.UpdateScript.Do(ctx, op, &UpdateScriptRequest{ScriptRequest: f.named(), Revision: 2}); err != nil {
		t.Fatal(err)
	}
	look(f.svc)
	ended(t, f.db, runs(offline, 1)[0].TaskID)
}

// Which hosts have to wait although they are approved and online.
func TestNewHostsWait(t *testing.T) {
	f := newScripted(t)
	ctx, now := context.Background(), time.Now()
	v := &storage.Script{ProjectID: "A", Name: "x", Text: "true", Interpreter: "sh", TimeoutSec: 1, UpdatedBy: "u", NewHosts: true}
	if err := f.db.Scripts().Create(ctx, v, MaxScripts, now); err != nil {
		t.Fatal(err)
	}
	add := func(agent, machine string, approval storage.HostApprovalStatus) *storage.Host {
		t.Helper()
		h := f.enrollAs(t, agent, machine, approval)
		if err := f.db.HostPlugins().Upsert(ctx, storage.HostPluginUpsert{HostID: h.ID, PluginID: "com.platypus.sys-process", State: storage.HostPluginInstalled}); err != nil {
			t.Fatal(err)
		}
		f.server.links.Register(agent, fakeAgentSession(t, func(*v2pb.RpcRequest) *v2pb.RpcResponse { return execReply(0, "") }))
		return h
	}
	add("ag-known", "m-known", storage.HostApprovalApproved)
	add("ag-nameless", "", storage.HostApprovalApproved)
	marked := add("ag-marked", "", storage.HostApprovalApproved)
	if _, err := f.db.ExecContext(ctx, `UPDATE hosts SET conflict_host_id = ?, conflict_field = 'machine_id' WHERE id = ?`, f.hostA.ID, marked.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.ExecContext(ctx, `UPDATE hosts SET last_seen_at = ? WHERE id = ?`, now.Add(-time.Hour), f.hostA.ID); err != nil {
		t.Fatal(err)
	}
	for _, step := range []struct {
		after time.Duration
		want  []string
	}{{0, []string{"ag-known"}}, {newHostSettles, []string{"ag-known", "ag-nameless"}}} {
		f.now = now.Add(step.after + time.Second)
		got, err := f.svc.newHostsOf(ctx, v)
		if err != nil || len(got) != len(step.want) || got[0] != step.want[0] || got[len(got)-1] != step.want[len(got)-1] {
			t.Errorf("after %s: %v, %v, want %v", step.after, got, err, step.want)
		}
	}
}

// A script that somebody with a limit to chosen hosts saved before the limit runs
// on the new hosts that they see, and leaves the others alone.
func TestScriptOnNewHostsOfALimit(t *testing.T) {
	f := newScripted(t)
	ctx, op, on := t.Context(), f.callers["operator"], true
	if _, err := f.svc.UpdateScript.Do(ctx, op, &UpdateScriptRequest{
		ScriptRequest: f.named(), Revision: 1, ScriptFields: ScriptFields{NewHosts: &on, Schedule: &storage.Schedule{}},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Exec(`UPDATE project_members SET host_tags = '["role=web"]' WHERE user_id = ?`, op.UserID); err != nil {
		t.Fatal(err)
	}
	arrive := func(name string) *storage.Host {
		h := mkTestHost(t, f.fixture, "A", name, "ag-"+name)
		if err := f.db.HostPlugins().Upsert(ctx, storage.HostPluginUpsert{HostID: h.ID, PluginID: "com.platypus.sys-process", State: storage.HostPluginInstalled}); err != nil {
			t.Fatal(err)
		}
		if err := f.db.Hosts().Approve(ctx, h.ID, "u-a-admin", "", f.now); err != nil {
			t.Fatal(err)
		}
		f.server.links.Register(h.AgentID, fakeAgentSession(t, func(*v2pb.RpcRequest) *v2pb.RpcResponse { return execReply(0, "ok") }))
		return h
	}
	web, db := arrive("web"), arrive("db")
	if err := f.db.HostAnnotations().SetTag(ctx, web.ID, "A", "role", "web", "admin", 1); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := f.svc.startOnNewHosts(ctx); err != nil {
			t.Fatal(err)
		}
	}
	for h, want := range map[*storage.Host]int{web: 1, db: 0} {
		if runs, err := f.db.Scripts().RunsOnNewHost(ctx, h.ID); err != nil || len(runs) != want {
			t.Errorf("%s: %d runs, %v, want %d", h.Hostname, len(runs), err, want)
		}
	}
	if v, err := f.db.Scripts().Get(ctx, f.script.ID); err != nil || v.StoppedAt != 0 || v.Skipped != "" {
		t.Errorf("the script: %+v, %v", v, err)
	}
}
