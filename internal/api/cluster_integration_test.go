package api

import (
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/cluster"
	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/drain"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/objstore/objstoretest"
	"github.com/WangYihang/Platypus/internal/ops"
	"github.com/WangYihang/Platypus/internal/optoken"
	"github.com/WangYihang/Platypus/internal/recording"
	"github.com/WangYihang/Platypus/internal/resumable"
	"github.com/WangYihang/Platypus/internal/share"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/storage/pgtest"
	"github.com/WangYihang/Platypus/internal/user"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// Multi-replica integration test: three in-process replicas
// share one PostgreSQL database and one S3 (MinIO) bucket, each with
// its own database pool, token cache, /notify hub, link registry,
// replica channel, bus listener and elector, wired as main.go wires
// them (WireClusterBus).

const (
	itHeartbeat = 200 * time.Millisecond
	itLeaseTTL  = 1500 * time.Millisecond
)

type itReplica struct {
	id       string
	db       *storage.DB
	node     *cluster.Node
	links    *core.AgentLinkService
	verifier *TokenVerifier
	notify   *NotifyHub
	auth     *Auth
	dr       *drain.State
	runner   *resumable.Runner // with itCluster.runner set
	srv      *httptest.Server
	ctx      context.Context // ends when the replica stops
	cancel   context.CancelFunc
	stopped  sync.Once
}

// itCluster is the shared state of one test cluster.
type itCluster struct {
	t       *testing.T
	pgURL   string
	secret  []byte
	leaders sync.Map // replica id -> bool (leading now)
	// runner, when set, runs resumable jobs on the elected replica.
	runner *resumable.Config
	// startOld, when set, starts replicas as the previous release: they
	// advertise none of the gated on-disk formats.
	startOld bool
}

func (c *itCluster) start(id string) *itReplica {
	t := c.t
	t.Helper()
	db, err := storage.OpenURL(c.pgURL)
	if err != nil {
		t.Fatal(err)
	}
	db.ReplicaID = id
	ctx, cancel := context.WithCancel(context.Background())
	r := &itReplica{id: id, db: db, ctx: ctx, cancel: cancel, links: core.NewAgentLinkService(), dr: drain.New()}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()
	boot := cluster.NewBootID()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	bus := cluster.NewPGBus(db, c.pgURL, id+"/"+boot, logger)
	ready := make(chan struct{})
	go bus.Run(ctx, ready)
	select {
	case <-ready:
	case <-time.After(10 * time.Second):
		t.Fatalf("%s: bus not ready", id)
	}
	var formats []string // this build's
	if c.startOld {
		formats = []string{}
	}
	r.node, err = cluster.New(db, r.links, bus, cluster.Config{
		ReplicaID: id, Listen: addr, Advertise: addr, Secret: c.secret,
		Heartbeat: itHeartbeat, LeaseTTL: itLeaseTTL, BootID: boot, Logger: logger, Formats: formats,
	})
	if err != nil {
		t.Fatal(err)
	}

	r.verifier = NewTokenVerifier(db, optoken.NewCache(64, 30*time.Second))
	rbac := NewRBAC(db, r.verifier)
	r.notify = NewNotifyHub(NotifyVisibility(db), r.verifier.Refresh)
	go r.notify.Run(ctx)
	r.auth = NewAuth()
	r.auth.UseSharedWSTickets(db)
	r.auth.SetOpaqueVerifier(r.verifier)
	if c.runner != nil {
		inv := resumable.NewRPCInvoker(r.links)
		r.runner = resumable.New(db, inv, inv, resumable.WithLogger(logger), ResumableRelay(bus), resumable.WithConfig(*c.runner))
	}
	WireClusterBus(bus, ClusterRelay{Verifier: r.verifier, Notify: r.notify, Runner: r.runner, Hosts: db.Relay()})

	recMgr := recording.NewWithStore(db, objstoretest.S3(t), "recordings", t.TempDir(), true)
	engine := gin.New()
	RegisterWebSocketRoutes(engine, r.auth, r.notify)
	RegisterV2AgentRPCRoutes(engine, r.links, rbac)
	RegisterV2TerminalRoute(engine, r.links, rbac, recMgr, share.NewHub())
	want, err := storage.ExpectedSchemaVersion()
	if err != nil {
		t.Fatal(err)
	}
	engine.GET("/readyz", gin.WrapH(ops.NewProbes(ops.DBCheck(db), ops.MigrationsCheck(db, want), r.dr.Check())))
	handler := r.dr.Handler(engine)
	r.node.SetHTTPHandler(handler)
	if err := r.node.Start(ctx); err != nil {
		t.Fatal(err)
	}
	el := r.node.Elector()
	el.Add("probe", func(ctx context.Context) {
		c.leaders.Store(id, true)
		<-ctx.Done()
		c.leaders.Store(id, false)
	})
	el.Add("janitor", r.node.Janitor)
	if r.runner != nil {
		el.Add("resumable-runner", r.runner.Run)
	}
	go el.Run(ctx)
	r.srv = httptest.NewServer(handler)
	t.Cleanup(func() { r.stop() })
	return r
}

// stop shuts the replica down the way main does.
func (r *itReplica) stop() {
	r.stopped.Do(func() {
		r.srv.Close()
		r.node.Close(context.Background())
		r.cancel()
		_ = r.db.Close()
	})
}

// kill simulates a crash: the database goes away first, so the lease
// is neither renewed nor released and no row is cleaned up.
func (r *itReplica) kill() {
	_ = r.db.Close()
	r.srv.Close()
	r.cancel()
}

func (c *itCluster) leader() string {
	found := ""
	c.leaders.Range(func(k, v any) bool {
		if v.(bool) {
			found = k.(string)
		}
		return found == ""
	})
	return found
}

// itAgent registers an agent link on r: RPC list_dir answers one entry
// naming the agent, a process stream acks, prints a banner and echoes.
func itAgent(t *testing.T, r *itReplica, agentID string) {
	t.Helper()
	srv, agent := itLink(t)
	go func() {
		for {
			hdr, st, err := agent.Accept()
			if err != nil {
				return
			}
			go serveITStream(hdr.Type, st, agentID)
		}
	}()
	r.links.Register(agentID, srv)
}

// itLink is both ends of an agent's link.
func itLink(t *testing.T) (srv, agent *link.Session) {
	t.Helper()
	a, b := net.Pipe()
	srvCh := make(chan *link.Session, 1)
	go func() {
		s, err := link.NewServerSession(a)
		if err != nil {
			t.Errorf("server session: %v", err)
		}
		srvCh <- s
	}()
	agent, err := link.NewClientSession(b)
	if err != nil {
		t.Fatal(err)
	}
	srv = <-srvCh
	t.Cleanup(func() { _ = agent.Close(); _ = srv.Close() })
	return srv, agent
}

func serveITStream(typ v2pb.StreamType, st io.ReadWriteCloser, agentID string) {
	defer func() { _ = st.Close() }()
	switch typ {
	case v2pb.StreamType_STREAM_TYPE_RPC:
		var req v2pb.RpcRequest
		if link.ReadFrame(st, &req) != nil {
			return
		}
		_ = link.WriteFrame(st, &v2pb.RpcResponse{Payload: &v2pb.RpcResponse_ListDir{
			ListDir: &v2pb.ListDirResponse{Entries: []*v2pb.FileEntry{{Name: "on-" + agentID}}},
		}})
	case v2pb.StreamType_STREAM_TYPE_PROCESS_OPEN:
		_ = link.WriteFrame(st, &v2pb.ProcessOpenResponse{Pid: 7})
		_ = link.WriteFrame(st, &v2pb.ProcessFrame{Payload: &v2pb.ProcessFrame_Stdout{Stdout: []byte("hello from " + agentID + "\n")}})
		for {
			var f v2pb.ProcessFrame
			if link.ReadFrame(st, &f) != nil {
				return
			}
			if in := f.GetStdin(); len(in) > 0 {
				_ = link.WriteFrame(st, &v2pb.ProcessFrame{Payload: &v2pb.ProcessFrame_Stdout{Stdout: in}})
			}
		}
	}
}

func mintITSession(t *testing.T, db *storage.DB, u *user.User) (id, token string) {
	t.Helper()
	id, _, hash, plaintext, err := optoken.Generate(optoken.UserSessionPrefix)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	if err := db.AuthTokens().CreateSession(context.Background(), &storage.UserSession{
		TokenID: id, SecretHash: hash, UserID: u.ID, CreatedAt: now,
		ExpiresAt: now.Add(SessionHardTTL), IdleExpiresAt: now.Add(SessionIdleWindow),
	}); err != nil {
		t.Fatal(err)
	}
	return id, plaintext
}

func itGet(t *testing.T, url, token string) (int, []byte) {
	t.Helper()
	req, _ := http.NewRequest(http.MethodGet, url, nil)
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, body
}

func itEventually(t *testing.T, within time.Duration, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(within)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("not within %s: %s", within, what)
		}
		time.Sleep(25 * time.Millisecond)
	}
}

func wsURL(srv *httptest.Server, path string) string {
	return strings.Replace(srv.URL, "http://", "ws://", 1) + path
}

func TestMultiReplicaCluster(t *testing.T) {
	gin.SetMode(gin.TestMode)
	_ = objstoretest.S3(t) // skip (or fail when required) before starting anything without S3
	c := &itCluster{t: t, pgURL: pgtest.NewDatabase(t, ""), secret: []byte("integration-test-replica-secret-0123456789")}

	a := c.start("a")
	b := c.start("b")
	cr := c.start("c")

	ctx := context.Background()
	admin := seedUserForAPITest(t, a.db, "cluster-admin", user.RoleAdmin)
	proj := seedProjectForAPITest(t, a.db, "cluster", admin)
	tokenID, token := mintITSession(t, a.db, admin)
	const agentID = "agent-on-a"
	if _, err := a.db.Hosts().Upsert(ctx, &storage.HostIdentity{
		ProjectID: proj.ID, MachineID: "m-" + agentID, Fingerprint: "fp-" + agentID,
		Hostname: "host-" + agentID, OS: "linux", SeenAt: time.Now().UTC(), AgentID: agentID,
	}); err != nil {
		t.Fatal(err)
	}
	itAgent(t, a, agentID)
	prefix := "/api/v1/projects/" + proj.ID + "/agents/" + agentID

	// 1. An agent connected to a is reachable through b (RPC).
	itEventually(t, 5*time.Second, "b sees the agent held by a", func() bool {
		_, ok := b.links.Get(agentID)
		return ok
	})
	status, body := itGet(t, b.srv.URL+prefix+"/fs/list?path=/tmp", token)
	if status != http.StatusOK || !strings.Contains(string(body), "on-"+agentID) {
		t.Fatalf("RPC through b: %d %s", status, body)
	}

	// What a person changes about hosts that carry others is known on b at once.
	changed := b.db.Relay().Changed()
	if err := a.db.Relay().SetEnabled(ctx, proj.ID, true); err != nil {
		t.Fatal(err)
	}
	select {
	case <-changed:
	case <-time.After(5 * time.Second):
		t.Error("b did not hear of the switch")
	}

	// 2. ... and a stream: a terminal opened on c, recorded by c.
	wctx, wcancel := context.WithTimeout(ctx, 10*time.Second)
	defer wcancel()
	term, _, err := websocket.Dial(wctx, wsURL(cr.srv, prefix+"/terminal/ws"), &websocket.DialOptions{
		HTTPHeader: http.Header{"Authorization": []string{"Bearer " + token}},
	})
	if err != nil {
		t.Fatalf("terminal through c: %v", err)
	}
	defer term.CloseNow()
	if err := term.Write(wctx, websocket.MessageBinary, []byte(`1{"columns":80,"rows":24}`)); err != nil {
		t.Fatal(err)
	}
	if err := term.Write(wctx, websocket.MessageBinary, []byte("0ping-through-c")); err != nil {
		t.Fatal(err)
	}
	readTerminalUntil(t, wctx, term, "hello from "+agentID, "ping-through-c")

	// 3. Restarting another replica (b) does not fail the recording c
	// is writing; a recording left by a dead replica is failed.
	var live *storage.TerminalRecording
	itEventually(t, 5*time.Second, "c's recording row", func() bool {
		recs, _, _ := a.db.TerminalRecordings().List(ctx, storage.AllHosts(), storage.RecordingFilter{AgentID: agentID})
		if len(recs) == 1 {
			live = recs[0]
		}
		return live != nil
	})
	seedDeadReplicaRecording(t, c.pgURL, proj.ID, agentID)
	b.stop()
	b = c.start("b")
	if _, err := b.db.TerminalRecordings().MarkAbandonedReclaimable(ctx, "server restarted", time.Now().UTC(), "b", b.node.LiveSince()); err != nil {
		t.Fatal(err)
	}
	if got, _ := b.db.TerminalRecordings().Get(ctx, live.ID); got.Status != storage.RecordingStatusRecording {
		t.Fatalf("c's live recording became %q after b restarted", got.Status)
	}
	if got, _ := b.db.TerminalRecordings().Get(ctx, "rec-dead"); got.Status == storage.RecordingStatusRecording {
		t.Fatal("the dead replica's recording was not failed")
	}
	if err := term.Write(wctx, websocket.MessageBinary, []byte("0still-alive")); err != nil {
		t.Fatal(err)
	}
	readTerminalUntil(t, wctx, term, "still-alive")
	_ = term.Close(websocket.StatusNormalClosure, "")

	// 4. A project event published on a reaches a browser on b; a
	// ticket minted on a opens the socket on b.
	itEventually(t, 5*time.Second, "restarted b sees the agent again", func() bool {
		_, ok := b.links.Get(agentID)
		return ok
	})
	ticket := wsTicketFor(t, a.auth, &Principal{Kind: PrincipalUser, UserID: admin.ID, Username: admin.Username, Role: admin.Role, TokenID: tokenID})
	nc, _, err := websocket.Dial(wctx, wsURL(b.srv, "/notify?ticket="+ticket), nil)
	if err != nil {
		t.Fatalf("notify on b with a's ticket: %v", err)
	}
	defer nc.CloseNow()
	n := &notifyClient{t: t, name: "browser-on-b", c: nc}
	time.Sleep(200 * time.Millisecond) // the socket registers with the hub
	a.notify.Publish(ProjectScope(proj.ID), EventTypeFileTransferUpdated, map[string]any{"project_id": proj.ID, "id": "tr-1"})
	n.want(EventTypeFileTransferUpdated, proj.ID)

	// 5. Revoking the token on a rejects it on b at once, although b
	// has it cached, and closes b's socket for it.
	if status, _ := itGet(t, b.srv.URL+prefix+"/fs/list?path=/", token); status != http.StatusOK {
		t.Fatalf("token not accepted on b before revocation: %d", status)
	}
	if err := a.db.AuthTokens().Revoke(ctx, tokenID, admin.ID, "test", time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	a.verifier.Invalidate(tokenID)
	itEventually(t, 2*time.Second, "b rejects the token revoked on a", func() bool {
		status, _ := itGet(t, b.srv.URL+prefix+"/fs/list?path=/", token)
		return status == http.StatusUnauthorized
	})
	n.wantClosed()

	// 6. Killing the leader moves the singleton work to another
	// replica within the lease time.
	replicas := map[string]*itReplica{"a": a, "b": b, "c": cr}
	itEventually(t, 5*time.Second, "a leader", func() bool { return c.leader() != "" })
	old := c.leader()
	killedAt := time.Now()
	replicas[old].kill()
	itEventually(t, itLeaseTTL+2*time.Second, "another leader", func() bool {
		l := c.leader()
		return l != "" && l != old
	})
	t.Logf("leader %s killed; %s took over after %s", old, c.leader(), time.Since(killedAt).Round(time.Millisecond))
	// The killed leader's own tasks stopped too (it lost its database).
	if v, _ := c.leaders.Load(old); v.(bool) {
		itEventually(t, itLeaseTTL+time.Second, "the killed leader to stop its tasks", func() bool {
			v, _ := c.leaders.Load(old)
			return !v.(bool)
		})
	}
	// The new leader's janitor drops the dead replica's presence rows.
	survivor := replicas[c.leader()]
	itEventually(t, 5*time.Second, "the dead replica's presence rows swept", func() bool {
		rows, err := survivor.db.AgentPresence().LiveRemote(ctx, time.Time{}, "")
		if err != nil {
			return false
		}
		for _, p := range rows {
			if p.ReplicaID == old {
				return false
			}
		}
		return true
	})
}

func readTerminalUntil(t *testing.T, ctx context.Context, c *websocket.Conn, wants ...string) {
	t.Helper()
	var got string
	for {
		done := true
		for _, w := range wants {
			if !strings.Contains(got, w) {
				done = false
			}
		}
		if done {
			return
		}
		typ, data, err := c.Read(ctx)
		if err != nil {
			t.Fatalf("terminal read: %v (got %q, want %q)", err, got, wants)
		}
		if typ == websocket.MessageBinary && len(data) > 0 && data[0] == '0' {
			got += string(data[1:])
		}
	}
}

// seedDeadReplicaRecording leaves a "recording" row owned by a replica
// whose heartbeat stopped long ago.
func seedDeadReplicaRecording(t *testing.T, pgURL, projectID, agentID string) {
	t.Helper()
	db, err := storage.OpenURL(pgURL)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	ctx := context.Background()
	if err := db.Replicas().Heartbeat(ctx, storage.Replica{ID: "dead", BootID: "x", Addr: "127.0.0.1:1",
		StartedAt: time.Now().Add(-time.Hour), HeartbeatAt: time.Now().Add(-time.Hour)}); err != nil {
		t.Fatal(err)
	}
	db.ReplicaID = "dead"
	if err := db.TerminalRecordings().Create(ctx, &storage.TerminalRecording{
		ID: "rec-dead", ProjectID: projectID, AgentID: agentID, FilePath: "rec-dead.cast",
		Status: storage.RecordingStatusRecording, StartedAt: time.Now().UTC().Add(-time.Hour), Cols: 80, Rows: 24,
	}); err != nil {
		t.Fatal(err)
	}
}
