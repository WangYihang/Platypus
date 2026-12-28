package operations

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/activity"
	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/plugincompat"
	"github.com/WangYihang/Platypus/internal/resumable"
	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// scanFixture is the operations fixture with agents that answer scans, and the
// runner of a server.
type scanFixture struct {
	*fixture
	links  *core.AgentLinkService
	runner *resumable.Runner
}

func newScanFixture(t *testing.T, answer func(string, *v2pb.RpcRequest) *v2pb.RpcResponse) *scanFixture {
	t.Helper()
	f := &scanFixture{fixture: newFixture(t)}
	f.links = fakeAgents(t, answer, f.dbA.AgentID, f.dbB.AgentID)
	for _, h := range []*storage.Host{f.dbA, f.dbB} {
		if err := f.db.Hosts().SetAgentSupport(context.Background(), h.AgentID, &plugincompat.Advertisement{
			Features: []string{plugincompat.FeatureContinuation},
		}); err != nil {
			t.Fatal(err)
		}
	}
	f.restart()
	return f
}

// restart is another server process on the same database.
func (f *scanFixture) restart() {
	inv := resumable.NewRPCInvoker(f.links)
	f.runner = resumable.New(f.db, inv, inv, resumable.WithLogger(slog.New(slog.NewTextHandler(io.Discard, nil))))
	StoreFinishedScans(f.runner, f.db, f.links)
	f.svc = New(Deps{DB: f.db, Links: f.links, Resumable: f.runner, BulkTasks: NewBulkTasks(f.db, f.links, nil)})
	f.runner.SetMayRun(f.svc.JobMayRun)
}

// run lets the server do what is due, and returns the job after it.
func (f *scanFixture) run(t *testing.T, id string) *storage.ResumableJob {
	t.Helper()
	f.runner.Tick(context.Background())
	f.runner.Wait()
	job, err := f.db.ResumableJobs().Get(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return job
}

func (f *scanFixture) scan(ctx context.Context, caller string, checks ...string) (*ResumableJob, error) {
	return f.svc.SecurityScan.Do(ctx, f.callers[caller], &SecurityScanRequest{
		HostTarget: HostTarget{Project: "A", HostID: f.dbA.ID}, CheckIDs: checks,
	})
}

// scanAnswer finds one problem for each check it is asked for, or for both.
func scanAnswer(_ string, req *v2pb.RpcRequest) *v2pb.RpcResponse {
	checks := req.GetSecurityScan().GetCheckIds()
	if len(checks) == 0 {
		checks = []string{"ssh.config", "suid"}
	}
	resp := &v2pb.SecurityScanResponse{}
	for _, id := range checks {
		if strings.HasPrefix(id, "ssh_audit.") {
			continue // no check of the plugin
		}
		resp.Checks = append(resp.Checks, &v2pb.CheckResult{Id: id, Category: "x", Status: "ok", FindingCount: 1})
		resp.Findings = append(resp.Findings, &v2pb.SecurityFinding{Id: id + ".bad", CheckId: id, Category: "x", Severity: "high", Title: id})
	}
	return &v2pb.RpcResponse{Payload: &v2pb.RpcResponse_SecurityScan{SecurityScan: resp}}
}

// The browser leaves, a second click comes, and the server restarts: one scan
// runs, and its result is stored.
func TestScanGoesOnWithoutItsCaller(t *testing.T) {
	f := newScanFixture(t, scanAnswer)
	rec := activity.New(f.db)
	activity.SetRecorder(rec)
	t.Cleanup(func() { activity.SetRecorder(nil) })

	browser, leave := context.WithCancel(context.Background())
	started, err := f.scan(browser, "operator")
	if err != nil {
		t.Fatal(err)
	}
	leave()
	if _, err := f.scan(context.Background(), "admin", "suid"); KindOf(err) != apierror.CodeAlreadyRunning {
		t.Errorf("second scan: %v, want already_running", err)
	}
	f.restart()
	if job := f.run(t, started.Job.ID); job.State != storage.ResumableStateDone || job.Error != "" {
		t.Fatalf("job: %s, %s", job.State, job.Error)
	}
	host := HostTarget{Project: "A", HostID: f.dbA.ID}
	got, err := f.svc.GetSecurityScan.Do(context.Background(), f.callers["viewer"], &GetSecurityScanRequest{HostTarget: host})
	if err != nil || got.Scan.ProjectID != "A" || len(got.Findings) != 2 {
		t.Fatalf("scan: %v, %+v", err, got)
	}

	// One of a single check keeps what the other found.
	again, err := f.scan(context.Background(), "operator", "suid")
	if err != nil {
		t.Fatal(err)
	}
	f.run(t, again.Job.ID)
	if got, err = f.svc.GetSecurityScan.Do(context.Background(), f.callers["viewer"], &GetSecurityScanRequest{HostTarget: host}); err != nil || len(got.Findings) != 2 {
		t.Errorf("after a scan of one check: %v, %+v", err, got)
	}

	rec.Close()
	rows, _, err := f.db.Activities().List(context.Background(), storage.AllHosts(), storage.ActivityFilter{})
	scans := 0
	for _, a := range rows {
		if a.Action == "security.scan" {
			scans++
		}
	}
	if err != nil || scans != 3 {
		t.Errorf("activity rows: %d, %v, want 3 with the refused one", scans, err)
	}
}

// Another host's scan is not readable by its id.
func TestScanOfAnotherHostByID(t *testing.T) {
	f := newScanFixture(t, scanAnswer)
	ctx := context.Background()
	started, err := f.svc.SecurityScan.Do(ctx, f.callers["global-admin"], &SecurityScanRequest{HostTarget: HostTarget{Project: "B", HostID: f.dbB.ID}})
	if err != nil {
		t.Fatal(err)
	}
	f.run(t, started.Job.ID)
	scan, _, err := f.db.SecurityScans().LatestForHost(ctx, f.dbB.ID)
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.svc.GetSecurityScan.Do(ctx, f.callers["admin"], &GetSecurityScanRequest{HostTarget: HostTarget{Project: "A", HostID: f.dbA.ID}, ScanID: scan.ID})
	if KindOf(err) != apierror.CodeNotFound {
		t.Errorf("got %v, want not_found", err)
	}
}

// Who started it is asked again when it runs.
func TestScanOfSomebodyWhoMayNoLonger(t *testing.T) {
	f := newScanFixture(t, func(string, *v2pb.RpcRequest) *v2pb.RpcResponse {
		t.Error("the host was asked")
		return &v2pb.RpcResponse{}
	})
	started, err := f.scan(context.Background(), "operator")
	if err != nil {
		t.Fatal(err)
	}
	if err := f.db.Projects().RemoveMember(context.Background(), "A", f.callers["operator"].UserID); err != nil {
		t.Fatal(err)
	}
	if job := f.run(t, started.Job.ID); job.State != storage.ResumableStateFailed || !strings.Contains(job.Error, "may no longer") {
		t.Errorf("job: %s, %q", job.State, job.Error)
	}
}

// A check that could not run fails, and leaves the last result alone.
func TestScansThatCouldNotRunAreNotSaved(t *testing.T) {
	const missing = CodePluginNotInstalled + ": com.platypus.sys-x"
	f := newScanFixture(t, func(_ string, req *v2pb.RpcRequest) *v2pb.RpcResponse {
		switch req.GetPayload().(type) {
		case *v2pb.RpcRequest_SecurityScan:
			return &v2pb.RpcResponse{Payload: &v2pb.RpcResponse_SecurityScan{SecurityScan: &v2pb.SecurityScanResponse{Error: missing}}}
		case *v2pb.RpcRequest_ConfigAudit:
			return &v2pb.RpcResponse{Payload: &v2pb.RpcResponse_ConfigAudit{ConfigAudit: &v2pb.ConfigAuditResponse{Error: missing}}}
		case *v2pb.RpcRequest_ListSecurityChecks:
			return &v2pb.RpcResponse{Payload: &v2pb.RpcResponse_ListSecurityChecks{ListSecurityChecks: &v2pb.ListSecurityChecksResponse{Error: missing}}}
		}
		return &v2pb.RpcResponse{Payload: &v2pb.RpcResponse_ListConfigAuditors{ListConfigAuditors: &v2pb.ListConfigAuditorsResponse{Error: missing}}}
	})
	for _, op := range []string{"list_security_checks", "list_config_auditors"} {
		if err := f.callPluginScanOp(op, f.callers["operator"], f.dbA); KindOf(err) != apierror.CodePluginNotInstalled {
			t.Errorf("%s: %v, want plugin_not_installed", op, err)
		}
	}
	for _, op := range []string{"security_scan", "config_audit"} {
		if err := f.callPluginScanOp(op, f.callers["operator"], f.dbA); err != nil {
			t.Fatal(err)
		}
	}
	jobs, err := f.db.ResumableJobs().List(context.Background(), storage.AllHosts(), storage.ResumableJobFilter{})
	if err != nil || len(jobs) != 2 {
		t.Fatalf("%d jobs, %v", len(jobs), err)
	}
	for _, j := range jobs {
		if job := f.run(t, j.ID); job.State != storage.ResumableStateFailed || job.Error != missing {
			t.Errorf("%s: %s, %q", job.Method, job.State, job.Error)
		}
	}
	for _, op := range []string{"get_security_scan", "get_config_audit"} {
		if err := f.callPluginScanOp(op, f.callers["operator"], f.dbA); KindOf(err) != apierror.CodeNotFound {
			t.Errorf("%s: %v, want not_found: nothing was saved", op, err)
		}
	}
}

// Agents with an earlier plugin send command lines with their secrets.
func TestConfigAuditMasksWhatItSaves(t *testing.T) {
	f := newScanFixture(t, func(string, *v2pb.RpcRequest) *v2pb.RpcResponse {
		return &v2pb.RpcResponse{Payload: &v2pb.RpcResponse_ConfigAudit{ConfigAudit: &v2pb.ConfigAuditResponse{
			Auditors: []*v2pb.AuditorResult{{Id: "shell.history", Status: "ok"}},
			Leaks:    []*v2pb.ConfigLeak{{Match: "mysql -h db -u shop -phunter2 shop", Location: "/root/.bash_history:3"}},
		}}}
	})
	host := HostTarget{Project: "A", HostID: f.dbA.ID}
	started, err := f.svc.ConfigAudit.Do(context.Background(), f.callers["operator"], &ConfigAuditRequest{HostTarget: host})
	if err != nil {
		t.Fatal(err)
	}
	if job := f.run(t, started.Job.ID); strings.Contains(string(job.Result), "hunter2") {
		t.Errorf("the job has the password: %s", job.Result)
	}
	saved, err := f.svc.GetConfigAudit.Do(context.Background(), f.callers["viewer"], &GetConfigAuditRequest{HostTarget: host})
	if err != nil {
		t.Fatal(err)
	}
	if l := saved.Leaks[0]; l.MatchRedacted != "mysql -h db -u shop -p[redacted] shop" || l.Location != "/root/.bash_history:3" {
		t.Errorf("leak: %+v", l)
	}
	if at := time.Unix(saved.Audit.StartedAtUnix, 0); time.Since(at) > time.Minute {
		t.Errorf("audited at %v", at)
	}
}

// The checks that come from the SSH audit run again too, and the task counts what
// the page shows.
func TestScanReadsTheInventoryAgain(t *testing.T) {
	reads, broken := 0, ""
	f := newScanFixture(t, func(agent string, req *v2pb.RpcRequest) *v2pb.RpcResponse {
		call := req.GetPluginCall()
		if call == nil {
			return scanAnswer(agent, req)
		}
		body := `{"done":true}`
		if call.GetMethod() == "collect_ssh_config" {
			reads++
			body = `{"effective":{"source":"none"}}`
		}
		return &v2pb.RpcResponse{Payload: &v2pb.RpcResponse_PluginCall{PluginCall: &v2pb.PluginCallResponse{Payload: []byte(body), Error: broken}}}
	})
	ctx := context.Background()
	page := func() *SecurityScanResult {
		t.Helper()
		got, err := f.svc.GetSecurityScan.Do(ctx, f.callers["viewer"], &GetSecurityScanRequest{HostTarget: HostTarget{Project: "A", HostID: f.dbA.ID}})
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	run := func(wantReads int, want storage.SeverityCounts, checks ...string) {
		t.Helper()
		started, err := f.scan(ctx, "operator", checks...)
		if err != nil {
			t.Fatal(err)
		}
		if job := f.run(t, started.Job.ID); job.State != storage.ResumableStateDone || job.Error != "" || reads != wantReads {
			t.Fatalf("job: %s, %q, %d reads", job.State, job.Error, reads)
		}
		if h := hostOf(t, f.fixture, started.Job.ID); *h.Job.Found != want {
			t.Errorf("the task found %+v, want %+v", h.Job.Found, want)
		}
	}

	seedSSHAuditAt(t, f.fixture, f.dbA, 0, time.Now().Unix())
	broken = "plugin timed out"
	run(1, storage.SeverityCounts{High: 1, Low: 1}) // the audit stands for ssh.config
	got := page()
	if len(got.Findings) != 2 || !strings.Contains(got.Scan.ChecksJSON, `"status":"error","error":"`) {
		t.Errorf("it could not be read again: %+v, %s", got.Findings, got.Scan.ChecksJSON)
	}
	broken = ""
	run(1, storage.SeverityCounts{High: 1}, "suid")
	run(2, storage.SeverityCounts{}, "ssh_audit.permit_tunnel")
	if got = page(); len(got.Findings) != 1 || got.Findings[0].CheckID != "suid" {
		t.Errorf("after the repair: %+v", got.Findings)
	}
	run(3, storage.SeverityCounts{High: 1})
}
