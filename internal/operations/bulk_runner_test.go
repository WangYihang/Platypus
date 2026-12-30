package operations

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/WangYihang/Platypus/internal/activity"
	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/cluster"
	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/drain"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/objstore"
	"github.com/WangYihang/Platypus/internal/plugincompat"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/storage/storagetest"
	"github.com/WangYihang/Platypus/internal/user"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// execCounter is a fleet of fake agents that counts how often each one
// runs what it is sent: a command, an agent upgrade or a plugin install.
type execCounter struct {
	mu      sync.Mutex
	runs    map[string]int
	running int
	highest int
	// hold, when set for an agent, keeps its answer back until closed.
	hold map[string]chan struct{}
	// started gets the agent id of each run that starts.
	started chan string
}

func newExecCounter() *execCounter {
	return &execCounter{runs: map[string]int{}, hold: map[string]chan struct{}{}, started: make(chan string, 1000)}
}

func (e *execCounter) handle(agentID string, req *v2pb.RpcRequest) *v2pb.RpcResponse {
	e.run(agentID)
	return execReply(0, "ran "+req.GetExec().GetCommand())
}

// serve answers one stream of any of the three kinds.
func (e *execCounter) serve(agentID string, hdr *v2pb.StreamHeader, stream io.ReadWriteCloser) {
	switch hdr.GetType() {
	case v2pb.StreamType_STREAM_TYPE_AGENT_UPGRADE:
		_ = link.WriteFrame(stream, &v2pb.UpgradeProgress{Phase: v2pb.UpgradeProgress_PHASE_DOWNLOAD, BytesDone: 1, BytesTotal: 2})
		e.run(agentID)
		_ = link.WriteFrame(stream, &v2pb.UpgradeProgress{Phase: v2pb.UpgradeProgress_PHASE_EXITING, ResolvedVersion: "2.0.0"})
	case v2pb.StreamType_STREAM_TYPE_PLUGIN_MGMT:
		var req v2pb.PluginMgmtRequest
		_ = proto.Unmarshal(hdr.Metadata, &req)
		if !emptyList(&req, stream) {
			e.run(agentID)
			installReply(stream, &v2pb.PluginInstallProgress{Phase: v2pb.PluginInstallProgress_PHASE_INSTALLED})
		}
	default:
		answerRPC(stream, func(req *v2pb.RpcRequest) *v2pb.RpcResponse { return e.handle(agentID, req) })
	}
}

func (e *execCounter) run(agentID string) {
	e.mu.Lock()
	e.runs[agentID]++
	e.running++
	e.highest = max(e.highest, e.running)
	hold := e.hold[agentID]
	e.mu.Unlock()
	e.started <- agentID
	if hold != nil {
		<-hold
	} else {
		time.Sleep(time.Millisecond)
	}
	e.mu.Lock()
	e.running--
	e.mu.Unlock()
}

func execReply(code int32, stdout string) *v2pb.RpcResponse {
	return &v2pb.RpcResponse{Payload: &v2pb.RpcResponse_Exec{Exec: &v2pb.ExecResponse{ExitCode: code, Stdout: []byte(stdout)}}}
}

func (e *execCounter) count(agentID string) int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.runs[agentID]
}

// connect gives the agents a link to svc.
func (e *execCounter) connect(t *testing.T, svc *core.AgentLinkService, agentIDs ...string) {
	t.Helper()
	for _, id := range agentIDs {
		svc.Register(id, fakeStreamSession(t, func(hdr *v2pb.StreamHeader, stream io.ReadWriteCloser) { e.serve(id, hdr, stream) }))
	}
}

// bulkServer is one server process as far as bulk tasks go. A server
// whose killAt point is reached stops there: its goroutines end at
// their next step and nothing it did not commit happens.
type bulkServer struct {
	svc    *Service
	links  *core.AgentLinkService
	killAt string
	dead   atomic.Bool
	killed chan struct{}
	stop   context.CancelFunc
}

func newBulkServer(db *storage.DB, links *core.AgentLinkService, runner, killAt string) *bulkServer {
	b := NewBulkTasks(db, links, nil)
	b.Runner = runner
	s := &bulkServer{links: links, killAt: killAt, killed: make(chan struct{}), stop: func() {}}
	b.probe = func(point string) error {
		if point == s.killAt {
			s.kill()
		}
		if s.dead.Load() {
			runtime.Goexit()
		}
		return nil
	}
	s.svc = New(Deps{DB: db, Links: links, BulkTasks: b})
	return s
}

func (s *bulkServer) kill() {
	if s.dead.CompareAndSwap(false, true) {
		s.stop()
		close(s.killed)
	}
}

// run starts the server's background loop.
func (s *bulkServer) run(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	s.stop = cancel
	t.Cleanup(cancel)
	go s.svc.bulk.Run(ctx)
}

// submit creates a bulk command as caller and starts it, without
// waiting.
func (s *bulkServer) submit(t *testing.T, caller *Caller, concurrency int, env map[string]string, hosts ...*storage.Host) *storage.BulkTask {
	t.Helper()
	c := &Call{Caller: caller, Hosts: hosts, Resource: authz.Resource{ProjectID: "A"}}
	req := &BulkExecRequest{Project: "A", MaxConcurrency: concurrency, Command: "id", Env: env}
	task, err := s.svc.createBulkExec(context.Background(), c, req, uint32(DefaultExecTimeout.Milliseconds()))
	if err != nil {
		t.Fatal(err)
	}
	s.svc.bulk.start(context.Background(), task.ID, nil)
	return task
}

// submitKind is submit for any kind: hosts run as the kind's operation
// would run them, by a user who may.
func (s *bulkServer) submitKind(t *testing.T, f *fixture, kind string, concurrency int, hosts ...*storage.Host) *storage.BulkTask {
	t.Helper()
	ctx := context.Background()
	c := &Call{Caller: f.callers["admin"], Hosts: hosts, Resource: authz.Resource{ProjectID: "A"}}
	var id string
	switch kind {
	case bulkKindExec:
		return s.submit(t, c.Caller, concurrency, nil, hosts...)
	case bulkKindAgentUpgrade:
		s.svc.upg.MaxConcurrency = concurrency
		b, err := s.svc.StartUpgradeBatch.Do(ctx, c.Caller, &StartUpgradeBatchRequest{Project: "A", AgentIDs: agentsOf(hosts)})
		if err != nil {
			t.Fatal(err)
		}
		id = b.ID
	default:
		bulkTestPublisher.trust(t, f.db)
		build, _ := testBuild(new(atomic.Int32))(ctx)
		build.Requirements = plugincompat.Requirements{}
		plan := &pushPlan{build: build, pub: vettedPublisher{KeyID: bulkTestPublisher.id, Status: PublisherTrusted}}
		s.svc.bulk.installs = concurrency // before the task is there: a running server starts it at once
		task, err := s.svc.createPluginTask(ctx, c, &bulkPush{kind: kind, source: "inline"}, plan, taskHosts(hosts))
		if err != nil {
			t.Fatal(err)
		}
		s.svc.bulk.start(ctx, task.ID, nil)
		id = task.ID
	}
	task, err := f.db.BulkTasks().Get(ctx, storage.AllHosts(), id)
	if err != nil {
		t.Fatal(err)
	}
	return task
}

// localStore is an object store in a directory of the test's.
func localStore(t *testing.T) objstore.Store {
	t.Helper()
	s, err := objstore.NewLocal(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func within(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func waitClosed(t *testing.T, what string, ch <-chan struct{}) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(20 * time.Second):
		t.Fatalf("timed out waiting for %s", what)
	}
}

// ended waits for the task to end and returns its hosts by agent.
func ended(t *testing.T, db *storage.DB, id string) map[string]*storage.BulkTaskHost {
	t.Helper()
	within(t, "the task to end", func() bool {
		task, err := db.BulkTasks().Get(context.Background(), storage.AllHosts(), id)
		return err == nil && task.FinishedAt != 0
	})
	return hostRows(t, db, id)
}

func hostRows(t *testing.T, db *storage.DB, id string) map[string]*storage.BulkTaskHost {
	t.Helper()
	rows, err := db.BulkTasks().Hosts(context.Background(), storage.AllHosts(), id, storage.BulkHostFilter{})
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]*storage.BulkTaskHost{}
	for _, h := range rows {
		out[h.AgentID] = h
	}
	return out
}

func recordActivities(t *testing.T, db *storage.DB) func(action string, want int) []*storage.Activity {
	t.Helper()
	rec := activity.New(db)
	activity.SetRecorder(rec)
	t.Cleanup(func() {
		activity.SetRecorder(nil)
		rec.Close()
	})
	return func(action string, want int) []*storage.Activity {
		t.Helper()
		var rows []*storage.Activity
		// Rows are written in the background, a task's end row after its
		// end is stored.
		within(t, fmt.Sprintf("%d %s rows", want, action), func() bool {
			var err error
			rows, _, err = db.Activities().List(context.Background(), storage.AllHosts(), storage.ActivityFilter{Actions: []string{action}})
			if err != nil {
				t.Fatal(err)
			}
			return len(rows) >= want
		})
		return rows
	}
}

func threeHosts(t *testing.T, f *fixture) []*storage.Host {
	return []*storage.Host{f.hostA, f.dbA, mkTestHost(t, f, "A", "third", "ag-third-a")}
}

func agentsOf(hosts []*storage.Host) []string {
	out := make([]string, len(hosts))
	for i, h := range hosts {
		out[i] = h.AgentID
	}
	return out
}

// The crash table of #533, for every kind: the server stops at each point
// of running a host, another process takes over, and the operation
// reaches every host at most once. The host it stopped at reads unknown
// whenever the request may have been sent, and one retry runs it again;
// the ones not started yet carry on.
func TestBulkCrashPoints(t *testing.T) {
	for _, kind := range []string{bulkKindExec, bulkKindAgentUpgrade, bulkKindPluginInstall} {
		t.Run(kind, func(t *testing.T) { testBulkCrashPoints(t, kind) })
	}
}

func testBulkCrashPoints(t *testing.T, kind string) {
	for _, tc := range []struct {
		name, killAt string
		noReply      bool // the server stops while the agent runs
		inDoubt      bool // the claim commits, its answer is lost
		wantState    string
		wantRuns     int
	}{
		{name: "before the claim", killAt: bulkPointClaim, wantState: storage.BulkSucceeded, wantRuns: 1},
		{name: "claim commit in doubt", inDoubt: true, wantState: storage.BulkUnknown, wantRuns: 0},
		{name: "claimed, not yet sent", killAt: bulkPointClaimed, wantState: storage.BulkUnknown, wantRuns: 0},
		{name: "about to send", killAt: bulkPointSend, wantState: storage.BulkUnknown, wantRuns: 0},
		{name: "sent, no reply", noReply: true, wantState: storage.BulkUnknown, wantRuns: 1},
		{name: "reply received, not stored", killAt: bulkPointStore, wantState: storage.BulkUnknown, wantRuns: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixtureOn(t, storagetest.OpenDB(t))
			rows := recordActivities(t, f.db)
			hosts := threeHosts(t, f)
			agents := newExecCounter()
			links := core.NewAgentLinkService()
			agents.connect(t, links, agentsOf(hosts)...)
			first := hosts[0].AgentID
			if tc.noReply {
				agents.hold[first] = make(chan struct{})
				defer close(agents.hold[first]) // ends the first server's call
			}

			builds := localStore(t)
			a := newBulkServer(f.db, links, "s/1", tc.killAt)
			a.svc.bulk.Builds = builds
			if tc.inDoubt {
				a.svc.bulk.probe = func(point string) error {
					if point == bulkPointClaimed {
						return errors.New("connection lost at commit")
					}
					return nil
				}
			}
			a.run(t)
			task := a.submitKind(t, f, kind, 1, hosts...)
			switch {
			case tc.noReply:
				<-agents.started
				a.kill()
			case tc.inDoubt:
				<-a.svc.bulk.start(context.Background(), task.ID, nil)
				a.stop()
			default:
				waitClosed(t, "the server to stop", a.killed)
			}

			b := newBulkServer(f.db, links, "s/2", "")
			b.svc.bulk.Builds = builds
			b.run(t)
			got := ended(t, f.db, task.ID)
			if h := got[first]; h.State != tc.wantState || agents.count(first) != tc.wantRuns {
				t.Errorf("first host = %s (%s), run %d times; want %s, run %d times", h.State, h.Error, agents.count(first), tc.wantState, tc.wantRuns)
			}
			for _, h := range hosts[1:] {
				if g := got[h.AgentID]; g.State != storage.BulkSucceeded || agents.count(h.AgentID) != 1 {
					t.Errorf("%s = %s (%s), run %d times; want succeeded, once", h.AgentID, g.State, g.Error, agents.count(h.AgentID))
				}
			}
			if n := len(rows("bulk_task.end", 1)); n != 1 {
				t.Errorf("%d end rows, want 1", n)
			}
			if tc.wantState != storage.BulkUnknown {
				return
			}
			agents.mu.Lock()
			delete(agents.hold, first)
			agents.mu.Unlock()
			again, err := b.svc.RetryBulkTask.Do(context.Background(), f.callers["admin"], &RetryBulkTaskRequest{
				Project: "A", ID: task.ID, States: []string{storage.BulkUnknown},
			})
			if err != nil {
				t.Fatal(err)
			}
			got = ended(t, f.db, again.ID)
			if h := got[first]; len(got) != 1 || h.State != storage.BulkSucceeded || agents.count(first) != tc.wantRuns+1 {
				t.Errorf("retried = %+v, run %d times", h, agents.count(first))
			}
		})
	}
}

// An answer that could not be stored at first is stored on a later try;
// the command is not sent again.
func TestBulkStoreRetried(t *testing.T) {
	f := newFixtureOn(t, storagetest.OpenDB(t))
	agents, links := newExecCounter(), core.NewAgentLinkService()
	agents.connect(t, links, f.hostA.AgentID)
	s := newBulkServer(f.db, links, "s/1", "")
	var tries atomic.Int32
	s.svc.bulk.probe = func(point string) error {
		if point == bulkPointStore && tries.Add(1) < 3 {
			return errors.New("database is away")
		}
		return nil
	}
	task := s.submit(t, f.callers["operator"], 0, nil, f.hostA)
	if h := ended(t, f.db, task.ID)[f.hostA.AgentID]; h.State != storage.BulkSucceeded || agents.count(h.AgentID) != 1 {
		t.Errorf("host = %+v, run %d times", h, agents.count(h.AgentID))
	}
}

// bulkNode is a replica in a cluster: a real node with its own database
// handle, links and bulk runner.
type bulkNode struct {
	*bulkServer
	node *cluster.Node
	db   *storage.DB
	die  context.CancelFunc // stops its heartbeat
}

func startBulkNode(t *testing.T, db *storage.DB, id string) *bulkNode {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()
	links := core.NewAgentLinkService()
	node, err := cluster.New(db, links, cluster.LocalBus{}, cluster.Config{
		ReplicaID: id, Listen: addr, Advertise: addr, Secret: []byte("0123456789abcdef0123456789abcdef-secret"),
		Heartbeat: 200 * time.Millisecond, LeaseTTL: 900 * time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	if err := node.Start(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cancel(); node.Close(context.Background()) })
	s := newBulkServer(db, links, node.Holder(), "")
	s.svc.bulk.LiveSince = node.LiveSince
	s.run(t)
	return &bulkNode{bulkServer: s, node: node, db: db, die: cancel}
}

// Two replicas share a task. While both live, one runs hosts the other
// holds the links of, and a task never exceeds its concurrency. When
// the runner dies its running host reads unknown and the other replica
// runs the queued ones; nothing runs twice. The dead one's late answer
// still counts.
func TestBulkTwoReplicas(t *testing.T) {
	for _, kind := range []string{bulkKindExec, bulkKindAgentUpgrade, bulkKindPluginInstall} {
		t.Run(kind, func(t *testing.T) { testBulkTwoReplicas(t, kind) })
	}
}

func testBulkTwoReplicas(t *testing.T, kind string) {
	db := storagetest.OpenDB(t)
	f := newFixtureOn(t, db)
	agents := newExecCounter()
	a, b := startBulkNode(t, db, "a"), startBulkNode(t, db, "b")
	a.svc.bulk.Builds = localStore(t)
	b.svc.bulk.Builds = a.svc.bulk.Builds

	var hosts []*storage.Host
	for i := range 24 {
		h := mkTestHost(t, f, "A", fmt.Sprintf("n%d", i), fmt.Sprintf("ag-n-%d", i))
		hosts = append(hosts, h)
		agents.connect(t, []*bulkNode{a, b}[i%2].links, h.AgentID)
	}

	// Both replicas run the same task at once.
	task := a.submitKind(t, f, kind, 3, hosts...)
	b.svc.bulk.start(context.Background(), task.ID, nil)
	for id, h := range ended(t, db, task.ID) {
		if h.State != storage.BulkSucceeded || agents.count(id) != 1 {
			t.Errorf("%s = %s (%s), run %d times", id, h.State, h.Error, agents.count(id))
		}
	}
	if agents.highest > 3 {
		t.Errorf("%d hosts ran at once, limit 3", agents.highest)
	}

	// a dies while a host runs and the others wait.
	slow := hosts[1] // linked to b, run by a
	release := make(chan struct{})
	agents.mu.Lock()
	agents.runs = map[string]int{}
	agents.hold[slow.AgentID] = release
	agents.mu.Unlock()
	for len(agents.started) > 0 {
		<-agents.started
	}
	// b must not take part before a is dead.
	b.stop()
	task = a.submitKind(t, f, kind, 1, slow, hosts[3], hosts[5])
	if got := <-agents.started; got != slow.AgentID {
		t.Fatalf("%s ran first", got)
	}
	a.die()
	a.stop()
	b.run(t)
	within(t, "the dead replica's host to read unknown", func() bool {
		return hostRows(t, db, task.ID)[slow.AgentID].State == storage.BulkUnknown
	})
	got := ended(t, db, task.ID)
	for _, h := range []*storage.Host{hosts[3], hosts[5]} {
		if g := got[h.AgentID]; g.State != storage.BulkSucceeded || g.Runner != b.node.Holder() || agents.count(h.AgentID) != 1 {
			t.Errorf("%s = %s by %s, run %d times; want succeeded by b, once", h.AgentID, g.State, g.Runner, agents.count(h.AgentID))
		}
	}
	// It was only cut off: its answer comes late and replaces unknown.
	close(release)
	within(t, "the late answer", func() bool {
		return hostRows(t, db, task.ID)[slow.AgentID].State == storage.BulkSucceeded
	})
	if n := agents.count(slow.AgentID); n != 1 {
		t.Errorf("%s ran %d times", slow.AgentID, n)
	}
}

// What changes while a task runs applies to the hosts not started yet.
func TestBulkAuthorizedAgainPerHost(t *testing.T) {
	ctx := context.Background()
	now := time.Now().UTC()
	pat := func(f *fixture, scopes ...string) *Caller {
		op := *f.callers["operator"]
		op.Token, op.TokenID, op.Origin = true, "pat-1", OriginREST
		if err := f.db.AuthTokens().CreatePAT(ctx, &storage.PAT{
			TokenID: "pat-1", SecretHash: []byte("x"), UserID: op.UserID, Name: "n", Scopes: scopes, Projects: storage.TokenProjects{All: true},
			CreatedAt: now, ExpiresAt: now.Add(time.Hour),
		}); err != nil {
			t.Fatal(err)
		}
		return &op
	}
	for name, tc := range map[string]struct {
		caller func(f *fixture) *Caller
		change func(f *fixture) error
		code   string
		// others is what the third host, untouched itself, reads.
		others string
	}{
		"role lost": {
			change: func(f *fixture) error {
				return f.db.Projects().AddMember(ctx, "A", f.callers["operator"].UserID, user.RoleViewer)
			}, code: bulkCodeForbidden, others: storage.BulkCancelled,
		},
		"left the project": {
			change: func(f *fixture) error {
				return f.db.Projects().RemoveMember(ctx, "A", f.callers["operator"].UserID)
			}, code: bulkCodeForbidden, others: storage.BulkCancelled,
		},
		"user deleted": {
			change: func(f *fixture) error { return f.db.Users().Delete(ctx, f.callers["operator"].UserID) },
			code:   bulkCodeForbidden, others: storage.BulkCancelled,
		},
		"token revoked": {
			caller: func(f *fixture) *Caller { return pat(f, "hosts:exec") },
			change: func(f *fixture) error { return f.db.AuthTokens().Revoke(ctx, "pat-1", "u-global-admin", "", now) },
			code:   bulkCodeForbidden, others: storage.BulkCancelled,
		},
		"token out of scope": {
			caller: func(f *fixture) *Caller { return pat(f, "hosts:exec") },
			change: func(f *fixture) error {
				_, err := f.db.ExecContext(ctx, `UPDATE auth_tokens SET scopes = '["hosts:read"]' WHERE token_id = 'pat-1'`)
				return err
			},
			code: bulkCodeForbidden, others: storage.BulkCancelled,
		},
		"token for another project": {
			caller: func(f *fixture) *Caller { return pat(f, "hosts:exec") },
			change: func(f *fixture) error {
				return f.db.AuthTokens().UpdatePAT(ctx, "pat-1", func(p *storage.PAT) error {
					p.Projects = storage.TokenProjects{IDs: []string{"B"}}
					return nil
				})
			},
			code: bulkCodeForbidden, others: storage.BulkCancelled,
		},
		"token still valid": {
			caller: func(f *fixture) *Caller { return pat(f, "hosts:exec") },
			change: func(*fixture) error { return nil }, others: storage.BulkSucceeded,
		},
		"host archived": {
			change: func(f *fixture) error { return f.db.Hosts().Archive(ctx, f.dbA.ID, "u-global-admin", "", now) },
			code:   bulkCodeHostArchived, others: storage.BulkSucceeded,
		},
		"host rejected": {
			change: func(f *fixture) error {
				_, err := f.db.ExecContext(ctx, `UPDATE hosts SET approval_status = 'rejected' WHERE id = ?`, f.dbA.ID)
				return err
			},
			code: bulkCodeHostRejected, others: storage.BulkSucceeded,
		},
		"host moved": {
			change: func(f *fixture) error {
				_, err := f.db.ExecContext(ctx, `UPDATE hosts SET project_id = 'B' WHERE id = ?`, f.dbA.ID)
				return err
			},
			code: bulkCodeHostGone, others: storage.BulkSucceeded,
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixtureOn(t, storagetest.OpenDB(t))
			hosts := threeHosts(t, f)
			agents, links := newExecCounter(), core.NewAgentLinkService()
			agents.connect(t, links, agentsOf(hosts)...)
			first := hosts[0].AgentID
			agents.hold[first] = make(chan struct{})
			caller := f.callers["operator"]
			if tc.caller != nil {
				caller = tc.caller(f)
			}
			s := newBulkServer(f.db, links, "s/1", "")
			task := s.submit(t, caller, 1, nil, hosts...)
			<-agents.started
			if err := tc.change(f); err != nil {
				t.Fatal(err)
			}
			close(agents.hold[first])
			got := ended(t, f.db, task.ID)
			if h := got[first]; h.State != storage.BulkSucceeded {
				t.Errorf("running host = %+v", h)
			}
			if tc.code == "" {
				if h := got[f.dbA.AgentID]; h.State != storage.BulkSucceeded {
					t.Errorf("second host = %+v", h)
				}
			} else if h := got[f.dbA.AgentID]; h.State != storage.BulkCancelled || h.Code != tc.code || agents.count(h.AgentID) != 0 {
				t.Errorf("second host = %+v, run %d times; want cancelled, %s", h, agents.count(h.AgentID), tc.code)
			}
			if h := got[hosts[2].AgentID]; h.State != tc.others {
				t.Errorf("third host = %+v, want %s", h, tc.others)
			}
		})
	}
}

// After a restart, hosts that never started wait for their agents to
// reconnect before they run, and count as offline only after a while.
func TestBulkAdoptWaitsForAgents(t *testing.T) {
	f := newFixtureOn(t, storagetest.OpenDB(t))
	ctx := context.Background()
	agents, links := newExecCounter(), core.NewAgentLinkService()
	old := newBulkServer(f.db, links, "s/1", bulkPointClaim)
	task := old.submit(t, f.callers["operator"], 0, nil, f.hostA, f.dbA)
	waitClosed(t, "the server to stop", old.killed)

	b := newBulkServer(f.db, links, "s/2", "").svc.bulk
	waiting := b.adopt(ctx, nil)
	if _, ok := waiting[task.ID]; !ok || b.runsHere(task.ID) {
		t.Fatalf("waiting = %v", waiting)
	}
	agents.connect(t, links, f.hostA.AgentID)
	b.adopt(ctx, waiting)
	within(t, "the connected agent to run", func() bool {
		return hostRows(t, f.db, task.ID)[f.hostA.AgentID].State == storage.BulkSucceeded
	})
	if h := hostRows(t, f.db, task.ID)[f.dbA.AgentID]; h.State != storage.BulkQueued {
		t.Errorf("the other host = %+v, want queued", h)
	}
	within(t, "the pump to end", func() bool { return !b.runsHere(task.ID) })
	b.adopt(ctx, map[string]time.Time{task.ID: time.Now().Add(-bulkReconnectWait)})
	if h := ended(t, f.db, task.ID)[f.dbA.AgentID]; h.State != storage.BulkOffline {
		t.Errorf("the other host = %+v, want offline", h)
	}
}

// A draining server claims nothing more, and lets the running host
// finish.
func TestBulkDrain(t *testing.T) {
	f := newFixtureOn(t, storagetest.OpenDB(t))
	agents, links := newExecCounter(), core.NewAgentLinkService()
	agents.connect(t, links, f.hostA.AgentID, f.dbA.AgentID)
	agents.hold[f.hostA.AgentID] = make(chan struct{})
	s := newBulkServer(f.db, links, "s/1", "")
	s.svc.bulk.Drain = drain.New()
	task := s.submit(t, f.callers["operator"], 1, nil, f.hostA, f.dbA)
	<-agents.started
	s.svc.bulk.Drain.Begin()
	idle := s.svc.bulk.start(context.Background(), task.ID, nil)
	close(agents.hold[f.hostA.AgentID])
	waitClosed(t, "the running host", idle)
	s.svc.bulk.adopt(context.Background(), nil)
	got := hostRows(t, f.db, task.ID)
	if got[f.hostA.AgentID].State != storage.BulkSucceeded || got[f.dbA.AgentID].State != storage.BulkQueued {
		t.Errorf("hosts = %+v, %+v", got[f.hostA.AgentID], got[f.dbA.AgentID])
	}

	next := newBulkServer(f.db, links, "s/2", "")
	next.run(t)
	if h := ended(t, f.db, task.ID)[f.dbA.AgentID]; h.State != storage.BulkSucceeded || agents.count(h.AgentID) != 1 {
		t.Errorf("the queued host on the next server = %+v", h)
	}
}

// What the server cannot be sure of is unknown; only an answer or an
// error from before sending is not.
func TestBulkExecOutcome(t *testing.T) {
	f := newFixtureOn(t, storagetest.OpenDB(t))
	hosts := map[string]*storage.Host{}
	var all []*storage.Host
	for _, n := range []string{"ok", "exit", "agent-error", "exec-error", "odd", "hangup", "closed", "offline", "refuses", "look-only"} {
		hosts[n] = mkTestHost(t, f, "A", n, "ag-"+n)
		all = append(all, hosts[n])
	}
	links := core.NewAgentLinkService()
	answer := func(n string, h func(*v2pb.RpcRequest) *v2pb.RpcResponse) {
		links.Register(hosts[n].AgentID, fakeAgentSession(t, h))
	}
	fixed := func(r *v2pb.RpcResponse) func(*v2pb.RpcRequest) *v2pb.RpcResponse {
		return func(*v2pb.RpcRequest) *v2pb.RpcResponse { return r }
	}
	answer("ok", fixed(execReply(0, "fine")))
	answer("exit", fixed(execReply(3, "")))
	answer("agent-error", fixed(&v2pb.RpcResponse{Error: "no"}))
	answer("exec-error", fixed(&v2pb.RpcResponse{Payload: &v2pb.RpcResponse_Exec{Exec: &v2pb.ExecResponse{Error: "timed out"}}}))
	answer("refuses", fixed(&v2pb.RpcResponse{Error: lookonlyRefusal}))
	answer("look-only", func(*v2pb.RpcRequest) *v2pb.RpcResponse {
		t.Error("a command went to a look-only host")
		return nil
	})
	setLookOnly(t, f.db, hosts["look-only"].AgentID)
	answer("odd", fixed(&v2pb.RpcResponse{}))
	answer("hangup", func(*v2pb.RpcRequest) *v2pb.RpcResponse {
		sess, _ := links.Get(hosts["hangup"].AgentID)
		_ = sess.Close()
		return nil
	})
	closed := fakeAgentSession(t, fixed(nil))
	_ = closed.Close()
	links.Register(hosts["closed"].AgentID, closed)

	s := newBulkServer(f.db, links, "s/1", "")
	got := ended(t, f.db, s.submit(t, f.callers["operator"], 0, nil, all...).ID)
	for n, want := range map[string][2]string{
		"ok":          {storage.BulkSucceeded, ""},
		"exit":        {storage.BulkFailed, bulkCodeExitNonzero},
		"agent-error": {storage.BulkFailed, bulkCodeAgentError},
		"exec-error":  {storage.BulkFailed, bulkCodeAgentError},
		"odd":         {storage.BulkUnknown, bulkCodeNoReply},
		"hangup":      {storage.BulkUnknown, bulkCodeNoReply},
		"closed":      {storage.BulkFailed, bulkCodeNotSent},
		"offline":     {storage.BulkOffline, ""},
		"refuses":     {storage.BulkFailed, bulkCodeLookOnly},
		"look-only":   {storage.BulkCancelled, bulkCodeLookOnly},
	} {
		if h := got[hosts[n].AgentID]; h.State != want[0] || h.Code != want[1] {
			t.Errorf("%s = %s/%s (%s), want %v", n, h.State, h.Code, h.Error, want)
		}
	}
}

// A caller names an agent twice: it runs once, and both rows say what
// happened.
func TestBulkExecRepeatedAgentRunsOnce(t *testing.T) {
	f := newFixtureOn(t, storagetest.OpenDB(t))
	agents, links := newExecCounter(), core.NewAgentLinkService()
	agents.connect(t, links, f.hostA.AgentID, f.dbA.AgentID)
	s := newBulkServer(f.db, links, "s/1", "")
	res, err := s.svc.BulkExec.Do(context.Background(), f.callers["operator"], &BulkExecRequest{
		Project: "A", Agents: []string{f.hostA.AgentID, f.dbA.AgentID, f.hostA.AgentID}, Command: "id",
	})
	if err != nil || len(res.Replies) != 3 {
		t.Fatalf("res = %+v, %v", res, err)
	}
	for i, id := range []string{f.hostA.AgentID, f.dbA.AgentID, f.hostA.AgentID} {
		if r := res.Replies[i]; r.AgentID != id || r.Err != "" || string(r.Resp.GetExec().GetStdout()) != "ran id" {
			t.Errorf("reply %d = %+v", i, r)
		}
		if n := agents.count(id); n != 1 {
			t.Errorf("%s ran %d times", id, n)
		}
	}
}

// A caller who disconnects stops the hosts not started yet; the running
// one finishes and keeps its result.
func TestBulkExecCallerDisconnects(t *testing.T) {
	f := newFixtureOn(t, storagetest.OpenDB(t))
	agents, links := newExecCounter(), core.NewAgentLinkService()
	agents.connect(t, links, f.hostA.AgentID, f.dbA.AgentID)
	agents.hold[f.hostA.AgentID] = make(chan struct{})
	s := newBulkServer(f.db, links, "s/1", "")
	ctx, disconnect := context.WithCancel(context.Background())
	go func() {
		<-agents.started
		disconnect()
	}()
	res, err := s.svc.BulkExec.Do(ctx, f.callers["operator"], &BulkExecRequest{
		Project: "A", Agents: []string{f.hostA.AgentID, f.dbA.AgentID}, MaxConcurrency: 1, Command: "id",
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range res.Replies {
		if r.Err != context.Canceled.Error() {
			t.Errorf("reply = %+v", r)
		}
	}
	close(agents.hold[f.hostA.AgentID])
	tasks, _, err := f.db.BulkTasks().List(context.Background(), storage.AllHosts(), storage.BulkTaskFilter{ProjectID: "A", Kinds: []string{bulkKindExec}})
	if err != nil || len(tasks) != 1 {
		t.Fatalf("tasks = %v, %v", tasks, err)
	}
	got := ended(t, f.db, tasks[0].ID)
	if h := got[f.hostA.AgentID]; h.State != storage.BulkSucceeded {
		t.Errorf("running host = %+v", h)
	}
	if h := got[f.dbA.AgentID]; h.State != storage.BulkCancelled || h.Code != bulkCodeDisconnected || agents.count(h.AgentID) != 0 {
		t.Errorf("queued host = %+v, run %d times", h, agents.count(h.AgentID))
	}
}

// Environment values reach the agent and nothing else: not the stored
// request, not the activity log.
func TestBulkExecEnvironmentStaysSecret(t *testing.T) {
	f := newFixtureOn(t, storagetest.OpenDB(t))
	rows := recordActivities(t, f.db)
	var got map[string]string
	links := fakeAgents(t, func(_ string, req *v2pb.RpcRequest) *v2pb.RpcResponse {
		got = req.GetExec().GetEnv()
		return execReply(0, "")
	}, f.hostA.AgentID)
	s := newBulkServer(f.db, links, "s/1", "")
	if _, err := s.svc.BulkExec.Do(context.Background(), f.callers["operator"], &BulkExecRequest{
		Project: "A", Agents: []string{f.hostA.AgentID}, Command: "id", Env: map[string]string{"TOKEN": "s3cret"},
	}); err != nil {
		t.Fatal(err)
	}
	if got["TOKEN"] != "s3cret" {
		t.Errorf("agent got %v", got)
	}
	tasks, _, _ := f.db.BulkTasks().List(context.Background(), storage.AllHosts(), storage.BulkTaskFilter{ProjectID: "A", Kinds: []string{bulkKindExec}})
	task, err := f.db.BulkTasks().Get(context.Background(), storage.AllHosts(), tasks[0].ID)
	if err != nil || strings.Contains(task.Request, "s3cret") || !strings.Contains(task.Request, "TOKEN") {
		t.Errorf("stored request = %s, %v", task.Request, err)
	}
	if left, err := f.db.BulkTasks().Secrets(context.Background(), task.ID); err != nil || left != "" {
		t.Errorf("secrets after the end = %q, %v", left, err)
	}
	for _, action := range []string{"command.exec.bulk", "bulk_task.end"} {
		r := rows(action, 1)
		if len(r) != 1 {
			t.Fatalf("%d %s rows", len(r), action)
		}
		if strings.Contains(r[0].Meta+r[0].Error, "s3cret") || !strings.Contains(r[0].Meta+r[0].TargetID, task.ID) {
			t.Errorf("%s row = %+v", action, r[0])
		}
	}
}

// Without a key-encryption key nothing is stored in clear and nothing
// is sent.
func TestBulkExecNeedsKey(t *testing.T) {
	t.Setenv("PLATYPUS_CA_KEK", "")
	f := newFixtureOn(t, storagetest.OpenDB(t))
	agents, links := newExecCounter(), core.NewAgentLinkService()
	agents.connect(t, links, f.hostA.AgentID)
	_, err := New(Deps{DB: f.db, Links: links}).BulkExec.Do(context.Background(), f.callers["operator"], &BulkExecRequest{
		Project: "A", Agents: []string{f.hostA.AgentID}, Command: "id",
	})
	if KindOf(err) != apierror.CodeNotConfigured || agents.count(f.hostA.AgentID) != 0 {
		t.Errorf("err = %v, run %d times", err, agents.count(f.hostA.AgentID))
	}
}

// A task outlives the sign-in of the call that started it: what may still run
// is asked for each host (admit), not of the call.
func TestBulkTaskHasNoCheckOfItsCall(t *testing.T) {
	f := newFixture(t)
	s := newBulkServer(f.db, core.NewAgentLinkService(), "r1", "")
	kind, asked := s.svc.bulk.kinds[bulkKindExec], make(chan error, 1)
	kind.prepare = func(ctx context.Context, _ *storage.BulkTask, _ string) (*bulkWork, error) {
		asked <- storage.AskWriteCheck(ctx, f.db)
		return nil, errNotNow
	}
	s.svc.bulk.kinds[bulkKindExec] = kind
	over := func(context.Context, *storage.WriteReader) error { return storage.ErrSignedOut }
	task := s.submit(t, f.callers["admin"], 1, nil, f.hostA)
	<-asked // the start of submit
	for s.svc.bulk.runsHere(task.ID) {
		runtime.Gosched()
	}
	<-s.svc.bulk.start(storage.WithWriteCheck(t.Context(), over), task.ID, nil)
	if err := <-asked; err != nil {
		t.Errorf("the task has the check of the call: %v", err)
	}
}

// A panic in one host's work ends that host only; whether the agent
// acted is not known.
func TestBulkHostPanic(t *testing.T) {
	f := newFixture(t)
	s := newBulkServer(f.db, core.NewAgentLinkService(), "r1", "")
	kind := s.svc.bulk.kinds[bulkKindExec]
	kind.prepare = func(context.Context, *storage.BulkTask, string) (*bulkWork, error) {
		return &bulkWork{timeout: time.Minute, run: func(_ context.Context, h *storage.Host, _ authz.HostUser, _ func(string)) bulkOutcome {
			if h.ID == f.hostA.ID {
				panic("unexpected answer")
			}
			return bulkOutcome{state: storage.BulkSucceeded}
		}}, nil
	}
	s.svc.bulk.kinds[bulkKindExec] = kind
	task := s.submit(t, f.callers["admin"], 2, nil, f.hostA, f.dbA)
	hosts := ended(t, f.db, task.ID)
	if h := hosts[f.hostA.AgentID]; h.State != storage.BulkUnknown || h.Error == "" {
		t.Errorf("host with the panic = %+v", h)
	}
	if h := hosts[f.dbA.AgentID]; h.State != storage.BulkSucceeded {
		t.Errorf("other host = %+v", h)
	}
}

// setLookOnly makes agentID one whose host is set to look only.
func setLookOnly(t *testing.T, db *storage.DB, agentID string) {
	t.Helper()
	if err := db.Hosts().SetAgentSupport(t.Context(), agentID, &plugincompat.Advertisement{Features: []string{plugincompat.FeatureLookOnly}}); err != nil {
		t.Fatal(err)
	}
}

// Only the tasks that a look-only agent accepts are sent to it.
func TestBulkKindsForLookOnlyHosts(t *testing.T) {
	f := newFixtureOn(t, storagetest.OpenDB(t))
	s := newBulkServer(f.db, core.NewAgentLinkService(), "s/1", "")
	var got []string
	for name, k := range s.svc.bulk.kinds {
		if k.lookOnly {
			got = append(got, name)
		}
	}
	slices.Sort(got)
	if want := []string{bulkKindAgentUpgrade, bulkKindHostReport, taskKindInventoryRead, bulkKindPluginInstall, bulkKindPluginUpgrade}; !slices.Equal(got, want) {
		t.Errorf("sent to look-only hosts: %q, want %q", got, want)
	}
}

// What a plugin install came to keeps the code of the refusal, wherever the
// agent put it.
func TestPluginOutcome_LookOnly(t *testing.T) {
	for _, r := range []BulkInstallReply{
		{Status: BulkInstallFailed, Error: lookonlyRefusal},
		{Status: BulkInstallFailed, Code: bulkCodeLookOnly, Error: "refused", Progress: make([]InstallProgress, 1)},
	} {
		out := pluginOutcome(r)
		if stored := pluginResultOf(&storage.BulkTaskHost{Result: out.result}); out.code != bulkCodeLookOnly || stored.Code != bulkCodeLookOnly {
			t.Errorf("%+v: %s, stored %+v", r, out.code, stored)
		}
	}
}
