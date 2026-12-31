package operations

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/cryptobox"
	"github.com/WangYihang/Platypus/internal/drain"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/storage/storagetest"
	"github.com/WangYihang/Platypus/internal/user"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// fullServer is a fixture whose server has few places for readings.
type fullServer struct {
	*fixture
	links *core.AgentLinkService

	mu   sync.Mutex
	read []string        // the agents that were read, in order
	hold <-chan struct{} // if set, each answer takes one from it, until it is closed
}

func newFullServer(t *testing.T, places int) *fullServer {
	t.Helper()
	f := &fullServer{fixture: newFixtureOn(t, storagetest.OpenDB(t))}
	for _, c := range f.callers {
		c.Origin = OriginREST
	}
	f.links = f.agents(t, f.hostA.AgentID, f.dbA.AgentID)
	f.svc = f.server(places, f.links)
	return f
}

func (f *fullServer) agents(t *testing.T, ids ...string) *core.AgentLinkService {
	return fakeAgents(t, func(agentID string, _ *v2pb.RpcRequest) *v2pb.RpcResponse {
		f.mu.Lock()
		f.read = append(f.read, agentID)
		hold := f.hold
		f.mu.Unlock()
		if hold != nil {
			<-hold
		}
		return pluginReply(map[string]any{"packages": []any{map[string]string{"name": "tar", "version": "1"}}, "backend": "apt"})
	}, ids...)
}

// server is a server process with its own places.
func (f *fullServer) server(places int, links *core.AgentLinkService) *Service {
	b := NewBulkTasks(f.db, links, nil)
	b.Drain = drain.New()
	b.hosts.reading, b.hosts.acting = newDetached(places, places)
	s := New(Deps{DB: f.db, Links: links, BulkTasks: b})
	s.readWait = 0
	return s
}

func (f *fullServer) reads() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.read)
}

// ask has the hardware of host read, and returns what goes on.
func (f *fullServer) ask(t *testing.T, s *Service, who *Caller, host *storage.Host) *StillReading {
	t.Helper()
	_, err := s.RefreshHostHardware.Do(t.Context(), who, &RefreshRequest{HostTarget: HostTarget{Project: "A", HostID: host.ID}})
	on, ok := errors.AsType[*StillReading](err)
	if !ok {
		t.Fatalf("the answer: %v", err)
	}
	return on
}

// asks is ask of what finds no place; it returns the task.
func (f *fullServer) asks(t *testing.T, who *Caller, host *storage.Host) string {
	t.Helper()
	on := f.ask(t, f.svc, who, host)
	if on.WaitingTaskID == "" {
		t.Fatalf("it does not wait: %+v", on)
	}
	return on.WaitingTaskID
}

func (f *fullServer) end(t *testing.T, id string) *storage.BulkTaskHost {
	t.Helper()
	for _, h := range ended(t, f.db, id) {
		return h
	}
	return nil
}

// take takes the only place for readings.
func (f *fullServer) take(t *testing.T) (free func()) {
	t.Helper()
	free = f.svc.reading.free()
	if free == nil {
		t.Fatal("no place is free")
	}
	return sync.OnceFunc(free)
}

func (f *fullServer) statusOf(t *testing.T, kind string) InventoryKindStatus {
	t.Helper()
	for _, k := range inventoryStatus(t, f.fixture).Kinds {
		if k.Kind == kind {
			return k
		}
	}
	t.Fatal("no status of", kind)
	return InventoryKindStatus{}
}

const waitingKind = storage.InventoryKindHardware

// All places are taken: the reading is a task that everybody sees and gets, and
// it goes on when a place is free.
func TestWaitingRead(t *testing.T) {
	f := newFullServer(t, 1)
	rows := recordActivities(t, f.db)
	free := f.take(t)
	id := f.asks(t, f.callers["operator"], f.hostA)
	v := taskIs(t, f.fixture, taskKindInventoryRead, waitingKind, storage.BulkQueued)
	if v.ID != id || !v.CanCancel || v.CanRetry || v.Hostname != f.hostA.Hostname || v.CreatedBy != f.callers["operator"].UserID {
		t.Errorf("the task: %+v", v)
	}
	if st := f.statusOf(t, waitingKind); st.WaitingTaskID != id || st.ReadingSinceUnix != v.CreatedAtMs/1000 {
		t.Errorf("the status: %+v", st)
	}
	if again := f.ask(t, f.svc, f.callers["admin"], f.hostA); again.WaitingTaskID != id || again.SinceUnix != v.CreatedAtMs/1000 {
		t.Errorf("a second click: %+v", again)
	}
	mcp := *f.callers["operator"]
	mcp.Origin = OriginMCP
	if _, err := f.svc.RefreshHostHardware.Do(t.Context(), &mcp, &RefreshRequest{HostTarget: HostTarget{HostID: f.hostA.ID}}); KindOf(err) != apierror.CodeConflict {
		t.Errorf("a model: %v", err)
	}
	if other := f.asks(t, f.callers["admin"], f.dbA); other == id {
		t.Error("two hosts share a task")
	}
	if got := f.reads(); len(got) != 0 {
		t.Fatalf("read without a place: %v", got)
	}
	free()
	if h := f.end(t, id); h.State != storage.BulkSucceeded {
		t.Errorf("the end: %+v", h)
	}
	within(t, "both hosts read", func() bool { return len(f.reads()) == 2 && len(f.svc.reading.taken) == 0 })
	if got := f.reads(); got[0] != f.hostA.AgentID {
		t.Errorf("not in turn: %v", got)
	}
	if st := f.statusOf(t, waitingKind); st.WaitingTaskID != "" || st.ReadingSinceUnix != 0 || st.LastSuccessUnix == 0 {
		t.Errorf("the status then: %+v", st)
	}
	for _, r := range rows("bulk_task.end", 0) {
		t.Errorf("a task that somebody is told of: %+v", r)
	}
}

// With a free place nothing is stored, and what others wait for goes first.
func TestReadWithAFreePlace(t *testing.T) {
	f := newFullServer(t, 1)
	f.svc.readWait = time.Hour
	if _, err := f.svc.RefreshHostHardware.Do(t.Context(), f.callers["operator"], &RefreshRequest{HostTarget: HostTarget{HostID: f.hostA.ID}}); err != nil {
		t.Fatal(err)
	}
	if got := tasksOf(t, f.fixture, "admin"); len(got) != 0 {
		t.Errorf("it left %+v", got)
	}
}

// What has no task still waits for a short time only: an action, and a page
// that was only opened.
func TestNoTaskForAnAction(t *testing.T) {
	defer func(d time.Duration) { placeWait = d }(placeWait)
	placeWait = 10 * time.Millisecond
	f := newFullServer(t, 1)
	defer f.take(t)()
	_, err := f.svc.RefreshHostContainers.Do(t.Context(), f.callers["operator"], &ContainersRefreshRequest{HostTarget: HostTarget{HostID: f.hostA.ID}, Opened: true})
	if KindOf(err) != apierror.CodeUnavailable {
		t.Errorf("an opened page: %v", err)
	}
	res, err := f.svc.BulkPluginCall.Do(t.Context(), f.callers["admin"], &BulkPluginCallRequest{
		BulkRequest: BulkRequest{Project: "A", Agents: []string{f.hostA.AgentID}},
		PluginID:    "com.platypus.sys-systemd-linux", Method: "unit_action", Payload: []byte(`{"name":"nginx.service","action":"restart"}`),
	})
	if err == nil && (len(res.Replies) != 1 || res.Replies[0].Err == "") {
		t.Errorf("an action: %+v", res)
	}
	if got := tasksOf(t, f.fixture, "admin"); len(got) != 0 || len(f.reads()) != 0 {
		t.Errorf("tasks %+v, asked %v", got, f.reads())
	}
}

// Readings leave places for actions, which may take all of them.
func TestReadingsLeavePlacesForActions(t *testing.T) {
	defer func(d time.Duration) { placeWait = d }(placeWait)
	placeWait = 10 * time.Millisecond
	f := newFullServer(t, 1)
	f.svc.bulk.hosts.reading, f.svc.bulk.hosts.acting = newDetached(2, 1)
	f.svc.reading, f.svc.acting = f.svc.bulk.hosts.reading, f.svc.bulk.hosts.acting
	restart := func() error {
		res, err := f.svc.BulkPluginCall.Do(t.Context(), f.callers["admin"], &BulkPluginCallRequest{
			BulkRequest: BulkRequest{Project: "A", Agents: []string{f.dbA.AgentID}},
			PluginID:    "com.platypus.sys-systemd-linux", Method: "unit_action", Payload: []byte(`{"name":"nginx.service","action":"restart"}`),
		})
		if err == nil && len(res.Replies) == 1 && res.Replies[0].Err != "" {
			return errors.New(res.Replies[0].Err)
		}
		return err
	}
	read := f.take(t) // all that readings may have
	id := f.asks(t, f.callers["operator"], f.hostA)
	if err := restart(); err != nil || !slices.Contains(f.reads(), f.dbA.AgentID) || slices.Contains(f.reads(), f.hostA.AgentID) {
		t.Errorf("an action beside readings: %v, asked %v", err, f.reads())
	}
	read()
	if h := f.end(t, id); h.State != storage.BulkSucceeded {
		t.Errorf("the reading: %+v", h)
	}
	within(t, "the place is back", func() bool { return len(f.svc.reading.taken) == 0 })

	first, second := f.svc.acting.free(), f.svc.acting.free()
	if first == nil || second == nil {
		t.Fatal("actions cannot have all places")
	}
	if err := restart(); KindOf(err) != apierror.CodeUnavailable {
		t.Errorf("one action too many: %v", err)
	}
	id = f.asks(t, f.callers["operator"], f.hostA)
	first() // is not for readings
	if h := hostRows(t, f.db, id)[f.hostA.AgentID]; h.State != storage.BulkQueued {
		t.Errorf("read in a place for actions: %+v", h)
	}
	second()
	if h := f.end(t, id); h.State != storage.BulkSucceeded {
		t.Errorf("the reading after the actions: %+v", h)
	}
}

// The numbers hold whoever comes when, and are the same for all parts of a server.
func TestPlacesOfAServer(t *testing.T) {
	b := NewBulkTasks(storagetest.OpenDB(t), core.NewAgentLinkService(), nil)
	rest, mcp := New(Deps{DB: b.db, BulkTasks: b}), New(Deps{DB: b.db, BulkTasks: b})
	if rest.reading != mcp.reading || rest.acting != mcp.acting || rest.reading != b.hosts.reading {
		t.Fatal("each has places of its own")
	}
	fill := func(p places) (n int, empty func()) {
		var all []func()
		for done := p.free(); done != nil; done = p.free() {
			all = append(all, done)
		}
		return len(all), func() {
			for _, done := range all {
				done()
			}
		}
	}
	r, noReads := fill(mcp.reading)
	a, noActs := fill(rest.acting)
	if r != maxDetachedReads || r+a != maxDetached {
		t.Errorf("%d readings, and %d actions beside them", r, a)
	}
	noReads()
	noActs()
	if a, noActs = fill(rest.acting); a != maxDetached {
		t.Errorf("%d actions", a)
	}
	noActs()

	var reads, all, mostReads, most atomic.Int64
	enter := func(n, highest *atomic.Int64) {
		now := n.Add(1)
		for old := highest.Load(); now > old && !highest.CompareAndSwap(old, now); old = highest.Load() {
		}
	}
	var wg sync.WaitGroup
	for i := range 3 * maxDetached {
		wg.Go(func() {
			from := rest.acting
			if i%3 > 0 {
				from = mcp.reading
			}
			for range 20 {
				done, err := from.wait(t.Context())
				if err != nil {
					t.Error(err)
					return
				}
				enter(&all, &most)
				if i%3 > 0 {
					enter(&reads, &mostReads)
				}
				time.Sleep(100 * time.Microsecond)
				if i%3 > 0 {
					reads.Add(-1)
				}
				all.Add(-1)
				done()
			}
		})
	}
	wg.Wait()
	if mostReads.Load() > maxDetachedReads || most.Load() > maxDetached {
		t.Errorf("at most %d readings and %d in total", mostReads.Load(), most.Load())
	}
	if len(rest.acting.taken) != 0 || len(rest.acting.kept) != 0 {
		t.Error("places are not given back")
	}
}

// Without a key nothing can be stored: the reading waits as an action does.
func TestReadWithoutAKey(t *testing.T) {
	defer func(d time.Duration) { placeWait = d }(placeWait)
	placeWait = 10 * time.Millisecond
	f := newFullServer(t, 1)
	t.Setenv(cryptobox.EnvVar, "")
	defer f.take(t)()
	_, err := f.svc.RefreshHostHardware.Do(t.Context(), f.callers["operator"], &RefreshRequest{HostTarget: HostTarget{HostID: f.hostA.ID}})
	if KindOf(err) != apierror.CodeUnavailable {
		t.Errorf("the answer: %v", err)
	}
}

// Who has the fewest that run is next, however many somebody else asked for.
func TestWaitingReadsTakeTurns(t *testing.T) {
	f := newFullServer(t, 2)
	var many []*storage.Host
	for i := range 4 {
		many = append(many, mkTestHost(t, f.fixture, "A", fmt.Sprintf("m%d", i), fmt.Sprintf("ag-m-%d", i)))
	}
	ids := []string{f.dbA.AgentID}
	for _, h := range many {
		ids = append(ids, h.AgentID)
	}
	f.svc = f.server(2, f.agents(t, ids...))
	hold := make(chan struct{})
	f.hold = hold
	for _, h := range many[:2] {
		if on := f.ask(t, f.svc, f.callers["operator"], h); on.WaitingTaskID != "" {
			t.Fatalf("a place was free: %+v", on)
		}
	}
	within(t, "two run", func() bool { return len(f.reads()) == 2 })
	waits := []string{f.asks(t, f.callers["operator"], many[2]), f.asks(t, f.callers["operator"], many[3])}
	other := f.asks(t, f.callers["admin"], f.dbA)
	got, err := f.db.BulkTasks().QueuedInTurn(t.Context(), taskKindInventoryRead)
	if err != nil || len(got) != 3 || got[0].ID != other || got[1].ID != waits[0] || got[2].ID != waits[1] {
		t.Fatalf("the turns: %+v %v", got, err)
	}
	hold <- struct{}{} // one of the two ends
	within(t, "the next is read", func() bool { return len(f.reads()) == 3 })
	if read := f.reads(); read[2] != f.dbA.AgentID {
		t.Errorf("read %v", read)
	}
	close(hold)
	within(t, "all are read", func() bool { return len(f.reads()) == 5 && len(f.svc.reading.taken) == 0 })
}

// Somebody cancels it, and it is not read.
func TestCancelAWaitingRead(t *testing.T) {
	f := newFullServer(t, 1)
	free := f.take(t)
	id := f.asks(t, f.callers["operator"], f.hostA)
	v, err := f.svc.CancelBulkTask.Do(t.Context(), f.callers["operator"], &BulkTaskRequest{Project: "A", ID: id})
	if err != nil || v.Counts[storage.BulkCancelled] != 1 {
		t.Fatalf("cancel: %+v %v", v, err)
	}
	if st := f.statusOf(t, waitingKind); st.WaitingTaskID != "" || st.ReadingSinceUnix != 0 {
		t.Errorf("the status: %+v", st)
	}
	next := f.asks(t, f.callers["admin"], f.hostA)
	if next == id {
		t.Error("the cancelled one waits again")
	}
	free()
	f.end(t, next)
	if got := f.reads(); len(got) != 1 {
		t.Errorf("read %d times", len(got))
	}
}

// A right, a token or the host is gone when its turn comes.
func TestWaitingReadIsCheckedAgain(t *testing.T) {
	pat := func(t *testing.T, f *fullServer) *Caller {
		who, now := *f.callers["operator"], time.Now()
		p := &storage.PAT{
			TokenID: "pat-1", SecretHash: []byte("x"), UserID: who.UserID, Name: "ci", Scopes: []string{string(authz.InventoryRefresh)},
			Projects: storage.TokenProjects{All: true}, CreatedAt: now, ExpiresAt: now.Add(time.Hour),
		}
		if err := f.db.AuthTokens().CreatePAT(t.Context(), p); err != nil {
			t.Fatal(err)
		}
		who.SetToken(p.TokenID, p.Scopes, p.Projects)
		return &who
	}
	for name, c := range map[string]struct {
		who  func(*testing.T, *fullServer) *Caller
		do   func(context.Context, *fullServer) error
		code string
	}{
		"the token is revoked": {who: pat, code: bulkCodeForbidden, do: func(ctx context.Context, f *fullServer) error {
			return f.db.AuthTokens().Revoke(ctx, "pat-1", f.callers["operator"].UserID, "test", time.Now())
		}},
		"the token has expired": {who: pat, code: bulkCodeForbidden, do: func(ctx context.Context, f *fullServer) error {
			_, err := f.db.ExecContext(ctx, `UPDATE auth_tokens SET expires_at = ? WHERE token_id = 'pat-1'`, time.Now().Add(-time.Minute).UTC())
			return err
		}},
		"no member any more": {code: bulkCodeForbidden, do: func(ctx context.Context, f *fullServer) error {
			return f.db.Projects().RemoveMember(ctx, "A", f.callers["operator"].UserID)
		}},
		"only a viewer now": {code: bulkCodeForbidden, do: func(ctx context.Context, f *fullServer) error {
			return f.db.Projects().AddMember(ctx, "A", f.callers["operator"].UserID, user.RoleViewer)
		}},
		"the host is removed": {code: bulkCodeHostArchived, do: func(ctx context.Context, f *fullServer) error {
			return f.db.Hosts().Remove(ctx, f.hostA.ID, f.callers["admin"].UserID, "old", time.Now())
		}},
		"the host is archived": {code: bulkCodeHostArchived, do: func(ctx context.Context, f *fullServer) error {
			return f.db.Hosts().Archive(ctx, f.hostA.ID, f.callers["admin"].UserID, "old", time.Now())
		}},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFullServer(t, 1)
			free, who := f.take(t), f.callers["operator"]
			if c.who != nil {
				who = c.who(t, f)
			}
			id := f.asks(t, who, f.hostA)
			if err := c.do(t.Context(), f); err != nil {
				t.Fatal(err)
			}
			free()
			if h := f.end(t, id); h.State != storage.BulkCancelled || h.Code != c.code {
				t.Errorf("the end: %+v", h)
			}
			if got := f.reads(); len(got) != 0 {
				t.Errorf("it was read: %v", got)
			}
		})
	}
}

// A host that is offline is refused at once. One that went offline has a
// minute to come back, and holds up nobody.
func TestWaitingReadOfAnOfflineHost(t *testing.T) {
	f := newFullServer(t, 1)
	free := f.take(t)
	off := mkTestHost(t, f.fixture, "A", "off", "ag-off")
	_, err := f.svc.RefreshHostHardware.Do(t.Context(), f.callers["operator"], &RefreshRequest{HostTarget: HostTarget{HostID: off.ID}})
	if KindOf(err) != apierror.CodeOffline {
		t.Fatalf("offline: %v", err)
	}
	if got := tasksOf(t, f.fixture, "admin"); len(got) != 0 {
		t.Fatalf("it left %+v", got)
	}
	first := f.asks(t, f.callers["operator"], f.hostA)
	sess, _ := f.links.Get(f.hostA.AgentID)
	f.links.Unregister(f.hostA.AgentID, sess)
	second := f.asks(t, f.callers["operator"], f.dbA)
	free()
	if h := f.end(t, second); h.State != storage.BulkSucceeded {
		t.Errorf("the other host: %+v", h)
	}
	within(t, "no more to start", func() bool { return !f.svc.bulk.readsWait() })
	if h := hostRows(t, f.db, first)[f.hostA.AgentID]; h.State != storage.BulkQueued {
		t.Fatalf("too early: %+v", h)
	}
	f.svc.bulk.reads.away[first] = time.Now().Add(-bulkReconnectWait)
	f.svc.bulk.tendReads(t.Context())
	if h := f.end(t, first); h.State != storage.BulkOffline {
		t.Errorf("still offline: %+v", h)
	}
}

// After an hour it is given up, and can be asked for again.
func TestWaitingReadGivesUp(t *testing.T) {
	f := newFullServer(t, 1)
	free := f.take(t)
	id := f.asks(t, f.callers["operator"], f.hostA)
	if _, err := f.db.ExecContext(t.Context(), `UPDATE bulk_tasks SET created_at = ? WHERE id = ?`, time.Now().Add(-maxReadWait-time.Minute).UnixMilli(), id); err != nil {
		t.Fatal(err)
	}
	f.svc.bulk.tendReads(t.Context())
	if h := f.end(t, id); h.State != storage.BulkFailed || h.Code != bulkCodeServerBusy {
		t.Fatalf("the end: %+v", h)
	}
	again, err := f.svc.RetryBulkTask.Do(t.Context(), f.callers["operator"], &RetryBulkTaskRequest{BulkTaskRequest: BulkTaskRequest{Project: "A", ID: id}})
	if err != nil || again.RetryOf != id || again.Counts[storage.BulkQueued] != 1 {
		t.Fatalf("again: %+v %v", again, err)
	}
	free()
	if h := f.end(t, again.ID); h.State != storage.BulkSucceeded {
		t.Errorf("the end of the second: %+v", h)
	}
}

// The server stops while it waits; the next one goes on with it.
func TestWaitingReadAfterARestart(t *testing.T) {
	f := newFullServer(t, 1)
	free := f.take(t)
	id := f.asks(t, f.callers["operator"], f.hostA)
	f.svc.bulk.Drain.Begin()
	within(t, "the first one ends", func() bool { return !f.svc.bulk.readsWait() })
	free()
	if h := hostRows(t, f.db, id)[f.hostA.AgentID]; h.State != storage.BulkQueued {
		t.Fatalf("a stopping server started it: %+v", h)
	}
	f.svc = f.server(1, f.links)
	ctx, stop := context.WithCancel(t.Context())
	over := make(chan struct{})
	go func() { f.svc.bulk.Run(ctx); close(over) }()
	if h := f.end(t, id); h.State != storage.BulkSucceeded {
		t.Errorf("the end: %+v", h)
	}
	if got := f.reads(); len(got) != 1 {
		t.Errorf("read %d times", len(got))
	}
	stop()
	waitClosed(t, "the server to stop", over)
}

// Two replicas: the one with a free place starts it, once, also for a host
// whose link the other has. One that dies leaves what waits to the other.
func TestWaitingReadsOfTwoReplicas(t *testing.T) {
	f := newFullServer(t, 1)
	a, b := startBulkNode(t, f.db, "a"), startBulkNode(t, f.db, "b")
	var hosts []*storage.Host
	for i := range 8 {
		id := fmt.Sprintf("ag-n-%d", i)
		hosts = append(hosts, mkTestHost(t, f.fixture, "A", fmt.Sprintf("n%d", i), id))
		sess, _ := f.agents(t, id).Get(id)
		b.links.Register(id, sess)
	}
	shrink := func(s *Service) (free func()) {
		s.readWait = 0
		var all []func()
		for {
			done := s.reading.free()
			if done == nil {
				break
			}
			all = append(all, done)
		}
		return func() {
			for _, done := range all {
				done()
			}
		}
	}
	shrink(a.svc)
	free := shrink(b.svc)
	ids := []string{}
	for _, h := range hosts {
		on := f.ask(t, a.svc, f.callers["operator"], h)
		if same := f.ask(t, b.svc, f.callers["admin"], h); on.WaitingTaskID == "" || same.WaitingTaskID != on.WaitingTaskID {
			t.Fatalf("two of the same: %+v %+v", on, same)
		}
		ids = append(ids, on.WaitingTaskID)
	}
	a.die()
	a.stop()
	free()
	for _, id := range ids {
		if h := f.end(t, id); h.State != storage.BulkSucceeded {
			t.Errorf("the end: %+v", h)
		}
	}
	got := f.reads()
	slices.Sort(got)
	if len(got) != len(hosts) || len(slices.Compact(got)) != len(hosts) {
		t.Errorf("read %v", got)
	}
}
