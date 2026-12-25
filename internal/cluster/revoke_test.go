package cluster

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/core"
)

// memBus delivers each event to every other attached node's
// subscribers, like the PostgreSQL bus does across replicas.
type memBus struct {
	mu    sync.Mutex
	nodes []*memBusNode
}

type memBusNode struct {
	bus  *memBus
	subs map[string][]func(json.RawMessage)
}

func (b *memBus) attach() *memBusNode {
	n := &memBusNode{bus: b, subs: map[string][]func(json.RawMessage){}}
	b.mu.Lock()
	b.nodes = append(b.nodes, n)
	b.mu.Unlock()
	return n
}

func (n *memBusNode) Publish(topic string, data any) {
	raw, _ := json.Marshal(data)
	n.bus.mu.Lock()
	nodes := append([]*memBusNode(nil), n.bus.nodes...)
	n.bus.mu.Unlock()
	for _, o := range nodes {
		if o == n {
			continue
		}
		for _, fn := range o.subs[topic] {
			fn(raw)
		}
	}
}

func (n *memBusNode) Subscribe(topic string, fn func(json.RawMessage)) {
	n.subs[topic] = append(n.subs[topic], fn)
}

func (n *memBusNode) OnResync(func()) {}

// revokeReplica is a node that only takes part in the bus.
func revokeReplica(t *testing.T, bus *memBus, id string) (*Node, *core.AgentLinkService) {
	links := core.NewAgentLinkService()
	n := &Node{db: openDB(t), links: links, bus: bus.attach(), logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
		moving: map[string]moveEntry{}}
	n.cfg.ReplicaID = id
	n.bus.Subscribe(TopicAgentRevoked, n.onAgentRevoked)
	n.bus.Subscribe(TopicAgentRegistered, n.onAgentRegistered)
	n.bus.Subscribe(TopicAgentDisplaced, n.onAgentDisplaced)
	links.SetCluster(n, nil)
	return n, links
}

// A revocation on one replica closes the link another replica holds.
func TestRevocationReachesOtherReplicas(t *testing.T) {
	bus := &memBus{}
	_, aLinks := revokeReplica(t, bus, "a")
	_, bLinks := revokeReplica(t, bus, "b")
	sess := fakeAgent(t, aLinks, "agent-1")
	other := fakeAgent(t, aLinks, "agent-2")

	bLinks.RevokeAgent("agent-1")
	if _, err := sess.OpenRaw(context.Background()); err == nil {
		t.Fatal("agent-1's link on replica a is still open")
	}
	if _, err := other.OpenRaw(context.Background()); err != nil {
		t.Fatalf("agent-2's link was closed too: %v", err)
	}
}

// A certificate revocation closes only the links that proved that
// certificate, on every replica.
func TestCertRevocationReachesOtherReplicas(t *testing.T) {
	bus := &memBus{}
	_, aLinks := revokeReplica(t, bus, "a")
	_, bLinks := revokeReplica(t, bus, "b")
	sess := fakeAgent(t, aLinks, "agent-1")
	untrack := aLinks.Track(core.LinkCredential{AgentID: "agent-1", ProjectID: "p", Serial: 7}, sess)
	defer untrack()

	bLinks.RevokeCert("p", 8, "agent-1")
	if _, err := sess.OpenRaw(context.Background()); err != nil {
		t.Fatalf("revoking serial 8 closed the link that proved serial 7: %v", err)
	}
	bLinks.RevokeCert("p", 7, "agent-1")
	if _, err := sess.OpenRaw(context.Background()); err == nil {
		t.Fatal("revoking serial 7 left its link open")
	}
}

// Two agents with one identity on different replicas: the link one of
// them displaces is known as such everywhere, also on a replica that only
// forwarded a terminal to it.
func TestDisplacedLinkIsKnownOnEveryReplica(t *testing.T) {
	bus := &memBus{}
	_, aLinks := revokeReplica(t, bus, "a")
	_, bLinks := revokeReplica(t, bus, "b")
	_, cLinks := revokeReplica(t, bus, "c")
	all := map[string]*core.AgentLinkService{"a": aLinks, "b": bLinks, "c": cLinks}
	for i := range 4 {
		from, to := aLinks, bLinks
		if i%2 == 1 {
			from, to = to, from
		}
		old := fakeAgent(t, from, "agent-1")
		time.Sleep(2 * time.Millisecond) // the newer link has a later time
		fakeAgent(t, to, "agent-1")
		if _, err := old.OpenRaw(context.Background()); err == nil {
			t.Fatalf("round %d: the older link is still open", i)
		}
		for name, links := range all {
			if !links.WasDisplaced("agent-1", old.LinkSessionID()) {
				t.Errorf("round %d: replica %s does not know why the link ended", i, name)
			}
		}
		from.Unregister("agent-1", old)
	}
	for name, links := range all {
		if !links.DuplicateAgent("agent-1") {
			t.Errorf("replica %s does not know of the two agents", name)
		}
	}
}
