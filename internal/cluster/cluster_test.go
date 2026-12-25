package cluster

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// fakeAgent registers an agent link on svc whose agent side echoes
// every stream back after its StreamHeader.
func fakeAgent(t *testing.T, svc *core.AgentLinkService, agentID string) *link.Session {
	t.Helper()
	a, b := net.Pipe()
	srv, err := link.NewServerSession(a)
	if err != nil {
		t.Fatal(err)
	}
	cli, err := link.NewClientSession(b)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Close(); _ = cli.Close() })
	go func() {
		for {
			hdr, st, err := cli.Accept()
			if err != nil {
				return
			}
			go func() {
				_, _ = st.Write([]byte(hdr.GetCorrelationId() + ":"))
				_, _ = io.Copy(st, st)
				_ = st.Close()
			}()
		}
	}()
	svc.Register(agentID, srv)
	return srv
}

type testReplica struct {
	node  *Node
	links *core.AgentLinkService
}

func startReplica(t *testing.T, db *storage.DB, id string, handler http.Handler) *testReplica {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()
	links := core.NewAgentLinkService()
	n, err := New(db, links, LocalBus{}, Config{
		ReplicaID: id, Listen: addr, Advertise: addr, Secret: []byte("0123456789abcdef0123456789abcdef-secret"),
		Heartbeat: 200 * time.Millisecond, LeaseTTL: 900 * time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	if handler != nil {
		n.SetHTTPHandler(handler)
	}
	ctx, cancel := context.WithCancel(context.Background())
	if err := n.Start(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cancel(); n.Close(context.Background()) })
	return &testReplica{node: n, links: links}
}

func openDB(t *testing.T) *storage.DB {
	t.Helper()
	db, err := storage.Open(filepath.Join(t.TempDir(), "c.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func TestForwardedAgentStream(t *testing.T) {
	db := openDB(t)
	a := startReplica(t, db, "a", nil)
	b := startReplica(t, db, "b", nil)
	fakeAgent(t, a.links, "agent-1").SetPreparing(true)

	sess, lsid, ok := b.links.GetWithSessionID("agent-1")
	if !ok || !sess.Remote() || lsid == "" {
		t.Fatalf("b does not see agent-1 on a: ok=%v remote=%v lsid=%q", ok, ok && sess.Remote(), lsid)
	}
	if ids := b.links.IDs(); len(ids) != 1 || ids[0] != "agent-1" {
		t.Fatalf("b IDs = %v", ids)
	}
	st, err := sess.OpenContext(context.Background(), v2pb.StreamType_STREAM_TYPE_RPC, nil, "corr")
	if err != nil {
		t.Fatal(err)
	}
	if !sess.Preparing() {
		t.Error("b does not know that the plugins of the agent are still being installed")
	}
	if _, err := st.Write([]byte("hello")); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, len("corr:hello"))
	if _, err := io.ReadFull(st, buf); err != nil || string(buf) != "corr:hello" {
		t.Fatalf("echo = %q, %v", buf, err)
	}
	_ = st.Close()

	// The agent moves to b: a's presence is gone, b serves it locally.
	a.links.CloseIfConnectedBefore("agent-1", time.Now().Add(time.Second), core.LinkPeer{})
	a.links.Unregister("agent-1", mustLocal(t, a.links, "agent-1"))
	b.node.invalidateRemote()
	if _, ok := b.links.Get("agent-1"); ok {
		t.Fatal("agent still resolvable after it left a")
	}
}

func mustLocal(t *testing.T, svc *core.AgentLinkService, id string) *link.Session {
	t.Helper()
	s, _, ok := svc.GetLocal(id)
	if !ok {
		t.Fatalf("%s not local", id)
	}
	return s
}

func TestWrongSecretRefused(t *testing.T) {
	db := openDB(t)
	a := startReplica(t, db, "a", nil)
	links := core.NewAgentLinkService()
	bad, err := New(db, links, LocalBus{}, Config{
		ReplicaID: "evil", Listen: "127.0.0.1:0", Advertise: "x:1", Secret: []byte("not-the-secret-at-all-0123456789abcdef"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := bad.Ping(context.Background(), a.node.ListenAddr()); err == nil {
		t.Fatal("replica with a wrong secret was accepted")
	}
	if err := a.node.Ping(context.Background(), a.node.ListenAddr()); err != nil {
		t.Fatalf("ping self: %v", err)
	}
}

func TestForwardHTTP(t *testing.T) {
	db := openDB(t)
	a := startReplica(t, db, "a", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !IsForwarded(r.Context()) {
			t.Error("request not marked forwarded")
		}
		_, _ = w.Write([]byte("from a " + r.URL.Path))
	}))
	b := startReplica(t, db, "b", nil)
	fakeAgent(t, a.links, "agent-1")
	addr, ok := b.node.OwnerOf("agent-1")
	if !ok {
		t.Fatal("owner not found")
	}
	rec := httptest.NewRecorder()
	b.node.ForwardHTTP(rec, httptest.NewRequest(http.MethodGet, "/x/y", nil), addr)
	if rec.Code != 200 || rec.Body.String() != "from a /x/y" {
		t.Fatalf("forwarded = %d %q", rec.Code, rec.Body.String())
	}
}

// A guest of a shared terminal may be on another replica than the terminal.
func TestForwardWebSocket(t *testing.T) {
	db := openDB(t)
	a := startReplica(t, db, "a", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ws, err := websocket.Accept(w, r, &websocket.AcceptOptions{Subprotocols: []string{"terminal"}})
		if err != nil {
			t.Error(err)
			return
		}
		kind, msg, err := ws.Read(r.Context())
		if err != nil {
			t.Error(err)
			return
		}
		_ = ws.Write(r.Context(), kind, append([]byte(r.Header.Get("Authorization")+" "), msg...))
		_ = ws.Close(4001, "ended")
	}))
	b := startReplica(t, db, "b", nil)
	front := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b.node.ForwardHTTP(w, r, a.node.ListenAddr())
	}))
	t.Cleanup(front.Close)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	ws, _, err := websocket.Dial(ctx, front.URL, &websocket.DialOptions{
		Subprotocols: []string{"terminal"}, HTTPHeader: http.Header{"Authorization": {"Bearer x"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ws.CloseNow() }()
	if ws.Subprotocol() != "terminal" {
		t.Errorf("subprotocol = %q", ws.Subprotocol())
	}
	if err := ws.Write(ctx, websocket.MessageBinary, []byte{0, 'l', 's'}); err != nil {
		t.Fatal(err)
	}
	kind, msg, err := ws.Read(ctx)
	if err != nil || kind != websocket.MessageBinary || string(msg) != "Bearer x \x00ls" {
		t.Fatalf("read = %v %q, %v", kind, msg, err)
	}
	_, _, err = ws.Read(ctx)
	var end websocket.CloseError
	if !errors.As(err, &end) || end.Code != 4001 || end.Reason != "ended" {
		t.Fatalf("close = %v", err)
	}
}

func TestLeaderFailover(t *testing.T) {
	db := openDB(t)
	running := make(chan string, 16)
	mk := func(id string) (*Elector, context.CancelFunc) {
		e := NewElector(db, LeaderLease, id, 600*time.Millisecond, nil)
		e.Add("work", func(ctx context.Context) {
			running <- id
			<-ctx.Done()
		})
		ctx, cancel := context.WithCancel(context.Background())
		go e.Run(ctx)
		return e, cancel
	}
	ea, stopA := mk("a")
	first := <-running
	if first != "a" || !ea.IsLeader() {
		t.Fatalf("first leader %s", first)
	}
	eb, stopB := mk("b")
	defer stopB()
	select {
	case id := <-running:
		t.Fatalf("%s runs while a leads", id)
	case <-time.After(700 * time.Millisecond):
	}
	stopA() // releases the lease on the way out
	select {
	case id := <-running:
		if id != "b" {
			t.Fatalf("took over: %s", id)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("b never took over")
	}
	if !eb.IsLeader() {
		t.Fatal("b not leader")
	}
}

func TestNegotiate(t *testing.T) {
	if v, err := negotiate(hello{Min: 1, Max: 9}); err != nil || v != ProtoVersion {
		t.Fatalf("newer peer: %d %v", v, err)
	}
	if _, err := negotiate(hello{Min: ProtoVersion + 1, Max: ProtoVersion + 2}); err == nil {
		t.Fatal("no overlap accepted")
	}
}
