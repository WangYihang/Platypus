package cluster

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"reflect"
	"sort"
	"sync"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/link"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// roamingAgent is an agent on from whose link, once closed by the
// server, is unregistered there (as the link handler does) and comes
// back on to after delay, as an agent reconnecting through the load
// balancer does.
func roamingAgent(t *testing.T, from, to *core.AgentLinkService, agentID string, delay time.Duration) {
	t.Helper()
	a, b := net.Pipe()
	srvCh := make(chan *link.Session, 1)
	go func() { s, _ := link.NewServerSession(a); srvCh <- s }()
	cli, err := link.NewClientSession(b)
	if err != nil {
		t.Fatal(err)
	}
	srv := <-srvCh
	t.Cleanup(func() { _ = srv.Close(); _ = cli.Close() })
	go func() {
		for {
			hdr, st, err := cli.Accept()
			if err != nil {
				from.Unregister(agentID, srv)
				time.Sleep(delay)
				fakeAgent(t, to, agentID)
				return
			}
			go func() {
				_, _ = st.Write([]byte(hdr.GetCorrelationId() + ":"))
				_, _ = io.Copy(st, st)
				_ = st.Close()
			}()
		}
	}()
	from.Register(agentID, srv)
}

// A draining replica hands an agent over: a stream opened through
// another replica while the agent is in transit waits for it to land
// instead of failing, and one already open finishes first.
func TestStreamsFollowAMovingAgent(t *testing.T) {
	db := openDB(t)
	a := startReplica(t, db, "a", nil)
	b := startReplica(t, db, "b", nil)
	roamingAgent(t, a.links, b.links, "agent-1", 300*time.Millisecond)

	sess, ok := b.links.Get("agent-1")
	if !ok || !sess.Remote() {
		t.Fatal("b does not see agent-1 on a")
	}
	inflight, err := sess.OpenContext(t.Context(), v2pb.StreamType_STREAM_TYPE_RPC, nil, "before")
	if err != nil {
		t.Fatal(err)
	}

	handed := make(chan struct{})
	go func() {
		defer close(handed)
		a.links.Handover(t.Context(), core.HandoverOptions{
			IdleBy: time.Now().Add(5 * time.Second),
			Moving: func(ids []string) {
				a.node.AnnounceMoving(ids, 10*time.Second)
				raw, _ := json.Marshal(agentsMoving{ReplicaID: "a", AgentIDs: ids, Until: time.Now().Add(10 * time.Second)})
				b.node.onAgentsMoving(raw) // the bus delivery
			},
		})
	}()
	time.Sleep(400 * time.Millisecond) // past the announcement lead: the link refuses new streams now

	// Opened while agent-1 is still on a (moving): served where it lands.
	opened := make(chan error, 1)
	var during io.ReadWriteCloser
	go func() {
		s, _ := b.links.Get("agent-1")
		var err error
		during, err = s.OpenContext(context.Background(), v2pb.StreamType_STREAM_TYPE_RPC, nil, "during")
		opened <- err
	}()

	// The in-flight stream still works, then closes; the link follows.
	if _, err := inflight.Write([]byte("1")); err != nil {
		t.Fatal(err)
	}
	expect(t, inflight, "before:1")
	_ = inflight.Close()

	select {
	case err := <-opened:
		if err != nil {
			t.Fatalf("stream opened during the move: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("stream open during the move did not complete")
	}
	if _, err := during.Write([]byte("2")); err != nil {
		t.Fatal(err)
	}
	expect(t, during, "during:2")
	_ = during.Close()
	<-handed
	if _, _, ok := b.links.GetLocal("agent-1"); !ok {
		t.Fatal("agent-1 did not land on b")
	}
	if b.links.Moving("agent-1") {
		t.Fatal("agent-1 still moving after it landed")
	}
}

func expect(t *testing.T, r io.Reader, want string) {
	t.Helper()
	buf := make([]byte, len(want))
	if _, err := io.ReadFull(r, buf); err != nil || string(buf) != want {
		t.Fatalf("read %q %v; want %q", buf, err, want)
	}
}

// capturingBus records what is published.
type capturingBus struct {
	LocalBus
	mu  sync.Mutex
	got []agentsMoving
}

func (b *capturingBus) Publish(topic string, data any) {
	if topic != TopicAgentsMoving {
		return
	}
	b.mu.Lock()
	b.got = append(b.got, data.(agentsMoving))
	b.mu.Unlock()
}

// A replica that starts while agents are in transit asks the others;
// they answer with the moves they know, grouped by the replica left,
// so the newcomer waits for those agents too.
func TestMovingQueryAnswersKnownMoves(t *testing.T) {
	bus := &capturingBus{}
	n, err := New(openDB(t), core.NewAgentLinkService(), bus, Config{
		ReplicaID: "b", Listen: "127.0.0.1:0", Advertise: "127.0.0.1:0", Secret: []byte("0123456789abcdef0123456789abcdef-secret"),
	})
	if err != nil {
		t.Fatal(err)
	}
	// Longer than it takes to open the second database below, which is 5 s
	// with the race detector.
	until := time.Now().UTC().Add(time.Hour)
	n.noteMoving(agentsMoving{ReplicaID: "a", AgentIDs: []string{"x", "y"}, Until: until})
	n.noteMoving(agentsMoving{ReplicaID: "c", AgentIDs: []string{"z"}, Until: until})
	n.noteMoving(agentsMoving{ReplicaID: "d", AgentIDs: []string{"gone"}, Until: time.Now().Add(-time.Second)})
	n.landed("y")

	n.onMovingQuery(nil)
	got := map[string][]string{}
	for _, ev := range bus.got {
		ids := append([]string(nil), ev.AgentIDs...)
		sort.Strings(ids)
		got[ev.ReplicaID] = append(got[ev.ReplicaID], ids...)
		if !ev.Until.Equal(until) {
			t.Errorf("%s: until %v, want %v", ev.ReplicaID, ev.Until, until)
		}
	}
	want := map[string][]string{"a": {"x"}, "c": {"z"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("answered %v, want %v", got, want)
	}

	// The newcomer takes the answer like any announcement.
	fresh, _ := New(openDB(t), core.NewAgentLinkService(), LocalBus{}, Config{
		ReplicaID: "e", Listen: "127.0.0.1:0", Advertise: "127.0.0.1:0", Secret: []byte("0123456789abcdef0123456789abcdef-secret"),
	})
	raw, _ := json.Marshal(bus.got[0])
	fresh.onAgentsMoving(raw)
	if !fresh.MovingAgent(bus.got[0].AgentIDs[0]) {
		t.Fatal("the newcomer does not wait for the agent in transit")
	}
}
