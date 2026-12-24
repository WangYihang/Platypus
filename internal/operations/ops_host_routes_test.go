package operations

import (
	"context"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/activity"
	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// The host lifecycle, live RPC, bulk, topology and upgrade operations
// addressed the way the REST routes address them:
// project A plus a host id or an agent id.

// hostOps lists those operations in an order that leaves the fixture
// usable (archive before restore).
var hostOps = []string{
	"agent_sysinfo", "host_sysinfo", "list_pending_hosts", "count_pending_hosts", "list_archived_hosts", "host_summary",
	"get_control_proof", "topology", "link_traffic", "host_metrics", "upgrade_summary",
	"rotate_control_proof", "bulk_exec", "bulk_sysinfo", "bulk_plugin_call",
	"approve_host", "reject_host", "archive_host", "restore_host", "replace_host",
	"stop_agent", "remove_host",
	"upgrade_agent", "start_upgrade_batch", "get_upgrade_batch",
}

// callHostOp runs operation name for caller on host h of project A.
func (f *fixture) callHostOp(name string, c *Caller, h *storage.Host) error {
	ctx := context.Background()
	byID := HostTarget{Project: "A", HostID: h.ID}
	byAgent := HostTarget{Project: "A", AgentID: h.AgentID}
	bulk := BulkRequest{Project: "A", Agents: []string{h.AgentID}}
	decision := &HostDecisionRequest{HostTarget: byID}
	var err error
	switch name {
	case "agent_sysinfo":
		_, err = f.svc.AgentSysInfo.Do(ctx, c, &SysInfoRequest{HostTarget: byAgent})
	case "host_sysinfo":
		_, err = f.svc.HostSysInfo.Do(ctx, c, &SysInfoRequest{HostTarget: byID})
	case "list_pending_hosts":
		_, err = f.svc.ListPendingHosts.Do(ctx, c, &ProjectRequest{Project: "A"})
	case "count_pending_hosts":
		_, err = f.svc.CountPendingHosts.Do(ctx, c, &ProjectRequest{Project: "A"})
	case "host_summary":
		_, err = f.svc.HostSummary.Do(ctx, c, &ProjectRequest{Project: "A"})
	case "list_archived_hosts":
		_, err = f.svc.ListArchivedHosts.Do(ctx, c, &ListArchivedHostsRequest{Project: "A"})
	case "get_control_proof":
		_, err = f.svc.GetControlProof.Do(ctx, c, &GetHostRequest{HostTarget: byID})
	case "rotate_control_proof":
		_, err = f.svc.RotateControlProof.Do(ctx, c, &GetHostRequest{HostTarget: byID})
	case "topology":
		_, err = f.svc.Topology.Do(ctx, c, &ProjectRequest{Project: "A"})
	case "link_traffic":
		_, err = f.svc.LinkTraffic.Do(ctx, c, &ProjectRequest{Project: "A"})
	case "host_metrics":
		_, err = f.svc.HostMetrics.Do(ctx, c, &HostMetricsRequest{HostTarget: byID})
	case "upgrade_summary":
		_, err = f.svc.UpgradeSummary.Do(ctx, c, &ProjectRequest{Project: "A"})
	case "bulk_exec":
		_, err = f.svc.BulkExec.Do(ctx, c, &BulkExecRequest{BulkRequest: bulk, Command: "id"})
	case "bulk_sysinfo":
		_, err = f.svc.BulkSysInfo.Do(ctx, c, &BulkSysInfoRequest{BulkRequest: bulk})
	case "bulk_plugin_call":
		_, err = f.svc.BulkPluginCall.Do(ctx, c, &BulkPluginCallRequest{BulkRequest: bulk, PluginID: "p", Method: "m"})
	case "approve_host":
		_, err = f.svc.ApproveHost.Do(ctx, c, decision)
	case "reject_host":
		_, err = f.svc.RejectHost.Do(ctx, c, decision)
	case "archive_host":
		_, err = f.svc.ArchiveHost.Do(ctx, c, decision)
	case "restore_host":
		_, err = f.svc.RestoreHost.Do(ctx, c, decision)
	case "stop_agent":
		_, err = f.svc.StopAgent.Do(ctx, c, decision)
	case "remove_host":
		_, err = f.svc.RemoveHost.Do(ctx, c, decision)
	case "replace_host":
		// Not conflicting: authorized callers get a conflict error.
		_, err = f.svc.ReplaceHost.Do(ctx, c, &ReplaceHostRequest{HostTarget: byID, ReplaceHostID: f.hostA.ID})
	case "upgrade_agent":
		_, err = f.svc.UpgradeAgent.Do(ctx, c, &UpgradeAgentRequest{HostTarget: byAgent})
	case "start_upgrade_batch":
		_, err = f.svc.StartUpgradeBatch.Do(ctx, c, &StartUpgradeBatchRequest{Project: "A", AgentIDs: []string{h.AgentID}})
	case "get_upgrade_batch":
		_, err = f.svc.GetUpgradeBatch.Do(ctx, c, &GetUpgradeBatchRequest{Project: "A", BatchID: "nope"})
	default:
		panic(name)
	}
	return err
}

// authorized: the call got past authorization. Without agent links the
// agent operations then fail (unsupported, offline), and an unknown
// batch is not found: none of that is a refusal.
func authorized(err error) bool { return !Refused(err) }

func specAction(svc *Service, name string) authz.Action {
	for _, s := range svc.Specs() {
		if s.Name == name {
			return s.Action
		}
	}
	panic("no operation " + name)
}

func TestHostOperationsAuthorizationMatrix(t *testing.T) {
	f := newFixture(t)
	reads := []string{
		"agent_sysinfo", "host_sysinfo", "list_pending_hosts", "count_pending_hosts", "list_archived_hosts", "host_summary",
		"get_control_proof", "topology", "link_traffic", "host_metrics", "upgrade_summary",
	}
	operator := append(slices.Clone(reads), "rotate_control_proof", "bulk_exec", "bulk_sysinfo", "bulk_plugin_call")
	want := map[string][]string{
		"viewer":       reads,
		"operator":     operator,
		"admin":        hostOps,
		"global-admin": hostOps,
		"non-member":   nil,
	}
	for role, ok := range want {
		for _, op := range hostOps {
			err := f.callHostOp(op, f.callers[role], f.dbA)
			if got, exp := authorized(err), slices.Contains(ok, op); got != exp {
				t.Errorf("%s %s: authorized=%v want %v (err %v)", role, op, got, exp, err)
			}
			if !authorized(err) && KindOf(err) != apierror.CodeForbidden {
				t.Errorf("%s %s: refusal kind %s (%v)", role, op, KindOf(err), err)
			}
		}
	}
}

// A custom role holding one permission may run exactly the operations
// that declare it: no role-name superset rule any more.
func TestHostOperationsCustomRolePerPermission(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	perms := []authz.Action{authz.HostsRead, authz.HostsExec, authz.RPCInvoke, authz.HostsManage, authz.HostsUpgrade}
	now := time.Now().UTC()
	for _, perm := range perms {
		slug := "only-" + strings.ReplaceAll(string(perm), ":", "-")
		if err := f.db.Roles().Create(ctx, &storage.Role{Slug: slug, Name: slug, IsProject: true, CreatedAt: now, UpdatedAt: now},
			[]string{string(perm)}); err != nil {
			t.Fatal(err)
		}
		u := &user.User{ID: "u-" + slug, Username: slug, PasswordHash: "x", Role: user.RoleViewer, CreatedAt: now}
		if err := f.db.Users().Create(ctx, u); err != nil {
			t.Fatal(err)
		}
		if err := f.db.Projects().AddMember(ctx, "A", u.ID, user.Role(slug)); err != nil {
			t.Fatal(err)
		}
		c := &Caller{Principal: authz.Principal{UserID: u.ID, Username: slug, Role: user.RoleViewer}, Origin: OriginREST}
		for _, op := range hostOps {
			err := f.callHostOp(op, c, f.dbA)
			if got, exp := authorized(err), specAction(f.svc, op) == perm; got != exp {
				t.Errorf("role with %s, %s: authorized=%v want %v (err %v)", perm, op, got, exp, err)
			}
		}
	}
}

// Host-scoped operations on a host of another project answer as if it
// did not exist; agent-addressed ones refuse it. Approve, reject,
// archive and restore used to act on any host id under any project the
// caller administered.
func TestHostOperationsCrossProject(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	admin := f.callers["admin"]
	foreign := HostTarget{Project: "A", HostID: f.dbB.ID}
	for name, op := range map[string]*Op[HostDecisionRequest, Done]{
		"approve": f.svc.ApproveHost, "reject": f.svc.RejectHost, "archive": f.svc.ArchiveHost, "restore": f.svc.RestoreHost,
	} {
		if _, err := op.Do(ctx, admin, &HostDecisionRequest{HostTarget: foreign}); KindOf(err) != apierror.CodeNotFound || err.Error() != "host not found" {
			t.Errorf("%s host of B under A: %v, want host not found", name, err)
		}
	}
	if _, err := f.svc.RemoveHost.Do(ctx, admin, &HostDecisionRequest{HostTarget: foreign}); KindOf(err) != apierror.CodeNotFound {
		t.Errorf("remove host of B under A: %v, want not found", err)
	}
	if _, err := f.svc.ReplaceHost.Do(ctx, admin, &ReplaceHostRequest{HostTarget: foreign, ReplaceHostID: f.hostA.ID}); KindOf(err) != apierror.CodeNotFound {
		t.Errorf("replace with a host of B under A: %v, want not found", err)
	}
	if h, _ := f.db.Hosts().GetByID(ctx, f.dbB.ID); h.ArchivedAt != nil {
		t.Fatal("host of B archived through project A")
	}
	if _, err := f.svc.HostMetrics.Do(ctx, admin, &HostMetricsRequest{HostTarget: foreign}); KindOf(err) != apierror.CodeNotFound {
		t.Errorf("machine history of a host of B under A: %v, want not found", err)
	}
	_, err := f.svc.UpgradeAgent.Do(ctx, admin, &UpgradeAgentRequest{HostTarget: HostTarget{Project: "A", AgentID: f.dbB.AgentID}})
	if KindOf(err) != apierror.CodeForbidden || err.Error() != "agent not in project" {
		t.Errorf("upgrade agent of B under A: %v, want agent not in project", err)
	}
	_, err = f.svc.UpgradeAgent.Do(ctx, admin, &UpgradeAgentRequest{HostTarget: HostTarget{Project: "A", AgentID: "ghost"}})
	if KindOf(err) != apierror.CodeForbidden {
		t.Errorf("upgrade unknown agent: %v, want forbidden", err)
	}
}

// Bulk operations authorize every agent, in order: the first one that
// is unknown or in another project refuses the whole call by name, and
// no agent is called.
func TestBulkOperationsAuthorizeEveryAgent(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	var mu sync.Mutex
	called := map[string]int{}
	links := fakeAgents(t, func(agentID string, _ *v2pb.RpcRequest) *v2pb.RpcResponse {
		mu.Lock()
		called[agentID]++
		mu.Unlock()
		return &v2pb.RpcResponse{Payload: &v2pb.RpcResponse_Exec{Exec: &v2pb.ExecResponse{Stdout: []byte("ok")}}}
	}, f.hostA.AgentID, f.dbA.AgentID, f.dbB.AgentID)
	f.svc = New(Deps{DB: f.db, Links: links})
	op := f.callers["operator"]
	exec := func(agents ...string) (*BulkResult, error) {
		return f.svc.BulkExec.Do(ctx, op, &BulkExecRequest{BulkRequest: BulkRequest{Project: "A", Agents: agents}, Command: "id"})
	}

	for _, tc := range []struct {
		agents []string
		msg    string
	}{
		{[]string{f.hostA.AgentID, f.dbB.AgentID, "ghost"}, "agent " + f.dbB.AgentID + " not in project A"},
		{[]string{f.dbA.AgentID, "ghost", f.dbB.AgentID}, "agent ghost not in project A"},
	} {
		_, err := exec(tc.agents...)
		if !Refused(err) || KindOf(err) != apierror.CodeForbidden || err.Error() != tc.msg {
			t.Errorf("%v: %v, want refusal %q", tc.agents, err, tc.msg)
		}
	}
	if _, err := exec(f.dbA.AgentID, ""); !Refused(err) || KindOf(err) != apierror.CodeInvalidArgument || err.Error() != "agent_ids contains empty entry" {
		t.Errorf("empty entry: %v", err)
	}
	if _, err := exec(); Refused(err) || KindOf(err) != apierror.CodeInvalidArgument || err.Error() != "agent_ids must be non-empty" {
		t.Errorf("no agents: %v", err)
	}
	mu.Lock()
	if len(called) != 0 {
		t.Fatalf("refused bulk calls reached agents: %v", called)
	}
	mu.Unlock()

	// A global admin may target agents of any project only through
	// that project.
	if _, err := f.svc.BulkExec.Do(ctx, f.callers["global-admin"], &BulkExecRequest{
		BulkRequest: BulkRequest{Project: "A", Agents: []string{f.dbB.AgentID}}, Command: "id",
	}); KindOf(err) != apierror.CodeForbidden {
		t.Errorf("global admin, agent of B under A: %v, want forbidden", err)
	}

	res, err := exec(f.hostA.AgentID, f.dbA.AgentID, "ag-offline-a")
	if err == nil || len(called) != 0 {
		// ag-offline-a has no host row: refused.
		t.Fatalf("unknown third agent: %v %v", res, err)
	}
	res, err = exec(f.hostA.AgentID, f.dbA.AgentID)
	if err != nil || len(res.Replies) != 2 || res.Replies[0].Err != "" || res.Replies[1].AgentID != f.dbA.AgentID {
		t.Fatalf("allowed bulk exec: %+v %v", res, err)
	}
}

// Rate-limited operations charge only after authorization, once per
// call, for every origin: a bulk call refused for one of its agents
// costs nothing.
func TestBulkRateLimitAfterAuthorization(t *testing.T) {
	f := newFixture(t)
	lim := &countingLimiter{budget: 10}
	f.svc = New(Deps{DB: f.db, Limiter: lim})
	ctx := context.Background()
	op := *f.callers["operator"]
	op.Origin = OriginREST
	req := func(agents ...string) *BulkSysInfoRequest {
		return &BulkSysInfoRequest{BulkRequest: BulkRequest{Project: "A", Agents: agents}}
	}
	if _, err := f.svc.BulkSysInfo.Do(ctx, &op, req(f.dbA.AgentID, f.dbB.AgentID)); KindOf(err) != apierror.CodeForbidden {
		t.Fatalf("bulk with a foreign agent: %v", err)
	}
	viewer := *f.callers["viewer"]
	viewer.Origin = OriginREST
	if _, err := f.svc.BulkSysInfo.Do(ctx, &viewer, req(f.dbA.AgentID)); KindOf(err) != apierror.CodeForbidden {
		t.Fatalf("viewer bulk: %v", err)
	}
	if lim.calls != 0 {
		t.Fatalf("refused bulk calls drew %d tokens", lim.calls)
	}
	if _, err := f.svc.BulkSysInfo.Do(ctx, &op, req(f.dbA.AgentID, f.hostA.AgentID)); Refused(err) {
		t.Fatalf("allowed bulk: %v", err)
	}
	if lim.calls != 1 {
		t.Fatalf("one bulk call over two agents drew %d tokens, want 1", lim.calls)
	}
	if _, err := f.svc.StartUpgradeBatch.Do(ctx, &op, &StartUpgradeBatchRequest{Project: "A", AgentIDs: []string{f.dbA.AgentID}}); KindOf(err) != apierror.CodeForbidden {
		t.Fatalf("operator upgrade batch: %v", err)
	}
	if lim.calls != 1 {
		t.Fatalf("refused upgrade batch drew a token")
	}
}

// Lifecycle decisions record an activity row naming the host, the
// reason and the outcome, denials included.
func TestHostDecisionsAudited(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	rec := activity.New(f.db)
	activity.SetRecorder(rec)
	t.Cleanup(func() { activity.SetRecorder(nil) })

	target := HostTarget{Project: "A", HostID: f.dbA.ID}
	if _, err := f.svc.ArchiveHost.Do(ctx, f.callers["admin"], &HostDecisionRequest{HostTarget: target, Reason: "gone"}); err != nil {
		t.Fatal(err)
	}
	// Archiving again is a no-op, not an error.
	if _, err := f.svc.ArchiveHost.Do(ctx, f.callers["admin"], &HostDecisionRequest{HostTarget: target}); err != nil {
		t.Fatalf("archive twice: %v", err)
	}
	if _, err := f.svc.RestoreHost.Do(ctx, f.callers["operator"], &HostDecisionRequest{HostTarget: target}); KindOf(err) != apierror.CodeForbidden {
		t.Fatalf("operator restore: %v", err)
	}
	rec.Close()
	rows, _, err := f.db.Activities().List(ctx, storage.ActivityFilter{})
	if err != nil {
		t.Fatal(err)
	}
	byOutcome := map[string][]*storage.Activity{}
	for _, a := range rows {
		byOutcome[a.Action+"/"+a.Outcome] = append(byOutcome[a.Action+"/"+a.Outcome], a)
	}
	archived := byOutcome["host.archive/"+storage.OutcomeSuccess]
	if len(archived) != 2 {
		t.Fatalf("archive rows = %d, want 2: %+v", len(archived), rows)
	}
	for _, a := range archived {
		if a.TargetType != "host" || a.TargetID != f.dbA.ID || a.ActorUser != f.callers["admin"].UserID {
			t.Errorf("archive row = %+v", a)
		}
	}
	if !slices.ContainsFunc(archived, func(a *storage.Activity) bool { return strings.Contains(a.Meta, `"reason":"gone"`) }) {
		t.Errorf("no archive row carries the reason: %+v", archived)
	}
	denied := byOutcome["host.restore/"+storage.OutcomeDenied]
	if len(denied) != 1 || denied[0].ProjectID == nil || *denied[0].ProjectID != "A" {
		t.Errorf("denied restore rows = %+v", denied)
	}
}

// A process that exits while the agent reads the list is counted and not
// listed. Only a list as long as the limit was cut.
func TestListProcesses_TotalIsMoreOnlyWhenCut(t *testing.T) {
	f := newFixture(t)
	var listed, counted int
	links := fakeAgents(t, func(string, *v2pb.RpcRequest) *v2pb.RpcResponse {
		pl := &v2pb.ProcessListResponse{TotalCount: uint32(counted)}
		for pid := range listed {
			pl.Processes = append(pl.Processes, &v2pb.ProcessInfo{Pid: uint32(pid + 1)})
		}
		return &v2pb.RpcResponse{Payload: &v2pb.RpcResponse_ProcessList{ProcessList: pl}}
	}, f.hostA.AgentID)
	f.svc = New(Deps{DB: f.db, Links: links})
	caller := *f.callers["viewer"]
	caller.Origin = OriginREST
	for _, tc := range []struct {
		name            string
		limit           uint32
		listed, counted int
		total           uint32
	}{
		{"all", 500, 130, 130, 130},
		{"two exited", 500, 128, 130, 128},
		{"cut", 50, 50, 130, 130},
		{"no limit, two exited", 0, 128, 130, 128},
		{"no limit, cut by the agent", 0, 500, 812, 812},
		{"more than an agent returns, cut", 1000, 500, 812, 812},
		{"just above the most, two exited", 500, 499, 501, 499},
	} {
		listed, counted = tc.listed, tc.counted
		got, err := f.svc.ListProcesses.Do(context.Background(), &caller,
			&ListProcessesRequest{HostTarget: HostTarget{Host: f.hostA.ID}, Limit: tc.limit})
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		cut := tc.total > uint32(tc.listed)
		if got.TotalCount != tc.total || got.Raw.TotalCount != tc.total || got.Truncated != cut {
			t.Errorf("%s: total %d (raw %d), truncated %v; want %d, %v",
				tc.name, got.TotalCount, got.Raw.TotalCount, got.Truncated, tc.total, cut)
		}
	}
}

// A process list that failed is an error with what the agent said, not a host
// without processes. The plugin does not say that it lacks a permission.
func TestListProcessesFailedOnTheHost(t *testing.T) {
	f := newFixture(t)
	for _, tc := range []struct {
		said, want string
		kind       apierror.Code
	}{
		{"plugin_not_installed: com.platypus.sys-procs", "plugin_not_installed: com.platypus.sys-procs", apierror.CodePluginNotInstalled},
		{"", "the host listed no processes; its process list plugin may lack a permission", apierror.CodeUpstream},
	} {
		f.svc = New(Deps{DB: f.db, Links: fakeAgents(t, func(string, *v2pb.RpcRequest) *v2pb.RpcResponse {
			return &v2pb.RpcResponse{Payload: &v2pb.RpcResponse_ProcessList{ProcessList: &v2pb.ProcessListResponse{Error: tc.said}}}
		}, f.hostA.AgentID)})
		got, err := f.svc.ListProcesses.Do(context.Background(), f.callers["viewer"], &ListProcessesRequest{HostTarget: HostTarget{Host: f.hostA.ID}})
		if KindOf(err) != tc.kind || err.Error() != tc.want {
			t.Errorf("%+v, %v; want %q", got, err, tc.want)
		}
	}
}
