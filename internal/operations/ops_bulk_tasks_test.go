package operations

import (
	"context"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/storage/storagetest"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// asyncExec runs a bulk command as a task and returns it.
func asyncExec(t *testing.T, svc *Service, caller *Caller, req BulkExecRequest) *BulkTaskView {
	t.Helper()
	req.Async, req.Project = true, "A"
	if req.Command == "" {
		req.Command = "id"
	}
	res, err := svc.BulkExec.Do(context.Background(), caller, &req)
	if err != nil {
		t.Fatal(err)
	}
	return res.Task
}

// Whoever may run commands in the project may read, cancel and retry
// its bulk commands, whoever started them; nobody else sees that they
// exist.
func TestBulkTaskPermissions(t *testing.T) {
	f := newFixtureOn(t, storagetest.OpenDB(t))
	ctx := context.Background()
	links := fakeAgents(t, func(string, *v2pb.RpcRequest) *v2pb.RpcResponse { return execReply(1, "secret output") }, f.hostA.AgentID)
	s := newBulkServer(f.db, links, "s/1", "")
	svc := s.svc
	task := asyncExec(t, svc, f.callers["operator"], BulkExecRequest{BulkRequest: BulkRequest{Agents: []string{f.hostA.AgentID}}})
	ended(t, f.db, task.ID)

	target := BulkTaskRequest{Project: "A", ID: task.ID}
	calls := map[string]func(*Caller, BulkTaskRequest) error{
		"get": func(c *Caller, r BulkTaskRequest) error { _, err := svc.GetBulkTask.Do(ctx, c, &r); return err },
		"hosts": func(c *Caller, r BulkTaskRequest) error {
			_, err := svc.ListBulkTaskHosts.Do(ctx, c, &ListBulkTaskHostsRequest{BulkTaskRequest: r})
			return err
		},
		"host": func(c *Caller, r BulkTaskRequest) error {
			_, err := svc.GetBulkTaskHost.Do(ctx, c, &BulkTaskHostRequest{BulkTaskRequest: r, Seq: "0"})
			return err
		},
		"cancel": func(c *Caller, r BulkTaskRequest) error { _, err := svc.CancelBulkTask.Do(ctx, c, &r); return err },
		"retry": func(c *Caller, r BulkTaskRequest) error {
			res, err := svc.RetryBulkTask.Do(ctx, c, &RetryBulkTaskRequest{BulkTaskRequest: r})
			if err == nil {
				ended(t, f.db, res.ID)
			}
			return err
		},
	}
	scoped := func(scopes ...string) *Caller {
		c := *f.callers["admin"]
		c.Token, c.TokenID, c.Scopes, c.Limits = true, "tok", scopes, &storage.TokenProjects{All: true}
		return &c
	}
	readToken, execToken := scoped("hosts:read"), scoped("hosts:exec")
	for name, call := range calls {
		for _, who := range []string{"operator", "admin", "global-admin"} {
			if err := call(f.callers[who], target); err != nil {
				t.Errorf("%s by %s: %v", name, who, err)
			}
		}
		for who, c := range map[string]*Caller{"viewer": f.callers["viewer"], "non-member": f.callers["non-member"], "token without hosts:exec": readToken} {
			if err := call(c, target); KindOf(err) != apierror.CodeForbidden {
				t.Errorf("%s by %s: %v, want forbidden", name, who, err)
			}
		}
		if err := call(f.callers["admin"], BulkTaskRequest{Project: "A", ID: "nope"}); KindOf(err) != apierror.CodeNotFound {
			t.Errorf("%s of an unknown task: %v, want not found", name, err)
		}
		if err := call(f.callers["non-member"], BulkTaskRequest{Project: "A", ID: "nope"}); KindOf(err) != apierror.CodeForbidden {
			t.Errorf("%s of an unknown task by a non-member: %v, want forbidden", name, err)
		}
		// Named through another project, even one the caller sees.
		if err := call(f.callers["global-admin"], BulkTaskRequest{Project: "B", ID: task.ID}); KindOf(err) != apierror.CodeNotFound {
			t.Errorf("%s through project B: %v, want not found", name, err)
		}
	}
	if err := calls["get"](execToken, target); err != nil {
		t.Errorf("get with a hosts:exec token: %v", err)
	}

	list := func(c *Caller, req ListBulkTasksRequest) ([]string, error) {
		req.Project = "A"
		res, err := svc.ListBulkTasks.Do(ctx, c, &req)
		if err != nil {
			return nil, err
		}
		ids := []string{}
		for _, v := range res.Tasks {
			ids = append(ids, v.ID)
		}
		return ids, nil
	}
	if ids, err := list(f.callers["operator"], ListBulkTasksRequest{}); err != nil || !slices.Contains(ids, task.ID) {
		t.Errorf("list by operator = %v, %v", ids, err)
	}
	for who, c := range map[string]*Caller{"viewer": f.callers["viewer"], "token without hosts:exec": readToken} {
		if ids, err := list(c, ListBulkTasksRequest{}); err != nil || len(ids) != 0 {
			t.Errorf("list by %s = %v, %v; want nothing", who, ids, err)
		}
	}
	if _, err := list(f.callers["non-member"], ListBulkTasksRequest{}); KindOf(err) != apierror.CodeForbidden {
		t.Errorf("list by non-member: %v", err)
	}
	if ids, err := list(f.callers["operator"], ListBulkTasksRequest{Active: "true", Kind: "exec"}); err != nil || len(ids) != 0 {
		t.Errorf("active = %v, %v; want nothing", ids, err)
	}
	if ids, err := list(f.callers["operator"], ListBulkTasksRequest{Kind: "exec,agent_upgrade"}); err != nil || !slices.Contains(ids, task.ID) {
		t.Errorf("two kinds, one of them refused = %v, %v; want the commands", ids, err)
	}
	if ids, err := list(f.callers["admin"], ListBulkTasksRequest{Kind: "plugin_install,agent_upgrade"}); err != nil || len(ids) != 0 {
		t.Errorf("other kinds = %v, %v; want nothing", ids, err)
	}
	for _, bad := range []ListBulkTasksRequest{{Active: "maybe"}, {Kind: "nope"}, {Kind: "exec,nope"}, {ListPage: ListPage{Limit: "x"}}, {ListPage: ListPage{Cursor: "?"}}} {
		if _, err := list(f.callers["operator"], bad); KindOf(err) != apierror.CodeInvalidArgument {
			t.Errorf("list %+v: %v, want invalid argument", bad, err)
		}
	}

	// A kind only a newer server knows is not shown.
	if err := f.db.BulkTasks().Create(ctx, &storage.BulkTask{
		ID: "future", ProjectID: "A", Kind: "future", Title: "x", Request: "{}", MaxConcurrency: 1, CreatedBy: "u-global-admin",
	}, "", []*storage.BulkTaskHost{{HostID: f.hostA.ID, AgentID: f.hostA.AgentID}}); err != nil {
		t.Fatal(err)
	}
	if err := calls["get"](f.callers["admin"], BulkTaskRequest{Project: "A", ID: "future"}); KindOf(err) != apierror.CodeNotFound {
		t.Errorf("a kind this server does not know: %v, want not found", err)
	}
	if ids, _ := list(f.callers["admin"], ListBulkTasksRequest{}); slices.Contains(ids, "future") {
		t.Error("a kind this server does not know is listed")
	}
	svc.bulk.adopt(ctx, nil)
	if h, err := f.db.BulkTasks().Host(ctx, "future", 0); err != nil || h.State != storage.BulkQueued {
		t.Errorf("its host = %+v, %v; want untouched", h, err)
	}
}

// Cancel stops the hosts not started yet; the running one finishes.
func TestBulkTaskCancel(t *testing.T) {
	f := newFixtureOn(t, storagetest.OpenDB(t))
	ctx := context.Background()
	rows := recordActivities(t, f.db)
	agents, links := newExecCounter(), core.NewAgentLinkService()
	agents.connect(t, links, f.hostA.AgentID, f.dbA.AgentID)
	agents.hold[f.hostA.AgentID] = make(chan struct{})
	svc := newBulkServer(f.db, links, "s/1", "").svc
	task := asyncExec(t, svc, f.callers["operator"], BulkExecRequest{
		BulkRequest: BulkRequest{Agents: []string{f.hostA.AgentID, f.dbA.AgentID}, MaxConcurrency: 1}, Args: []string{"-u"},
	})
	if task.State != bulkTaskRunning || task.Hosts != 2 || task.Title != "id -u" || task.CreatedByName != "a-operator" {
		t.Errorf("accepted task = %+v", task)
	}
	<-agents.started
	req := &BulkTaskRequest{Project: "A", ID: task.ID}
	if _, err := svc.RetryBulkTask.Do(ctx, f.callers["admin"], &RetryBulkTaskRequest{BulkTaskRequest: *req}); KindOf(err) != apierror.CodeConflict {
		t.Errorf("retry of a running task: %v, want conflict", err)
	}
	for range 2 { // twice changes nothing
		v, err := svc.CancelBulkTask.Do(ctx, f.callers["admin"], req)
		if err != nil || v.State != bulkTaskRunning || v.Counts[storage.BulkCancelled] != 1 || v.Counts[storage.BulkRunning] != 1 ||
			v.CancelledBy != f.callers["admin"].UserID {
			t.Fatalf("cancelled task = %+v, %v", v, err)
		}
	}
	close(agents.hold[f.hostA.AgentID])
	got := ended(t, f.db, task.ID)
	if got[f.hostA.AgentID].State != storage.BulkSucceeded || got[f.dbA.AgentID].State != storage.BulkCancelled || agents.count(f.dbA.AgentID) != 0 {
		t.Errorf("hosts = %+v, %+v", got[f.hostA.AgentID], got[f.dbA.AgentID])
	}
	if r := rows("bulk_task.cancel", 2); len(r) != 2 || r[0].TargetID != task.ID || strings.Contains(r[0].Meta, "-u") {
		t.Errorf("cancel rows = %+v", r)
	}
	if r := rows("bulk_task.end", 1); len(r) != 1 || !strings.Contains(r[0].Meta, `"cancelled":1`) || strings.Contains(r[0].Meta, "-u") {
		t.Errorf("end rows = %+v", r)
	}
}

// Retry starts a new task on the hosts asked for, through bulk_exec.
func TestBulkTaskRetry(t *testing.T) {
	f := newFixtureOn(t, storagetest.OpenDB(t))
	ctx := context.Background()
	rows := recordActivities(t, f.db)
	hosts := map[string]*storage.Host{}
	var ids []string
	for _, n := range []string{"good", "bad", "off", "gone", "odd"} {
		hosts[n] = mkTestHost(t, f, "A", n, "ag-"+n)
		ids = append(ids, hosts[n].AgentID)
	}
	var mu sync.Mutex
	runs := map[string]int{}
	links := fakeAgents(t, func(id string, _ *v2pb.RpcRequest) *v2pb.RpcResponse {
		mu.Lock()
		defer mu.Unlock()
		runs[id]++
		switch id {
		case "ag-bad", "ag-gone":
			return execReply(1, "")
		case "ag-odd":
			return &v2pb.RpcResponse{}
		}
		return execReply(0, "")
	}, "ag-good", "ag-bad", "ag-gone", "ag-odd")
	svc := newBulkServer(f.db, links, "s/1", "").svc
	operator := f.callers["operator"]
	first := asyncExec(t, svc, operator, BulkExecRequest{
		BulkRequest: BulkRequest{Agents: ids, MaxConcurrency: 2, Selector: "tag:env=prod"}, Args: []string{"-u"}, Cwd: "/tmp", TimeoutMs: 5000,
	})
	ended(t, f.db, first.ID)
	if _, err := f.db.ExecContext(ctx, `UPDATE hosts SET project_id = 'B' WHERE id = ?`, hosts["gone"].ID); err != nil {
		t.Fatal(err)
	}

	retry := func(id string, states ...string) (*BulkTaskView, error) {
		return svc.RetryBulkTask.Do(ctx, f.callers["admin"], &RetryBulkTaskRequest{BulkTaskRequest: BulkTaskRequest{Project: "A", ID: id}, States: states})
	}
	again, err := retry(first.ID)
	if err != nil {
		t.Fatal(err)
	}
	got := ended(t, f.db, again.ID)
	if len(got) != 2 || got["ag-bad"] == nil || got["ag-off"] == nil {
		t.Errorf("retried hosts = %v, want bad and off", got)
	}
	if again.RetryOf != first.ID || again.CreatedBy != f.callers["admin"].UserID || again.Title != "id -u" ||
		again.MaxConcurrency != 2 || again.Selector != "tag:env=prod" || !strings.Contains(string(again.Request), `"cwd":"/tmp"`) {
		t.Errorf("new task = %+v", again)
	}
	if again, err = retry(first.ID, storage.BulkUnknown); err != nil {
		t.Fatal(err)
	}
	if got := ended(t, f.db, again.ID); len(got) != 1 || got["ag-odd"] == nil {
		t.Errorf("unknown hosts retried = %v", got)
	}
	mu.Lock()
	if runs["ag-good"] != 1 || runs["ag-bad"] != 2 || runs["ag-gone"] != 1 || runs["ag-odd"] != 2 {
		t.Errorf("runs = %v", runs)
	}
	mu.Unlock()

	if _, err := retry(first.ID, storage.BulkSucceeded); KindOf(err) != apierror.CodeInvalidArgument {
		t.Errorf("retry of succeeded hosts: %v, want invalid argument", err)
	}
	if _, err := retry(first.ID, storage.BulkCancelled); KindOf(err) != apierror.CodeConflict {
		t.Errorf("retry of no host: %v, want conflict", err)
	}
	withEnv := asyncExec(t, svc, operator, BulkExecRequest{BulkRequest: BulkRequest{Agents: []string{"ag-bad"}}, Env: map[string]string{"TOKEN": "s3cret"}})
	ended(t, f.db, withEnv.ID)
	if _, err := retry(withEnv.ID); KindOf(err) != apierror.CodeConflict || !strings.Contains(err.Error(), "send it again") || strings.Contains(err.Error(), "s3cret") {
		t.Errorf("retry of a command with environment values: %v", err)
	}
	v, err := svc.GetBulkTask.Do(ctx, operator, &BulkTaskRequest{Project: "A", ID: withEnv.ID})
	if err != nil || !strings.Contains(string(v.Request), `"env_names":["TOKEN"]`) || strings.Contains(string(v.Request), "s3cret") {
		t.Errorf("task with environment = %s, %v", v.Request, err)
	}

	if r := rows("bulk_task.retry", 5); len(r) != 5 {
		t.Errorf("%d retry rows, want 5", len(r))
	}
	if r := rows("command.exec.bulk", 4); len(r) != 4 {
		t.Errorf("%d command rows, want 4", len(r))
	}
}

// A retry draws on the caller's rate limit like the command it repeats.
func TestBulkTaskRetryRateLimited(t *testing.T) {
	f := newFixtureOn(t, storagetest.OpenDB(t))
	links := core.NewAgentLinkService()
	b := NewBulkTasks(f.db, links, nil)
	svc := New(Deps{DB: f.db, Links: links, BulkTasks: b, Limiter: &countingLimiter{budget: 1}})
	task := asyncExec(t, svc, f.callers["operator"], BulkExecRequest{BulkRequest: BulkRequest{Agents: []string{f.hostA.AgentID}}})
	ended(t, f.db, task.ID)
	_, err := svc.RetryBulkTask.Do(context.Background(), f.callers["operator"], &RetryBulkTaskRequest{BulkTaskRequest: BulkTaskRequest{Project: "A", ID: task.ID}})
	if KindOf(err) != apierror.CodeRateLimited {
		t.Errorf("retry past the budget: %v, want rate limited", err)
	}
}

func TestBulkTaskHostsListed(t *testing.T) {
	f := newFixtureOn(t, storagetest.OpenDB(t))
	ctx := context.Background()
	links := fakeAgents(t, func(string, *v2pb.RpcRequest) *v2pb.RpcResponse { return execReply(3, "out") }, f.hostA.AgentID)
	svc := newBulkServer(f.db, links, "s/1", "").svc
	op := f.callers["operator"]
	task := asyncExec(t, svc, op, BulkExecRequest{BulkRequest: BulkRequest{Agents: []string{f.hostA.AgentID, f.dbA.AgentID}}})
	ended(t, f.db, task.ID)
	target := BulkTaskRequest{Project: "A", ID: task.ID}
	page, err := svc.ListBulkTaskHosts.Do(ctx, op, &ListBulkTaskHostsRequest{BulkTaskRequest: target, ListPage: ListPage{Limit: "1"}})
	if err != nil || len(page.Hosts) != 1 || page.NextCursor == "" {
		t.Fatalf("page 1 = %+v, %v", page, err)
	}
	if h := page.Hosts[0]; h.Hostname != "web" || h.State != storage.BulkFailed || h.Code != bulkCodeExitNonzero || h.Error != "exit status 3" || h.StartedAtMs == 0 ||
		h.ExitCode == nil || *h.ExitCode != 3 || h.Output != "out" {
		t.Errorf("host 0 = %+v", h)
	}
	page, err = svc.ListBulkTaskHosts.Do(ctx, op, &ListBulkTaskHostsRequest{BulkTaskRequest: target, ListPage: ListPage{Limit: "1", Cursor: page.NextCursor}})
	if err != nil || len(page.Hosts) != 1 || page.Hosts[0].State != storage.BulkOffline || page.Hosts[0].ExitCode != nil || page.NextCursor != "" {
		t.Errorf("page 2 = %+v, %v", page, err)
	}
	page, err = svc.ListBulkTaskHosts.Do(ctx, op, &ListBulkTaskHostsRequest{BulkTaskRequest: target, State: "offline,unknown"})
	if err != nil || len(page.Hosts) != 1 || page.Hosts[0].Seq != 1 {
		t.Errorf("offline or unknown = %+v, %v", page, err)
	}
	if _, err = svc.ListBulkTaskHosts.Do(ctx, op, &ListBulkTaskHostsRequest{BulkTaskRequest: target, State: "nope"}); KindOf(err) != apierror.CodeInvalidArgument {
		t.Errorf("bad state: %v", err)
	}
	for seq, want := range map[string]apierror.Code{"7": apierror.CodeNotFound, "-1": apierror.CodeInvalidArgument, "x": apierror.CodeInvalidArgument} {
		if _, err := svc.GetBulkTaskHost.Do(ctx, op, &BulkTaskHostRequest{BulkTaskRequest: target, Seq: seq}); KindOf(err) != want {
			t.Errorf("host %s: %v, want %s", seq, err, want)
		}
	}
}

func TestOutputPreview(t *testing.T) {
	long := strings.Repeat("é", 200)
	for _, tc := range []struct {
		code        int32
		out, errOut string
		want        string
	}{
		{0, "\n up 3 days\n", "a warning", "up 3 days"},
		{1, "some", "it broke\n", "it broke"},
		{1, "some", " \n", "some"},
		{0, "", "", ""},
		{0, "x" + long, "", "x" + long[:198]}, // not half a character
	} {
		if got := outputPreview(&v2pb.ExecResponse{ExitCode: tc.code, Stdout: []byte(tc.out), Stderr: []byte(tc.errOut)}); got != tc.want {
			t.Errorf("preview of %d %q %q = %q, want %q", tc.code, tc.out, tc.errOut, got, tc.want)
		}
	}
}

// Listeners hear of a busy task at once, then once a second at most,
// and always of its last change.
func TestBulkNotifyThrottled(t *testing.T) {
	b := &BulkTasks{notices: map[string]bool{}}
	var mu sync.Mutex
	got := map[string]int{}
	b.Notify = func(project, id, kind string) {
		mu.Lock()
		defer mu.Unlock()
		got[project+"/"+id+"/"+kind]++
	}
	count := func(id string) int {
		mu.Lock()
		defer mu.Unlock()
		return got["p/"+id+"/exec"]
	}
	start := time.Now()
	for range 100 {
		b.changed(&storage.BulkTask{ID: "a", ProjectID: "p", Kind: "exec"})
	}
	b.changed(&storage.BulkTask{ID: "b", ProjectID: "p", Kind: "exec"})
	if count("b") != 1 || (count("a") != 1 && time.Since(start) < bulkNotifyEvery) {
		t.Fatalf("at once: %v", got)
	}
	within(t, "the last change", func() bool { return count("a") == 2 })
	within(t, "the throttle to forget both", func() bool {
		b.mu.Lock()
		defer b.mu.Unlock()
		return len(b.notices) == 0
	})
	if count("a") != 2 || count("b") != 1 {
		t.Errorf("in all: %v", got)
	}
}
