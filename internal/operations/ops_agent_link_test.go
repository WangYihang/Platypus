package operations

import (
	"context"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/authz"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// One slow ping (a transfer fills the link) does not move the latency; a
// path that got slower shows once the faster pings are forgotten.
func TestRecentPings(t *testing.T) {
	var p recentPings
	for i, step := range []struct{ rtt, want int64 }{
		{800, 800}, {40, 40}, {900, 40}, {42, 40}, {90, 40}, {90, 40}, {90, 42}, {90, 42}, {90, 90}, {20, 20},
	} {
		if got := p.add(time.Duration(step.rtt) * time.Millisecond); got != step.want {
			t.Errorf("ping %d (%d ms): latency %d; want %d", i, step.rtt, got, step.want)
		}
	}
	if len(p) != latencyPings {
		t.Errorf("%d pings kept; want %d", len(p), latencyPings)
	}
	if got := (&recentPings{}).add(200 * time.Microsecond); got != 0 {
		t.Errorf("under half a millisecond: %d; want 0", got)
	}
}

// The heartbeat measures as soon as the link is up, not a tick later, and
// the host shows the latency for as long as it is online.
func TestHeartbeatStoresLatency(t *testing.T) {
	f := newFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	l := &AgentLink{s: New(Deps{DB: f.db}), agent: authz.Agent{AgentID: f.hostA.AgentID, ProjectID: "A"}}
	sess := fakeAgentSession(t, func(*v2pb.RpcRequest) *v2pb.RpcResponse { return nil })
	done := make(chan struct{})
	go func() { l.heartbeat(ctx, sess, AgentLinkPeer{}, "s1"); close(done) }()

	deadline := time.Now().Add(5 * time.Second)
	for {
		h, err := f.db.Hosts().GetByID(ctx, f.hostA.ID)
		if err != nil {
			t.Fatal(err)
		}
		if h.LatencyMS != nil {
			now := time.Now()
			if v := hostView(h, now); !v.Online || v.LatencyMS == nil {
				t.Errorf("online host: %+v; want a latency", v)
			}
			if v := hostView(h, now.Add(2*HostOnlineWindow)); v.Online || v.LatencyMS != nil {
				t.Errorf("offline host: online %v, latency %v; want neither", v.Online, v.LatencyMS)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("no latency after 5s")
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the heartbeat outlived its link")
	}
}
