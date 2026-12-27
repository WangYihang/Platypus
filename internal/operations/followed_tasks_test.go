package operations

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// tasksOf are the tasks of project A that a caller sees, the newest first.
func tasksOf(t *testing.T, f *fixture, caller string) []BulkTaskView {
	t.Helper()
	page, err := f.svc.ListBulkTasks.Do(t.Context(), f.callers[caller], &ListBulkTasksRequest{Project: "A"})
	if err != nil {
		t.Fatal(err)
	}
	return page.Tasks
}

// taskIs waits until the newest task is as wanted: what ends a task does so
// beside the call.
func taskIs(t *testing.T, f *fixture, kind, title, state string) BulkTaskView {
	t.Helper()
	var last []BulkTaskView
	within(t, "the task "+kind+" "+title+" "+state, func() bool {
		last = tasksOf(t, f, "admin")
		return len(last) > 0 && last[0].Kind == kind && last[0].Title == title && last[0].Counts[state] == 1
	})
	return last[0]
}

func hostOf(t *testing.T, f *fixture, id string) BulkTaskHostView {
	t.Helper()
	h, err := f.svc.GetBulkTaskHost.Do(t.Context(), f.callers["admin"], &BulkTaskHostRequest{BulkTaskRequest: BulkTaskRequest{Project: "A", ID: id}, Seq: "0"})
	if err != nil {
		t.Fatal(err)
	}
	return *h
}

// A scan is a task from its start, with the same end whatever happens to the
// server, and a schedule makes none.
func TestScanIsATask(t *testing.T) {
	f := newScanFixture(t, scanAnswer)
	ctx := t.Context()
	now, op := time.Now(), f.callers["operator"]
	op.TokenID = "a-sign-in" // which is no access token
	if err := f.db.AuthTokens().CreateSession(ctx, &storage.UserSession{
		TokenID: op.TokenID, SecretHash: []byte("x"), UserID: op.UserID, CreatedAt: now, ExpiresAt: now.Add(time.Hour), IdleExpiresAt: now.Add(time.Hour),
	}); err != nil {
		t.Fatal(err)
	}
	started, err := f.scan(ctx, "operator", "suid")
	if err != nil {
		t.Fatal(err)
	}
	id := started.Job.ID
	v := taskIs(t, f.fixture, taskKindSecurityScan, "", storage.BulkRunning)
	if v.ID != id || !v.CanCancel || v.CanRetry || v.Hostname != f.dbA.Hostname || v.CreatedBy != f.callers["operator"].UserID {
		t.Errorf("the task: %+v", v)
	}
	if seen := tasksOf(t, f.fixture, "viewer"); len(seen) != 0 {
		t.Errorf("who may not scan sees %+v", seen)
	}
	f.restart()
	f.svc.bulk.sweep(ctx)
	f.run(t, id)
	if v = taskIs(t, f.fixture, taskKindSecurityScan, "", storage.BulkSucceeded); v.FinishedAtMs == 0 || v.CanCancel || !v.CanRetry {
		t.Errorf("done: %+v", v)
	}
	if h := hostOf(t, f.fixture, id); h.Job == nil || h.Job.Found == nil || *h.Job.Found != (storage.SeverityCounts{High: 1}) {
		t.Errorf("what it found: %+v", h.Job)
	}

	again, err := f.svc.RetryBulkTask.Do(ctx, f.callers["operator"], &RetryBulkTaskRequest{BulkTaskRequest: BulkTaskRequest{Project: "A", ID: id}, States: []string{storage.BulkSucceeded}})
	if KindOf(err) != apierror.CodeInvalidArgument {
		t.Errorf("a retry of what went well: %+v, %v", again, err)
	}

	// Cancelling the task cancels the job, which another may start again.
	if started, err = f.scan(ctx, "operator", "suid"); err != nil {
		t.Fatal(err)
	}
	told := 0
	f.runner.SetOnChange(func(_, id, _ string) {
		if id == started.Job.ID {
			told++
		}
	})
	if _, err := f.svc.CancelBulkTask.Do(ctx, f.callers["admin"], &BulkTaskRequest{Project: "A", ID: started.Job.ID}); err != nil || told != 1 {
		t.Fatal(err, told)
	}
	if job := f.run(t, started.Job.ID); job.State != storage.ResumableStateCancelled {
		t.Errorf("the job is %s", job.State)
	}
	v = taskIs(t, f.fixture, taskKindSecurityScan, "", storage.BulkCancelled)
	again, err = f.svc.RetryBulkTask.Do(ctx, f.callers["admin"], &RetryBulkTaskRequest{BulkTaskRequest: BulkTaskRequest{Project: "A", ID: v.ID}, States: []string{storage.BulkCancelled}})
	if err != nil || again.RetryOf != v.ID || again.State != bulkTaskRunning {
		t.Fatalf("again: %+v, %v", again, err)
	}
	if job, err := f.db.ResumableJobs().Get(ctx, again.ID); err != nil || job.RequestJSON != `{"check_ids":["suid"]}` {
		t.Errorf("it scans %+v, %v", job, err)
	}

	// An older server ended the job, but not its task.
	if _, err := f.db.ExecContext(ctx, `UPDATE resumable_jobs SET state = 'failed', error = 'no disk', finished_at = 5 WHERE id = ?`, again.ID); err != nil {
		t.Fatal(err)
	}
	f.svc.bulk.sweep(ctx)
	taskIs(t, f.fixture, taskKindSecurityScan, "", storage.BulkFailed)
	if h := hostOf(t, f.fixture, again.ID); h.Error != "no disk" || h.FinishedAtMs != 5 {
		t.Errorf("the host: %+v", h)
	}
}

// A job stops with the token that it was started with.
func TestScanOfARevokedToken(t *testing.T) {
	f := newScanFixture(t, func(string, *v2pb.RpcRequest) *v2pb.RpcResponse {
		t.Error("the host was asked")
		return &v2pb.RpcResponse{}
	})
	who := *f.callers["operator"]
	now, tokens := time.Now(), f.db.AuthTokens()
	pat := &storage.PAT{
		TokenID: "pat-1", SecretHash: []byte("x"), UserID: who.UserID, Name: "ci", Scopes: []string{string(authz.HostsScan)},
		Projects: storage.TokenProjects{All: true}, CreatedAt: now, ExpiresAt: now.Add(time.Hour),
	}
	if err := tokens.CreatePAT(t.Context(), pat); err != nil {
		t.Fatal(err)
	}
	who.SetToken(pat.TokenID, pat.Scopes, pat.Projects)
	started, err := f.svc.SecurityScan.Do(t.Context(), &who, &SecurityScanRequest{HostTarget: HostTarget{Project: "A", HostID: f.dbA.ID}})
	if err != nil {
		t.Fatal(err)
	}
	if err := tokens.Revoke(t.Context(), pat.TokenID, who.UserID, "test", now); err != nil {
		t.Fatal(err)
	}
	if job := f.run(t, started.Job.ID); job.State != storage.ResumableStateFailed {
		t.Errorf("job: %s, %q", job.State, job.Error)
	}
	taskIs(t, f.fixture, taskKindSecurityScan, "", storage.BulkFailed)
}

// A reading becomes a task once it takes long, and only then.
func TestSlowReadIsATask(t *testing.T) {
	f, answer := newFixture(t), make(chan struct{})
	links := fakeAgents(t, func(string, *v2pb.RpcRequest) *v2pb.RpcResponse {
		<-answer
		return &v2pb.RpcResponse{Payload: &v2pb.RpcResponse_PluginCall{PluginCall: &v2pb.PluginCallResponse{Error: "no lspci"}}}
	}, f.hostA.AgentID)
	f.svc = New(Deps{DB: f.db, Links: links, BulkTasks: NewBulkTasks(f.db, links, nil)})
	f.svc.readWait = time.Hour
	req := &RefreshRequest{HostTarget: HostTarget{HostID: f.hostA.ID}}
	quick := make(chan error, 1)
	go func() {
		_, err := f.svc.RefreshHostHardware.Do(t.Context(), f.callers["operator"], req)
		quick <- err
	}()
	answer <- struct{}{}
	<-quick
	if got := tasksOf(t, f, "admin"); len(got) != 0 {
		t.Fatalf("a quick one left %+v", got)
	}

	f.svc.readWait = 0
	rest := *f.callers["operator"]
	rest.Origin = OriginREST
	if _, err := f.svc.RefreshHostHardware.Do(t.Context(), &rest, req); err == nil {
		t.Fatal("it did not wait")
	}
	if v := taskIs(t, f, taskKindInventoryRead, storage.InventoryKindHardware, storage.BulkRunning); v.CanCancel {
		t.Errorf("a reading cannot be stopped: %+v", v)
	}
	close(answer)
	v := taskIs(t, f, taskKindInventoryRead, storage.InventoryKindHardware, storage.BulkFailed)
	if h := hostOf(t, f, v.ID); !strings.Contains(h.Error, "no lspci") {
		t.Errorf("why: %+v", h)
	}
	again, err := f.svc.RetryBulkTask.Do(t.Context(), f.callers["operator"], &RetryBulkTaskRequest{BulkTaskRequest: BulkTaskRequest{Project: "A", ID: v.ID}})
	if err != nil || again.RetryOf != v.ID || again.Title != storage.InventoryKindHardware {
		t.Errorf("again: %+v, %v", again, err)
	}
}

// The server stops in the middle of an action: its end is not known, and it is
// not simply done again.
func TestActionOfAStoppedServer(t *testing.T) {
	f := newFixture(t)
	links := fakeAgents(t, func(string, *v2pb.RpcRequest) *v2pb.RpcResponse {
		<-t.Context().Done()
		return nil
	}, f.hostA.AgentID)
	first := NewBulkTasks(f.db, links, nil)
	f.svc = New(Deps{DB: f.db, Links: links, BulkTasks: first})
	gone, leave := context.WithCancel(t.Context())
	go func() {
		_, _ = f.svc.BulkPluginCall.Do(gone, f.callers["admin"], &BulkPluginCallRequest{
			BulkRequest: BulkRequest{Project: "A", Agents: []string{f.hostA.AgentID}},
			PluginID:    "com.platypus.sys-systemd-linux", Method: "unit_action", Payload: []byte(`{"name":"nginx.service","action":"restart"}`),
		})
	}()
	within(t, "the action begins", func() bool {
		_, acts, err := f.db.HostWork().OnHost(t.Context(), f.hostA.ID)
		return err == nil && len(acts) == 1
	})
	leave() // nobody waits: it is a task before it took long
	taskIs(t, f, taskKindServiceAction, "restart nginx.service", storage.BulkRunning)

	f.svc = New(Deps{DB: f.db, Links: links, BulkTasks: NewBulkTasks(f.db, links, nil)})
	f.svc.bulk.sweep(t.Context())
	v := taskIs(t, f, taskKindServiceAction, "restart nginx.service", storage.BulkUnknown)
	if v.CanRetry {
		t.Errorf("it may be started again: %+v", v)
	}
	if _, err := f.svc.RetryBulkTask.Do(t.Context(), f.callers["admin"], &RetryBulkTaskRequest{
		BulkTaskRequest: BulkTaskRequest{Project: "A", ID: v.ID}, States: []string{storage.BulkUnknown},
	}); KindOf(err) != apierror.CodeConflict {
		t.Errorf("again: %v", err)
	}
}
