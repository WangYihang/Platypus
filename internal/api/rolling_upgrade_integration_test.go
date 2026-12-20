package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/agent"
	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/drain"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/objstore/objstoretest"
	"github.com/WangYihang/Platypus/internal/plugincompat"
	"github.com/WangYihang/Platypus/internal/resumable"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/storage/pgtest"
	"github.com/WangYihang/Platypus/internal/user"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// Rolling upgrade (#438), the phase-2 done-when: three replicas behind
// a load balancer, a fleet of agents and a steady stream of API
// requests; each replica in turn is drained, stopped and replaced by a
// "new version" (the first one applies an expand migration the old
// replicas do not know). No client request may fail, every agent must
// be back online and every resumable job must complete without
// restarting.
//
// What counts as a failure. The load balancer models a Kubernetes
// Service: a pod being replaced leaves the endpoints first (the preStop
// sleep), then gets SIGTERM; new requests only go to ready replicas.
// The client is a plain http.Client, which retries only what Go retries
// on its own (an idempotent request on a reused connection the server
// closed before reading it). Any transport error, any non-200 answer
// and any wrong body is a failure.

const (
	ruReplicas   = 3
	ruAgents     = 12
	ruJobs       = 4
	ruWorkers    = 4
	ruPreStop    = 300 * time.Millisecond
	ruGrace      = 3 * time.Second
	ruSpread     = 500 * time.Millisecond
	ruReconnect  = 400 * time.Millisecond
	ruProbeEvery = 50 * time.Millisecond
	ruPluginID   = "test.rolling"
	ruMethod     = "scan"
)

// ruBackend is one replica as the load balancer sees it.
type ruBackend struct {
	*itReplica
	ready   atomic.Bool // its /readyz answers 200 (probed)
	removed atomic.Bool // left the endpoints (being replaced)
}

func (b *ruBackend) probe(ctx context.Context) {
	client := &http.Client{Timeout: time.Second}
	t := time.NewTicker(ruProbeEvery)
	defer t.Stop()
	for {
		resp, err := client.Get(b.srv.URL + "/readyz")
		ok := err == nil && resp.StatusCode == http.StatusOK
		if err == nil {
			_ = resp.Body.Close()
		}
		b.ready.Store(ok)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// ruLB routes to a random ready replica still in the endpoints.
type ruLB struct {
	mu       sync.Mutex
	backends map[string]*ruBackend
}

func (lb *ruLB) set(b *ruBackend) {
	lb.mu.Lock()
	defer lb.mu.Unlock()
	lb.backends[b.id] = b
}

func (lb *ruLB) get(id string) *ruBackend {
	lb.mu.Lock()
	defer lb.mu.Unlock()
	return lb.backends[id]
}

func (lb *ruLB) all() []*ruBackend {
	lb.mu.Lock()
	defer lb.mu.Unlock()
	out := make([]*ruBackend, 0, len(lb.backends))
	for _, b := range lb.backends {
		out = append(out, b)
	}
	return out
}

func (lb *ruLB) pick() *ruBackend {
	lb.mu.Lock()
	defer lb.mu.Unlock()
	var ok []*ruBackend
	for _, b := range lb.backends {
		if b.ready.Load() && !b.removed.Load() {
			ok = append(ok, b)
		}
	}
	if len(ok) == 0 {
		return nil
	}
	return ok[rand.IntN(len(ok))] //nolint:gosec // load spreading in a test
}

// ruAgent is a simulated agent: it holds one link at a time, picks a
// replica through the load balancer, honours drain notices and
// reconnects with the real agent backoff.
type ruAgent struct {
	id     string
	lb     *ruLB
	online atomic.Bool
	links  atomic.Int32 // links held so far

	mu       sync.Mutex
	on       string            // replica holding the link now
	jobLinks map[string]bool   // replica instances that served job segments
	sawToken bool              // a segment carried a token: the job is under way
	restarts int               // segments that began a fresh round mid-job
	segments int               // segments answered
	finish   func() bool       // the job may complete
	answered map[string]string // token -> the result for it (idempotent retries)
}

func (a *ruAgent) run(ctx context.Context) {
	b := &agent.Backoff{Base: 20 * time.Millisecond, Cap: 300 * time.Millisecond}
	_ = agent.ReconnectLoop(ctx, b, func() (time.Duration, error) { return a.connect(ctx, b) }, nil)
}

// connect holds one link until it closes. A draining replica refuses
// it, as the agent-link handler does.
func (a *ruAgent) connect(ctx context.Context, b *agent.Backoff) (time.Duration, error) {
	r := a.lb.pick()
	if r == nil {
		return 0, errors.New("no ready replica")
	}
	if r.dr.Draining() {
		return 0, errors.New("503: draining")
	}
	x, y := net.Pipe()
	srvCh := make(chan *link.Session, 1)
	go func() {
		s, err := link.NewServerSession(x)
		if err != nil {
			s = nil
		}
		srvCh <- s
	}()
	cli, err := link.NewClientSession(y)
	srv := <-srvCh
	if err != nil || srv == nil {
		_ = x.Close()
		_ = y.Close()
		return 0, errors.New("link handshake failed")
	}
	id, prev := r.links.Register(a.id, srv)
	srv.SetLinkSessionID(id)
	if prev != nil {
		_ = prev.Close()
	}
	if r.runner != nil {
		r.runner.WakeAgent(a.id)
	}
	start := time.Now()
	a.links.Add(1)
	a.setOn(r.id)
	stop := context.AfterFunc(ctx, func() { _ = cli.Close() })
	defer stop()
	for {
		hdr, st, err := cli.Accept()
		if err != nil {
			break
		}
		if hdr.GetType() == v2pb.StreamType_STREAM_TYPE_LINK_DRAIN {
			within, _, _ := agent.ReadLinkDrain(hdr, st)
			b.Drained(within)
			continue
		}
		go a.serve(hdr.GetType(), st, fmt.Sprintf("%s@%p", r.id, r.itReplica)) // the instance, not just the name
	}
	a.setOn("")
	r.links.Unregister(a.id, srv)
	_ = srv.Close()
	_ = cli.Close()
	return time.Since(start), nil
}

var ruEvents struct {
	sync.Mutex
	log []string
}

func ruEvent(format string, args ...any) {
	ruEvents.Lock()
	ruEvents.log = append(ruEvents.log, time.Now().Format("05.000")+" "+fmt.Sprintf(format, args...))
	ruEvents.Unlock()
}

func (a *ruAgent) setOn(replica string) {
	ruEvent("%s on %q", a.id, replica)
	a.mu.Lock()
	a.on = replica
	a.mu.Unlock()
	a.online.Store(replica != "")
}

func (a *ruAgent) serve(typ v2pb.StreamType, st io.ReadWriteCloser, replica string) {
	if typ != v2pb.StreamType_STREAM_TYPE_RPC {
		serveITStream(typ, st, a.id) // a terminal
		return
	}
	defer func() { _ = st.Close() }()
	var req v2pb.RpcRequest
	if link.ReadFrame(st, &req) != nil {
		return
	}
	var resp *v2pb.RpcResponse
	if pc := req.GetPluginCall(); pc != nil {
		resp = &v2pb.RpcResponse{Payload: &v2pb.RpcResponse_PluginCall{PluginCall: &v2pb.PluginCallResponse{
			Payload: a.segment(pc.GetPayload(), replica),
		}}}
	} else {
		resp = &v2pb.RpcResponse{Payload: &v2pb.RpcResponse_ListDir{
			ListDir: &v2pb.ListDirResponse{Entries: []*v2pb.FileEntry{{Name: "on-" + a.id}}},
		}}
	}
	_ = link.WriteFrame(st, resp)
}

// segment is the resumable plugin: it counts segments, handing out
// token t-<n>; it completes once finish() allows. A request repeating
// an earlier token (the runner retries a segment whose answer it lost)
// gets the same answer again.
func (a *ruAgent) segment(payload []byte, replica string) []byte {
	var in struct {
		Continuation struct {
			Token string `json:"token"`
		} `json:"continuation"`
	}
	_ = json.Unmarshal(payload, &in)
	time.Sleep(10 * time.Millisecond) // some work
	a.mu.Lock()
	defer a.mu.Unlock()
	tok := in.Continuation.Token
	if tok == "" && a.sawToken {
		a.restarts++
	}
	a.sawToken = a.sawToken || tok != ""
	if out, ok := a.answered[tok]; ok {
		return []byte(out)
	}
	a.segments++
	a.jobLinks[replica] = true
	n := 0
	if tok != "" {
		n, _ = strconv.Atoi(strings.TrimPrefix(tok, "t-"))
	}
	n++
	var out []byte
	if a.finish() && n > 1 {
		out, _ = json.Marshal(map[string]any{"done": n})
	} else {
		next := "t-" + strconv.Itoa(n)
		out, _ = json.Marshal(map[string]any{"done": n, "continuation": map[string]any{"token": next}})
	}
	a.answered[tok] = string(out)
	return out
}

// ruLoad sends API requests through the load balancer until stopped.
type ruLoad struct {
	ok, failed atomic.Int64
	mu         sync.Mutex
	errs       []string
}

func (l *ruLoad) fail(format string, args ...any) {
	l.failed.Add(1)
	l.mu.Lock()
	if len(l.errs) < 20 {
		l.errs = append(l.errs, fmt.Sprintf(format, args...))
	}
	ruEvent("FAIL "+format, args...)
	l.mu.Unlock()
}

func (l *ruLoad) worker(ctx context.Context, lb *ruLB, prefix, token string, agents []*ruAgent) {
	client := &http.Client{Timeout: 30 * time.Second}
	for ctx.Err() == nil {
		a := agents[rand.IntN(len(agents))] //nolint:gosec // test load
		b := lb.pick()
		if b == nil {
			l.fail("no ready replica")
			time.Sleep(10 * time.Millisecond)
			continue
		}
		req, _ := http.NewRequest(http.MethodGet, b.srv.URL+prefix+a.id+"/fs/list?path=/tmp", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		resp, err := client.Do(req)
		if err != nil {
			l.fail("%s via %s: %v", a.id, b.id, err)
			continue
		}
		body, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "on-"+a.id) {
			l.fail("%s via %s: %d %s", a.id, b.id, resp.StatusCode, body)
			continue
		}
		l.ok.Add(1)
		time.Sleep(5 * time.Millisecond)
	}
}

// replace drains b the way main does on SIGTERM, stops it and starts
// its successor under the same name (a StatefulSet pod).
func (c *itCluster) replace(lb *ruLB, b *ruBackend, before func()) {
	t := c.t
	ruEvent("%s removed", b.id)
	b.removed.Store(true) // the endpoints drop the terminating pod...
	time.Sleep(ruPreStop) // ...while preStop sleeps
	ctx, cancel := context.WithTimeout(context.Background(), ruGrace+ruSpread+10*time.Second)
	defer cancel()
	opts := core.HandoverOptions{
		Spread: ruSpread, ReconnectWithin: ruReconnect,
		Moving: func(ids []string) { b.node.AnnounceMoving(ids, ruGrace+ruSpread+ruReconnect+5*time.Second) },
	}
	start := time.Now()
	b.dr.Shutdown(ctx, drain.Plan{
		Grace: ruGrace,
		HTTP:  b.srv.Config,
		Begin: b.node.BeginDrain,
		Handover: func(ctx context.Context, idleBy time.Time) {
			opts.IdleBy = idleBy
			b.links.Handover(ctx, opts)
			b.links.CloseAll()
		},
	})
	ruEvent("%s drained", b.id)
	b.stop()
	ruEvent("%s stopped", b.id)
	t.Logf("%s drained and stopped in %s", b.id, time.Since(start).Round(time.Millisecond))
	if before != nil {
		before()
	}
	n := &ruBackend{itReplica: c.start(b.id)}
	go n.probe(n.ctx)
	itEventually(t, 10*time.Second, n.id+" ready", n.ready.Load)
	lb.set(n)
	ruEvent("%s ready", n.id)
}

// openRUTerminal opens a terminal through b and returns how it closes.
func openRUTerminal(t *testing.T, b *ruBackend, path, token, agentID string) <-chan websocket.CloseError {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)
	term, _, err := websocket.Dial(ctx, wsURL(b.srv, path), &websocket.DialOptions{
		HTTPHeader: http.Header{"Authorization": []string{"Bearer " + token}},
	})
	if err != nil {
		t.Fatalf("terminal through %s: %v", b.id, err)
	}
	t.Cleanup(func() { _ = term.CloseNow() })
	if err := term.Write(ctx, websocket.MessageBinary, []byte(`1{"columns":80,"rows":24}`)); err != nil {
		t.Fatal(err)
	}
	readTerminalUntil(t, ctx, term, "hello from "+agentID)
	closed := make(chan websocket.CloseError, 1)
	go func() {
		for {
			if _, _, err := term.Read(ctx); err != nil {
				var ce websocket.CloseError
				if !errors.As(err, &ce) {
					ce = websocket.CloseError{Code: -1, Reason: err.Error()}
				}
				closed <- ce
				return
			}
		}
	}()
	return closed
}

// ruEnvSnapshot stores a large environment snapshot through writer, as
// an inventory collection does, and reads it back through reader the
// way the previous release does: the payload column as plain JSON, the
// encoding column unknown. With wantEncoding "" that read must work;
// it reports whether the row was written with wantEncoding.
func ruEnvSnapshot(t *testing.T, writer, reader *ruBackend, hostID, projectID, wantEncoding string) bool {
	t.Helper()
	ctx := context.Background()
	now := time.Now().UTC()
	payload, _ := json.Marshal(map[string]any{
		"collected_at_unix": now.UnixNano(),
		"processes":         []map[string]string{{"PATH": strings.Repeat("/usr/local/bin:", 64)}},
	})
	if err := writer.db.EnvSnapshots().Save(ctx, &storage.EnvSnapshot{
		HostID: hostID, ProjectID: projectID, CollectedAtUnix: now.Unix(), UpdatedAtUnix: now.Unix(), Payload: payload,
	}); err != nil {
		t.Fatalf("%s: save env snapshot: %v", writer.id, err)
	}
	var stored, encoding string
	if err := reader.db.QueryRowContext(ctx, `SELECT payload, payload_encoding FROM host_env_snapshots WHERE host_id = ?`,
		hostID).Scan(&stored, &encoding); err != nil {
		t.Fatalf("%s: read env snapshot: %v", reader.id, err)
	}
	if wantEncoding == "" && (!json.Valid([]byte(stored)) || stored != string(payload)) {
		t.Fatalf("%s cannot read the snapshot %s wrote mid-rollout (encoding %q)", reader.id, writer.id, encoding)
	}
	got, err := reader.db.EnvSnapshots().Get(ctx, hostID)
	if err != nil || string(got.Payload) != string(payload) {
		t.Fatalf("%s: snapshot did not round-trip: %v", reader.id, err)
	}
	return encoding == wantEncoding
}

// applyExpandMigration is what the new version's migration runner does
// on its first start: one additive migration past what this build
// knows. The old replicas must stay ready on it.
func applyExpandMigration(t *testing.T, pgURL string) {
	t.Helper()
	db, err := storage.OpenURL(pgURL)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	want, err := storage.ExpectedSchemaVersion()
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	for _, q := range []string{
		`ALTER TABLE hosts ADD COLUMN rolling_upgrade_probe TEXT`,
		`INSERT INTO schema_migrations(version, applied_at) VALUES (` + strconv.FormatInt(want+1, 10) + `, ` + db.Dialect.Now() + `)`,
	} {
		if _, err := db.ExecContext(ctx, q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
}

func TestRollingUpgrade(t *testing.T) {
	gin.SetMode(gin.TestMode)
	_ = objstoretest.S3(t)
	c := &itCluster{
		t: t, pgURL: pgtest.NewDatabase(t, ""),
		secret: []byte("integration-test-replica-secret-0123456789"),
		runner: &resumable.Config{
			DefaultPause: 50 * time.Millisecond, TickInterval: 50 * time.Millisecond,
			RetryBackoff: 100 * time.Millisecond, MaxConsecutiveFailures: 50,
			WaitingRecheck: time.Second,
		},
	}
	lb := &ruLB{backends: map[string]*ruBackend{}}
	ids := make([]string, ruReplicas)
	c.startOld = true // the release being replaced
	for i := range ids {
		ids[i] = "platypus-" + strconv.Itoa(i)
		b := &ruBackend{itReplica: c.start(ids[i])}
		go b.probe(b.ctx)
		lb.set(b)
	}
	for _, id := range ids {
		itEventually(t, 10*time.Second, id+" ready", lb.get(id).ready.Load)
	}

	ctx := context.Background()
	// The test's own handle: every replica's goes away in the rollout.
	db, err := storage.OpenURL(c.pgURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	admin := seedUserForAPITest(t, db, "rolling-admin", user.RoleAdmin)
	proj := seedProjectForAPITest(t, db, "rolling", admin)
	_, token := mintITSession(t, db, admin)
	prefix := "/api/v1/projects/" + proj.ID + "/agents/"

	var rolledOut atomic.Bool
	agents := make([]*ruAgent, ruAgents)
	hostIDs := map[string]string{}
	runCtx, stopAgents := context.WithCancel(ctx)
	var agentsDone sync.WaitGroup
	t.Cleanup(func() { stopAgents(); agentsDone.Wait() })
	for i := range agents {
		id := "agent-" + strconv.Itoa(i)
		h, err := db.Hosts().Upsert(ctx, &storage.HostIdentity{
			ProjectID: proj.ID, MachineID: "m-" + id, Fingerprint: "fp-" + id, Hostname: "host-" + id,
			OS: "linux", SeenAt: time.Now().UTC(), AgentID: id, InitialApproval: storage.HostApprovalApproved,
		})
		if err != nil {
			t.Fatal(err)
		}
		hostIDs[id] = h.ID
		if err := db.Hosts().SetAgentSupport(ctx, id, &plugincompat.Advertisement{
			Features: []string{plugincompat.FeatureContinuation},
		}); err != nil {
			t.Fatal(err)
		}
		agents[i] = &ruAgent{id: id, lb: lb, jobLinks: map[string]bool{}, answered: map[string]string{}, finish: rolledOut.Load}
		agentsDone.Add(1)
		go func() { defer agentsDone.Done(); agents[i].run(runCtx) }()
	}
	allOnline := func() bool {
		for _, a := range agents {
			if !a.online.Load() {
				return false
			}
		}
		return true
	}
	itEventually(t, 15*time.Second, "every agent online", allOnline)

	// Resumable jobs that run through the whole rollout: they complete
	// only once it is over.
	var leader *ruBackend
	itEventually(t, 10*time.Second, "a leader", func() bool {
		leader = lb.get(c.leader())
		return leader != nil
	})
	jobIDs := make([]string, ruJobs)
	for i := range jobIDs {
		a := agents[i]
		job, err := leader.runner.Start(ctx, resumable.StartRequest{
			ProjectID: proj.ID, HostID: hostIDs[a.id], AgentID: a.id,
			PluginID: ruPluginID, Method: ruMethod, Request: []byte(`{"scope":"all"}`), CreatedBy: admin.ID,
		})
		if err != nil {
			t.Fatal(err)
		}
		jobIDs[i] = job.ID
	}
	itEventually(t, 10*time.Second, "the jobs to make progress", func() bool {
		for _, a := range agents[:ruJobs] {
			a.mu.Lock()
			n := a.segments
			a.mu.Unlock()
			if n < 2 {
				return false
			}
		}
		return true
	})

	load := &ruLoad{}
	loadCtx, stopLoad := context.WithCancel(ctx)
	var loadDone sync.WaitGroup
	t.Cleanup(func() { stopLoad(); loadDone.Wait() }) // before the replicas stop
	for range ruWorkers {
		loadDone.Add(1)
		go func() { defer loadDone.Done(); load.worker(loadCtx, lb, prefix, token, agents) }()
	}
	time.Sleep(300 * time.Millisecond) // steady load before the first replica goes

	// A terminal open on the first replica to go outlives its grace: it
	// is closed with the "connection moved" reason the UI shows.
	termClosed := openRUTerminal(t, lb.get(ids[len(ids)-1]), prefix+agents[0].id+"/terminal/ws", token, agents[0].id)

	// Highest ordinal first, as a StatefulSet rolls; each successor must
	// be ready before the next replica goes (OrderedReady). The first
	// successor is the new version and migrates first.
	c.startOld = false
	started := time.Now()
	for i := len(ids) - 1; i >= 0; i-- {
		var before func()
		if i == len(ids)-1 {
			before = func() { applyExpandMigration(t, c.pgURL) }
		}
		c.replace(lb, lb.get(ids[i]), before)
		// The old replicas are still ready on the newer schema.
		for _, b := range lb.all() {
			if !b.ready.Load() {
				t.Fatalf("%s not ready after %s was replaced", b.id, ids[i])
			}
		}
		itEventually(t, 10*time.Second, "every agent back online", allOnline)
		if i == len(ids)-1 {
			// Mid-rollout: a snapshot the new replica writes is one the
			// old replicas read (#484).
			if !ruEnvSnapshot(t, lb.get(ids[i]), lb.get(ids[0]), hostIDs[agents[0].id], proj.ID, "") {
				t.Fatal("the new replica wrote a compressed snapshot while old replicas run")
			}
		}
	}
	// Every replica reads compressed snapshots now: the writers switch
	// once their view of the live replicas catches up.
	itEventually(t, 5*time.Second, "compressed snapshots after the rollout", func() bool {
		return ruEnvSnapshot(t, lb.get(ids[0]), lb.get(ids[1]), hostIDs[agents[1].id], proj.ID, "gzip+base64")
	})
	select {
	case ce := <-termClosed:
		if ce.Code != drain.CloseCode || ce.Reason != drain.CloseReason {
			t.Fatalf("terminal closed with %d %q, want %d %q", ce.Code, ce.Reason, drain.CloseCode, drain.CloseReason)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the terminal on the drained replica was not closed")
	}
	t.Logf("rollout of %d replicas took %s", len(ids), time.Since(started).Round(time.Millisecond))
	time.Sleep(300 * time.Millisecond) // steady load after the last one
	stopLoad()
	loadDone.Wait()
	rolledOut.Store(true)

	t.Logf("%d requests served during the rollout, %d failed", load.ok.Load(), load.failed.Load())
	if load.failed.Load() > 0 {
		t.Log(strings.Join(ruEvents.log, "\n"))
		t.Fatalf("%d client requests failed during the rollout, e.g.:\n%s", load.failed.Load(), strings.Join(load.errs, "\n"))
	}
	if load.ok.Load() < 100 {
		t.Fatalf("only %d requests served: the load did not run", load.ok.Load())
	}

	// Every agent moved and is online again, on a new replica.
	itEventually(t, 10*time.Second, "every agent online at the end", allOnline)
	for _, a := range agents {
		if a.links.Load() < 2 {
			t.Errorf("%s never moved", a.id)
		}
	}

	// The jobs complete, resumed on other replicas, never restarted.
	itEventually(t, 30*time.Second, "every resumable job completed", func() bool {
		for _, id := range jobIDs {
			j, err := db.ResumableJobs().Get(ctx, id)
			if err != nil || j.State != storage.ResumableStateDone {
				return false
			}
		}
		return true
	})
	for i, a := range agents[:ruJobs] {
		a.mu.Lock()
		restarts, links, segs := a.restarts, len(a.jobLinks), a.segments
		a.mu.Unlock()
		j, _ := db.ResumableJobs().Get(ctx, jobIDs[i])
		t.Logf("job on %s: %d segments over %d links, result %s", a.id, segs, links, j.Result)
		if restarts > 0 {
			t.Errorf("job on %s restarted from scratch %d times", a.id, restarts)
		}
		if links < 2 {
			t.Errorf("job on %s never continued on another replica (%d)", a.id, links)
		}
	}
}
