package operations

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/hostfacts/packageaudit"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/storage/storagetest"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// updating is project A with three Linux hosts that answer as
// package_updates.sh does.
type updating struct {
	*fixture
	server *bulkServer
	hosts  []*storage.Host

	mu sync.Mutex
	// starts are the runs begun, as "agent verb what"; runs is the present
	// one of each agent, boots how often it started.
	starts []string
	runs   map[string]string
	boots  map[string]int
	// exit is how the runs of an agent end; lose drops that many answers.
	exit    map[string]int
	lose    map[string]int
	running map[string]bool
	// reports are what the runs of an agent say, instead of an update of bash.
	reports map[string]string
	restart string
}

func newUpdating(t *testing.T) *updating {
	t.Helper()
	f := &updating{
		fixture: newFixtureOn(t, storagetest.OpenDB(t)), runs: map[string]string{}, boots: map[string]int{}, exit: map[string]int{},
		lose: map[string]int{}, running: map[string]bool{}, restart: packageaudit.NotNeeded,
	}
	f.hosts = threeHosts(t, f.fixture)
	if err := f.db.Hosts().Approve(context.Background(), f.hosts[2].ID, "u-a-admin", "", time.Now()); err != nil {
		t.Fatal(err)
	}
	f.boot(t, "s/1")
	return f
}

// boot starts a server process, with the agents connected to it.
func (f *updating) boot(t *testing.T, runner string) {
	t.Helper()
	f.server = newBulkServer(f.db, fakeAgents(t, f.answer, agentsOf(f.hosts)...), runner, "")
	f.svc = f.server.svc
	f.svc.bulk.updatePoll = time.Millisecond
	f.svc.bulk.updateBack = 5 * time.Second
	f.svc.bulk.packages = func(context.Context, *storage.Host) string { return f.restart }
}

func (f *updating) answer(agent string, req *v2pb.RpcRequest) *v2pb.RpcResponse {
	f.mu.Lock()
	defer f.mu.Unlock()
	reply := execReply(0, "")
	if req.GetExec().GetCommand() != "sh" {
		return reply
	}
	args := req.GetExec().GetArgs()[3:]
	switch args[0] {
	case "start":
		if f.runs[agent] != args[1] {
			f.runs[agent] = args[1]
			f.starts = append(f.starts, agent+" "+args[2]+" "+args[3])
		}
	case "poll":
		switch {
		case f.runs[agent] != args[1]:
			reply = execReply(0, "state gone\n")
		case f.running[agent]:
			reply = execReply(0, "state running\nphase installing\n")
		case f.reports[agent] != "":
			reply = execReply(0, "state ended\n"+f.reports[agent])
		default:
			reply = execReply(0, fmt.Sprintf("state ended\ncode %d\nmanager apt\nplan Inst bash [1] (2 x)\nlog\nE: broken\n", f.exit[agent]))
		}
	case "restart":
		if f.exit["restart"] == 0 {
			f.boots[agent]++
		}
	case "booted":
		reply = execReply(0, fmt.Sprint("boot ", f.boots[agent]))
	}
	if f.lose[agent] > 0 {
		f.lose[agent]--
		return nil
	}
	return reply
}

func (f *updating) wait(t *testing.T, v *BulkTaskView, err error) *BulkTaskView {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := f.svc.bulk.wait(ctx, v.ID); err != nil {
		t.Fatal(err)
	}
	if v, err = f.svc.bulkTaskNow(ctx, storage.AllHosts(), v.ID); err != nil {
		t.Fatal(err)
	}
	return v
}

func (f *updating) check(t *testing.T) *BulkTaskView {
	t.Helper()
	v, err := f.svc.CheckPackages.Do(context.Background(), f.callers["operator"], &CheckPackagesRequest{
		BulkRequest: BulkRequest{Project: "A", Agents: agentsOf(f.hosts)}, SecurityOnly: true,
	})
	return f.wait(t, v, err)
}

func (f *updating) install(t *testing.T, req InstallPackagesRequest) *BulkTaskView {
	t.Helper()
	req.Project = "A"
	v, err := f.svc.InstallPackages.Do(context.Background(), f.callers["operator"], &req)
	return f.wait(t, v, err)
}

func (f *updating) retry(t *testing.T, id string, states ...string) *BulkTaskView {
	t.Helper()
	v, err := f.svc.RetryBulkTask.Do(context.Background(), f.callers["operator"], &RetryBulkTaskRequest{
		BulkTaskRequest: BulkTaskRequest{Project: "A", ID: id}, States: states,
	})
	return f.wait(t, v, err)
}

func (f *updating) host(t *testing.T, task string, seq int) *BulkTaskHostView {
	t.Helper()
	v, err := f.svc.GetBulkTaskHost.Do(context.Background(), f.callers["operator"], &BulkTaskHostRequest{
		BulkTaskRequest: BulkTaskRequest{Project: "A", ID: task}, Seq: fmt.Sprint(seq),
	})
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestPackageUpdates(t *testing.T) {
	f := newUpdating(t)
	ctx, lost := context.Background(), f.hosts[0].AgentID
	f.lose[lost] = 3
	check := f.check(t)
	if check.Counts[storage.BulkSucceeded] != 3 || check.Title != "security updates" || len(f.starts) != 3 || !slices.Contains(f.starts, lost+" check security") {
		t.Fatalf("check %+v, starts %q", check, f.starts)
	}
	page, err := f.svc.ListBulkTaskHosts.Do(ctx, f.callers["operator"], &ListBulkTaskHostsRequest{BulkTaskRequest: BulkTaskRequest{Project: "A", ID: check.ID}})
	if err != nil || page.Hosts[0].Packages.Updated != 1 || page.Hosts[0].Packages.Changes != nil || page.Hosts[0].Packages.Log != "" {
		t.Fatalf("hosts %+v, %v", page, err)
	}
	if got := f.host(t, check.ID, 0).Packages; !slices.Equal(got.Changes, []PackageChange{{"bash", "1", "2"}}) || got.Log == "" || got.Phase != "" {
		t.Fatalf("host %+v", got)
	}

	// Needed, but not asked for; then asked for.
	f.restart = packageaudit.Needed
	done := f.install(t, InstallPackagesRequest{CheckID: check.ID, Agents: []string{lost}})
	if got := f.host(t, done.ID, 0).Packages; done.Counts[storage.BulkSucceeded] != 1 || got.Restart != packageaudit.Needed || f.boots[lost] != 0 {
		t.Fatalf("install %+v, %+v", done, got)
	}
	done = f.install(t, InstallPackagesRequest{CheckID: check.ID, Restart: true})
	if got := f.host(t, done.ID, 0).Packages; done.Counts[storage.BulkSucceeded] != 3 || got.Restart != "done" || f.boots[lost] != 1 || done.MaxConcurrency != 5 || done.StopAfter != 1 {
		t.Fatalf("install %+v, %+v", done, got)
	}

	// One that does not come back failed, although the updates are there.
	f.exit["restart"], f.svc.bulk.updateBack = 1, 20*time.Millisecond
	done = f.install(t, InstallPackagesRequest{CheckID: check.ID, Agents: []string{lost}, Restart: true})
	if got := f.host(t, done.ID, 0); got.Code != bulkCodeNotBack || got.Packages.Updated != 1 {
		t.Fatalf("host %+v", got)
	}
}

func TestPackageUpdatesRefused(t *testing.T) {
	f := newUpdating(t)
	ctx, operator := context.Background(), f.callers["operator"]
	f.exit[f.hosts[1].AgentID] = 77
	check := f.check(t)
	if got := f.host(t, check.ID, 1); got.State != storage.BulkFailed || got.Code != bulkCodeNotRoot {
		t.Fatalf("host %+v", got)
	}
	command := f.server.submit(t, operator, 1, nil, f.hosts[0])
	f.wait(t, &BulkTaskView{ID: command.ID}, nil)
	for name, c := range map[string]struct {
		req   InstallPackagesRequest
		as    string
		later time.Duration
		want  apierror.Code
	}{
		"viewer":        {InstallPackagesRequest{CheckID: check.ID}, "viewer", 0, apierror.CodeForbidden},
		"other project": {InstallPackagesRequest{Project: "B", CheckID: check.ID}, "global-admin", 0, apierror.CodeNotFound},
		"no updates":    {InstallPackagesRequest{CheckID: check.ID, Agents: agentsOf(f.hosts)}, "operator", 0, apierror.CodeInvalidArgument},
		"no check":      {InstallPackagesRequest{CheckID: command.ID}, "operator", 0, apierror.CodeInvalidArgument},
		"old":           {InstallPackagesRequest{CheckID: check.ID}, "operator", 25 * time.Hour, apierror.CodeConflict},
	} {
		if c.req.Project == "" {
			c.req.Project = "A"
		}
		f.svc.now = func() time.Time { return time.Now().Add(c.later) }
		if _, err := f.svc.InstallPackages.Do(ctx, f.callers[c.as], &c.req); KindOf(err) != c.want {
			t.Errorf("%s: %v, want %s", name, err, c.want)
		}
	}
	if len(f.starts) != 3 {
		t.Errorf("starts %q", f.starts)
	}
}

// One failure leaves the hosts alone whose turn has not come.
func TestPackageInstallStops(t *testing.T) {
	f := newUpdating(t)
	for i := range packageInstallHosts {
		f.hosts = append(f.hosts, mkTestHost(t, f.fixture, "A", fmt.Sprint("more", i), fmt.Sprint("ag-more-", i)))
		if err := f.db.Hosts().Approve(context.Background(), f.hosts[3+i].ID, "u-a-admin", "", time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	f.boot(t, "s/2")
	check := f.check(t)
	for _, h := range f.hosts {
		f.exit[h.AgentID] = 100
	}
	done := f.install(t, InstallPackagesRequest{CheckID: check.ID})
	if got := f.host(t, done.ID, 0); done.Counts[storage.BulkCancelled] < 1 || done.Codes["stopped"] < 1 || !strings.HasSuffix(got.Error, "E: broken") {
		t.Fatalf("install %+v, %+v", done, got)
	}
}

// The update goes on when the server stops, and a retry finds it again.
func TestPackageInstallOutlivesTheServer(t *testing.T) {
	f := newUpdating(t)
	ctx, agent := context.Background(), f.hosts[0].AgentID
	check := f.check(t)
	f.starts, f.running[agent] = nil, true
	started, err := f.svc.InstallPackages.Do(ctx, f.callers["operator"], &InstallPackagesRequest{Project: "A", CheckID: check.ID, Agents: []string{agent}})
	if err != nil {
		t.Fatal(err)
	}
	for f.host(t, started.ID, 0).Packages == nil || f.host(t, started.ID, 0).Packages.Phase != "installing" {
		time.Sleep(time.Millisecond)
	}
	f.server.kill()
	f.boot(t, "s/2")
	f.svc.bulk.sweep(ctx)
	if got := f.host(t, started.ID, 0); got.State != storage.BulkUnknown {
		t.Fatalf("host %+v", got)
	}
	f.mu.Lock()
	f.running[agent], f.exit[agent] = false, 100
	f.mu.Unlock()
	again := f.retry(t, started.ID, storage.BulkUnknown)
	if again.Counts[storage.BulkFailed] != 1 || len(f.starts) != 1 {
		t.Fatalf("retry %+v, starts %q", again, f.starts)
	}
	// Now it is known to have failed, so this one is a new run.
	f.exit[agent] = 0
	if last := f.retry(t, again.ID); last.Counts[storage.BulkSucceeded] != 1 || len(f.starts) != 2 {
		t.Fatalf("retry %+v, starts %q", last, f.starts)
	}
}
