package operations

import (
	"context"
	"errors"
	"io"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/hostuser"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/storage/storagetest"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// userAgents are agents that write down as whom they are asked to run
// something, "root" for their own user.
type userAgents struct {
	*fixture
	li     *Caller
	hosts  []*storage.Host
	server *bulkServer

	mu   sync.Mutex
	seen []string
	// refuse, if set, is what they answer to a user of the host.
	refuse *v2pb.StreamReject
	// hold keeps the first answer back until it is closed.
	hold chan struct{}
}

func newUserAgents(t *testing.T) *userAgents {
	t.Helper()
	f := &userAgents{fixture: newFixtureOn(t, storagetest.OpenDB(t))}
	f.hosts = threeHosts(t, f.fixture)
	if err := f.db.Hosts().Approve(t.Context(), f.hosts[2].ID, "u-a-admin", "", time.Now()); err != nil {
		t.Fatal(err)
	}
	f.hostUserRole(t, "deployer", "deploy", "hosts:exec", "hosts:read", "files:read", "rpc:invoke")
	f.li = f.member(t, "li", "viewer", "deployer")
	links := core.NewAgentLinkService()
	for _, id := range agentsOf(f.hosts) {
		links.Register(id, fakeStreamSession(t, f.serve))
	}
	f.server = newBulkServer(f.db, links, "s/1", "")
	f.svc = f.server.svc
	// After an install the server reads the packages again, by the agent.
	f.svc.bulk.packages = func(context.Context, *storage.Host) string { return "" }
	return f
}

func (f *userAgents) serve(hdr *v2pb.StreamHeader, stream io.ReadWriteCloser) {
	who, typ := "root", hdr.GetType()
	f.mu.Lock()
	refuse, hold := f.refuse, f.hold
	f.mu.Unlock()
	if typ == v2pb.StreamType_STREAM_TYPE_AS_USER {
		if refuse != nil {
			_ = link.WriteFrame(stream, refuse)
			return
		}
		var as v2pb.AsUserRequest
		_ = proto.Unmarshal(hdr.GetMetadata(), &as)
		who, typ = as.GetUser(), as.GetType()
	}
	f.mu.Lock()
	f.seen = append(f.seen, who)
	f.mu.Unlock()
	if hold != nil {
		<-hold
	}
	if typ == v2pb.StreamType_STREAM_TYPE_RPC {
		answerRPC(stream, func(req *v2pb.RpcRequest) *v2pb.RpcResponse {
			if slices.Contains(req.GetExec().GetArgs(), "poll") {
				return execReply(0, "state ended\ncode 0\nmanager apt\nplan Inst bash [1] (2 x)\n")
			}
			return execReply(0, "ok")
		})
	}
}

// as is as whom the agents were asked since the last call.
func (f *userAgents) as() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	slices.Sort(f.seen)
	out := strings.Join(slices.Compact(f.seen), " ")
	f.seen = nil
	return out
}

func (f *userAgents) set(refuse *v2pb.StreamReject, hold chan struct{}) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.refuse, f.hold = refuse, hold
}

func (f *userAgents) roleUser(t *testing.T, name string) {
	t.Helper()
	if err := f.db.Roles().Edit(t.Context(), storage.RoleEdit{Slug: "deployer", AdminPerm: "projects:settings",
		Held: func(_, _ *storage.Role) error { return nil }, Change: func(r *storage.Role) error { r.HostUser = name; return nil }}); err != nil {
		t.Fatal(err)
	}
}

// What somebody runs on hosts runs as the user in the role, however it starts.
func TestRunsAsTheUserOfTheRole(t *testing.T) {
	f := newUserAgents(t)
	ctx, on := t.Context(), true
	bulk := BulkRequest{Project: "A", Agents: agentsOf(f.hosts)}
	name, text := "s", "id"
	script, err := f.svc.CreateScript.Do(ctx, f.callers["operator"], &CreateScriptRequest{Project: "A", ScriptFields: ScriptFields{Name: &name, Text: &text, NewHosts: &on}})
	if err != nil {
		t.Fatal(err)
	}
	for _, h := range f.hosts {
		if err := f.db.Sessions().Insert(ctx, &storage.Session{ID: "s-" + h.ID, HostID: h.ID, ProjectID: "A", GroupDispatch: true, Version: "v2", ConnectedAt: time.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	task := func(v *BulkTaskView, err error) (string, error) {
		if err != nil {
			return "", err
		}
		for agent, h := range ended(t, f.db, v.ID) {
			if h.State != storage.BulkSucceeded {
				t.Errorf("%s: %+v", agent, h)
			}
		}
		if v, err = f.svc.bulkTaskNow(ctx, storage.AllHosts(), v.ID); err == nil && v.HostUser != "deploy" {
			t.Errorf("the task does not say as whom: %+v", v)
		}
		return v.ID, err
	}
	check := ""
	for _, c := range []struct {
		what string
		call func() error
	}{
		{"exec", func() error {
			_, err := f.svc.Exec.Do(ctx, f.li, &ExecRequest{HostTarget: HostTarget{Project: "A", Host: f.hosts[0].ID}, Command: "id"})
			return err
		}},
		{"dispatch", func() error {
			res, err := f.svc.Dispatch.Do(ctx, f.li, &DispatchRequest{Project: "A", Command: "id"})
			if err == nil && len(res.Results) != 3 {
				t.Errorf("dispatch: %+v", res)
			}
			return err
		}},
		{"script", func() error {
			_, err := task(f.svc.RunScript.Do(ctx, f.li, &RunScriptRequest{ScriptRequest: ScriptRequest{Project: "A", ID: script.ID}, Agents: bulk.Agents}))
			return err
		}},
		{"check", func() (err error) {
			check, err = task(f.svc.CheckPackages.Do(ctx, f.li, &CheckPackagesRequest{BulkRequest: bulk}))
			return err
		}},
		{"install", func() error {
			_, err := task(f.svc.InstallPackages.Do(ctx, f.li, &InstallPackagesRequest{Project: "A", CheckID: check}))
			return err
		}},
		{"retry", func() error {
			f.set(&v2pb.StreamReject{Code: hostuser.CodeLookupFailed}, nil)
			failed := f.server.submitAs(t, f.li, "deploy", f.hosts...)
			ended(t, f.db, failed.ID)
			f.set(nil, nil)
			_, err := task(f.svc.RetryBulkTask.Do(ctx, f.li, &RetryBulkTaskRequest{BulkTaskRequest: BulkTaskRequest{Project: "A", ID: failed.ID}, States: []string{storage.BulkFailed}}))
			return err
		}},
	} {
		f.as()
		if err := c.call(); err != nil {
			t.Errorf("%s: %v", c.what, err)
		}
		if got := f.as(); got != "deploy" {
			t.Errorf("%s ran as %q", c.what, got)
		}
	}
	// Whoever starts it counts, not whoever wrote it, and the agent's user is
	// still that of everybody else.
	if _, err := f.svc.Exec.Do(ctx, f.callers["operator"], &ExecRequest{HostTarget: HostTarget{Project: "A", Host: f.hosts[0].ID}, Command: "id"}); err != nil || f.as() != "root" {
		t.Errorf("without a user in the role: %v", err)
	}
}

// An agent that cannot become the user runs nothing, and the answer says why.
func TestAgentCannotBecomeTheUser(t *testing.T) {
	f := newUserAgents(t)
	for code, want := range map[string]apierror.Code{
		hostuser.CodeNoSuchUser: apierror.CodeHostUser, hostuser.CodeUserIsRoot: apierror.CodeHostUser, hostuser.CodeCannotSwitch: apierror.CodeHostUser,
		hostuser.CodeUnsupported: apierror.CodeNeedsAgentUpgrade,
	} {
		f.set(&v2pb.StreamReject{Code: code, Message: "said by the agent"}, nil)
		_, err := f.svc.Exec.Do(t.Context(), f.li, &ExecRequest{HostTarget: HostTarget{Project: "A", Host: f.hosts[0].ID}, Command: "id"})
		var e *Error
		if !errors.As(err, &e) || e.Kind != want || (want == apierror.CodeHostUser) != strings.Contains(e.Msg, "said by the agent") {
			t.Errorf("%s: %v", code, err)
		}
		task := f.server.submitAs(t, f.li, "deploy", f.hosts...)
		inTask := code
		if code == hostuser.CodeUnsupported {
			inTask = string(apierror.CodeNeedsAgentUpgrade)
		}
		for agent, h := range ended(t, f.db, task.ID) {
			if h.State != storage.BulkFailed || h.Code != inTask {
				t.Errorf("%s on %s: %+v", code, agent, h)
			}
		}
	}
	if got := f.as(); got != "" {
		t.Errorf("ran as %q", got)
	}
}

// submitAs is submit for somebody who works as the user as.
func (s *bulkServer) submitAs(t *testing.T, caller *Caller, as string, hosts ...*storage.Host) *storage.BulkTask {
	t.Helper()
	may, err := s.svc.accessInProject(t.Context(), caller, authz.HostsExec, "A")
	if err != nil || may.As.Name() != as {
		t.Fatalf("as %q, %v", may.As.Name(), err)
	}
	c := &Call{Spec: &Spec{HostUser: HostUserRuns}, As: may.As, Caller: caller, Hosts: hosts, Resource: authz.Resource{ProjectID: "A"}}
	task, err := s.svc.createBulkExec(context.Background(), c, &BulkExecRequest{Project: "A", MaxConcurrency: 1, Command: "id"}, uint32(DefaultExecTimeout.Milliseconds()))
	if err != nil {
		t.Fatal(err)
	}
	s.svc.bulk.start(context.Background(), task.ID, nil)
	return task
}

// A task goes on only as the user that it began as.
func TestBulkTaskKeepsItsHostUser(t *testing.T) {
	for from, to := range map[string]string{"deploy": "www", "www": "", "": "deploy"} {
		f := newUserAgents(t)
		f.roleUser(t, from)
		hold := make(chan struct{})
		f.set(nil, hold)
		task := f.server.submitAs(t, f.li, from, f.hosts...)
		within(t, "the first host to start", func() bool { f.mu.Lock(); defer f.mu.Unlock(); return len(f.seen) == 1 })
		f.roleUser(t, to)
		close(hold)
		states := map[string]int{}
		for _, h := range ended(t, f.db, task.ID) {
			states[h.State]++
		}
		if states[storage.BulkSucceeded] != 1 || states[storage.BulkCancelled] != 2 {
			t.Errorf("%q to %q: %v", from, to, states)
		}
	}
}

// A schedule and new hosts run as the user of whoever set them.
func TestSchedulesRunAsWhoeverSetThem(t *testing.T) {
	f := newUserAgents(t)
	ctx, op := t.Context(), f.callers["operator"]
	name, text, now := "s", "id", time.Now()
	f.svc.now = func() time.Time { return now }
	v, err := f.svc.CreateScript.Do(ctx, op, &CreateScriptRequest{Project: "A", ScriptFields: ScriptFields{
		Name: &name, Text: &text, Schedule: &storage.Schedule{Every: storage.EveryDay, At: "03:00", TimeZone: "UTC"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	// The role of the operator gets a user afterwards.
	if err := f.db.Projects().AddMember(ctx, "A", op.UserID, "deployer"); err != nil {
		t.Fatal(err)
	}
	now = time.UnixMilli(v.NextRunAtMs).Add(time.Second)
	if err := f.svc.startDueScripts(ctx); err != nil {
		t.Fatal(err)
	}
	within(t, "the schedule to run on every host", func() bool { f.mu.Lock(); defer f.mu.Unlock(); return len(f.seen) == 3 })
	if got := f.as(); got != "deploy" {
		t.Errorf("the schedule ran as %q", got)
	}
}

// With a user of the hosts nobody makes a generic call of a plugin that runs a
// program, opens a file or reads the system log, nor one of a plugin that this
// server does not know.
func TestPluginCallsWithAHostUser(t *testing.T) {
	f := newUserAgents(t)
	for method, refused := range map[string]bool{
		"sys-process exec": true, "sys-files-read list_dir": true, "sys-systemd-linux unit_action": true, "sys-pkg-linux list_installed": false,
		"sys-journald-linux query": true, "sys-log-darwin query": true, "sys-log-windows query": true, "disk-monitor read": true,
		"sys-cron-linux list_cron_jobs": false, "sys-users-linux list_users": false, "sys-net-linux list_listeners": false, "sys-firewall-linux list_firewall_rules": false,
	} {
		plugin, m, _ := strings.Cut(method, " ")
		_, err := f.svc.BulkPluginCall.Do(t.Context(), f.li, &BulkPluginCallRequest{BulkRequest: BulkRequest{Project: "A", Agents: agentsOf(f.hosts)}, PluginID: "com.platypus." + plugin, Method: m})
		if authz.IsHostUser(err) != refused {
			t.Errorf("%s: %v, want refused %v", method, err, refused)
		}
	}
}

// Whoever looks at a recording, at a host or at the activity log sees as whom.
func TestTheHostUserIsShown(t *testing.T) {
	f := newUserAgents(t)
	ctx, admin, now := t.Context(), f.callers["admin"], time.Now().UTC()
	term, err := f.svc.OpenTerminal.Do(ctx, f.li, &TerminalRequest{HostTarget: HostTarget{Project: "A", Host: f.hosts[0].ID}})
	if err != nil || term.HostUser() != "deploy" {
		t.Fatalf("terminal %+v, %v", term, err)
	}
	rec := &storage.TerminalRecording{ID: "rec-1", ProjectID: "A", HostID: f.hosts[0].ID, UserID: f.li.UserID, HostUser: term.HostUser(), FilePath: "x", Status: storage.RecordingStatusCompleted, StartedAt: now}
	if err := f.db.TerminalRecordings().Create(ctx, rec); err != nil {
		t.Fatal(err)
	}
	if v, err := f.svc.GetRecording.Do(ctx, admin, &RecordingRequest{Project: "A", ID: "rec-1"}); err != nil || v.HostUser != "deploy" {
		t.Errorf("recording %+v, %v", v, err)
	}
	if err := f.db.HostWork().Begin(ctx, &storage.HostWork{ID: "w-1", ProjectID: "A", HostID: f.hosts[0].ID, UserID: f.li.UserID, Kind: storage.WorkTerminal, HostUser: "deploy", StartedAtMs: now.UnixMilli()}); err != nil {
		t.Fatal(err)
	}
	work, err := f.svc.ListHostWork.Do(ctx, admin, &HostWorkRequest{HostTarget: HostTarget{HostID: f.hosts[0].ID}})
	if err != nil || len(work.Work) != 1 || work.Work[0].HostUser != "deploy" {
		t.Errorf("work %+v, %v", work, err)
	}
}
