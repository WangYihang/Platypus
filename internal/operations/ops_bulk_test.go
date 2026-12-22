package operations

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/activity"
	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// auditMeta is the decoded metadata of the only activity row of action.
func auditMeta(t *testing.T, f *fixture, rec *activity.Recorder, action string) map[string]any {
	t.Helper()
	rec.Close()
	rows, _, err := f.db.Activities().List(context.Background(), storage.ActivityFilter{Actions: []string{action}})
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 {
		t.Fatalf("%s rows = %d, want 1: %+v", action, len(rows), rows)
	}
	meta := map[string]any{}
	if err := json.Unmarshal([]byte(rows[0].Meta), &meta); err != nil {
		t.Fatalf("meta %q: %v", rows[0].Meta, err)
	}
	return meta
}

// Bulk exec bounds every origin (#502): the timeout is clamped, each
// host's output is clipped to MaxBulkExecOutputBytes, offline hosts are
// reported per host, and the activity row counts the outcomes and
// records the selector.
func TestBulkExecBoundsAndAudit(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	failA := mkTestHost(t, f, "A", "fail-a", "ag-fail-a")
	offA := mkTestHost(t, f, "A", "off-a", "ag-off-a")

	var mu sync.Mutex
	timeouts := map[string]uint32{}
	big := strings.Repeat("x", MaxBulkExecOutputBytes+100)
	links := fakeAgents(t, func(agentID string, req *v2pb.RpcRequest) *v2pb.RpcResponse {
		mu.Lock()
		timeouts[agentID] = req.GetExec().GetTimeoutMs()
		mu.Unlock()
		switch agentID {
		case f.hostA.AgentID:
			return &v2pb.RpcResponse{Payload: &v2pb.RpcResponse_Exec{Exec: &v2pb.ExecResponse{Stdout: []byte(big), Stderr: []byte("warn")}}}
		case f.dbA.AgentID:
			return &v2pb.RpcResponse{Payload: &v2pb.RpcResponse_Exec{Exec: &v2pb.ExecResponse{ExitCode: 2, Stderr: []byte("nope")}}}
		default:
			return &v2pb.RpcResponse{Error: "boom"}
		}
	}, f.hostA.AgentID, f.dbA.AgentID, failA.AgentID)
	f.svc = New(Deps{DB: f.db, Links: links})
	rec := activity.New(f.db)
	activity.SetRecorder(rec)
	t.Cleanup(func() { activity.SetRecorder(nil) })

	// REST is unbounded for single-host exec; bulk exec is bounded
	// for every origin.
	op := *f.callers["operator"]
	op.Origin = OriginREST
	agents := []string{f.hostA.AgentID, f.dbA.AgentID, failA.AgentID, offA.AgentID}
	res, err := f.svc.BulkExec.Do(ctx, &op, &BulkExecRequest{
		BulkRequest: BulkRequest{Project: "A", Agents: agents, Selector: "tag:env=prod"},
		Command:     "id",
		TimeoutMs:   uint32((10 * time.Minute).Milliseconds()),
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range agents[:3] {
		if got := timeouts[id]; got != uint32(MaxExecTimeout.Milliseconds()) {
			t.Errorf("%s got timeout_ms %d, want %d", id, got, MaxExecTimeout.Milliseconds())
		}
	}
	if len(res.Replies) != 4 {
		t.Fatalf("replies = %+v", res.Replies)
	}
	web := res.Replies[0]
	if web.Exec == nil || !web.Exec.StdoutTruncated || web.Exec.StderrTruncated ||
		web.Exec.StdoutBytes != len(big) || web.Exec.StderrBytes != 4 ||
		len(web.Resp.GetExec().GetStdout()) != MaxBulkExecOutputBytes {
		t.Errorf("clipped reply = %+v (stdout %d bytes)", web.Exec, len(web.Resp.GetExec().GetStdout()))
	}
	if r := res.Replies[1]; r.Err != "" || r.Exec == nil || r.Exec.StdoutTruncated || r.Resp.GetExec().GetExitCode() != 2 {
		t.Errorf("nonzero reply = %+v", r)
	}
	if r := res.Replies[2]; r.Err != "boom" || r.Exec != nil {
		t.Errorf("failed reply = %+v", r)
	}
	if r := res.Replies[3]; r.Err != "agent_offline: "+offA.AgentID {
		t.Errorf("offline reply = %+v", r)
	}

	meta := auditMeta(t, f, rec, "command.exec.bulk")
	want := map[string]any{
		"selector": "tag:env=prod", "agents": 4.0, "timeout_ms": float64(MaxExecTimeout.Milliseconds()),
		"ok": 1.0, "nonzero": 1.0, "failed": 1.0, "offline": 1.0,
	}
	for k, v := range want {
		if meta[k] != v {
			t.Errorf("meta[%s] = %v, want %v (meta %v)", k, meta[k], v, meta)
		}
	}

	// No timeout means the default.
	if _, err := f.svc.BulkExec.Do(ctx, &op, &BulkExecRequest{
		BulkRequest: BulkRequest{Project: "A", Agents: []string{f.hostA.AgentID}}, Command: "id",
	}); err != nil {
		t.Fatal(err)
	}
	if got := timeouts[f.hostA.AgentID]; got != uint32(DefaultExecTimeout.Milliseconds()) {
		t.Errorf("default timeout_ms = %d, want %d", got, DefaultExecTimeout.Milliseconds())
	}
}

// A bulk call names at most MaxBulkAgents agents: more distinct ones
// are refused before any is looked up, and more entries in all are
// refused before any agent is called.
func TestBulkAgentCap(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	called := 0
	var mu sync.Mutex
	links := fakeAgents(t, func(string, *v2pb.RpcRequest) *v2pb.RpcResponse {
		mu.Lock()
		called++
		mu.Unlock()
		return &v2pb.RpcResponse{Payload: &v2pb.RpcResponse_Exec{Exec: &v2pb.ExecResponse{}}}
	}, f.hostA.AgentID)
	f.svc = New(Deps{DB: f.db, Links: links})
	op := f.callers["operator"]

	distinct := make([]string, MaxBulkAgents+1)
	for i := range distinct {
		distinct[i] = fmt.Sprintf("ag-%d", i)
	}
	repeated := make([]string, MaxBulkAgents+1)
	for i := range repeated {
		repeated[i] = f.hostA.AgentID
	}
	for name, agents := range map[string][]string{"distinct": distinct, "repeated": repeated} {
		_, err := f.svc.BulkExec.Do(ctx, op, &BulkExecRequest{BulkRequest: BulkRequest{Project: "A", Agents: agents}, Command: "id"})
		if KindOf(err) != apierror.CodeInvalidArgument || !strings.Contains(err.Error(), "at most 500") {
			t.Errorf("bulk exec, %d %s agents: %v, want invalid argument", len(agents), name, err)
		}
		_, err = f.svc.BulkSysInfo.Do(ctx, op, &BulkSysInfoRequest{BulkRequest: BulkRequest{Project: "A", Agents: agents}})
		if KindOf(err) != apierror.CodeInvalidArgument {
			t.Errorf("bulk sysinfo, %d %s agents: %v, want invalid argument", len(agents), name, err)
		}
	}
	if called != 0 {
		t.Fatalf("oversized bulk calls reached agents %d times", called)
	}

	admin := f.callers["admin"]
	if _, err := f.svc.StartUpgradeBatch.Do(ctx, admin, &StartUpgradeBatchRequest{Project: "A", AgentIDs: distinct}); KindOf(err) != apierror.CodeInvalidArgument {
		t.Errorf("upgrade batch of %d agents: %v, want invalid argument", len(distinct), err)
	}
	// Duplicates count once: 501 copies of one agent is a batch of one.
	b, err := f.svc.StartUpgradeBatch.Do(ctx, admin, &StartUpgradeBatchRequest{Project: "A", AgentIDs: repeated})
	if err != nil || len(b.Items) != 1 {
		t.Errorf("upgrade batch of one repeated agent: %+v %v", b, err)
	}
}

// An upgrade batch records its selector; offline agents are skipped.
func TestUpgradeBatchRecordsSelector(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	rec := activity.New(f.db)
	activity.SetRecorder(rec)
	t.Cleanup(func() { activity.SetRecorder(nil) })

	b, err := f.svc.StartUpgradeBatch.Do(ctx, f.callers["admin"], &StartUpgradeBatchRequest{
		Project: "A", AgentIDs: []string{f.dbA.AgentID}, Selector: "tag:role=db",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(b.Items) != 1 || b.Items[0].State != UpgradeItemSkippedOffline {
		t.Fatalf("batch = %+v", b)
	}
	meta := auditMeta(t, f, rec, "agent.upgrade.bulk")
	if meta["selector"] != "tag:role=db" || meta["skipped_offline"] != "1" {
		t.Errorf("meta = %v", meta)
	}
}

func mkTestHost(t *testing.T, f *fixture, pid, name, agent string) *storage.Host {
	t.Helper()
	h, err := f.db.Hosts().Upsert(context.Background(), &storage.HostIdentity{
		ProjectID: pid, MachineID: "m-" + agent, Fingerprint: "fp-" + agent,
		Hostname: name, OS: "linux", SeenAt: time.Now().UTC(), AgentID: agent,
	})
	if err != nil {
		t.Fatal(err)
	}
	return h
}
