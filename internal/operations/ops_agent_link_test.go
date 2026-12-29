package operations

import (
	"context"
	"net"
	"sync/atomic"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/drain"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// One slow ping (a plugin is installed) does not move the latency; a path that
// got slower or faster shows with the second ping.
func TestRecentPings(t *testing.T) {
	var p recentPings
	for i, step := range []struct{ rtt, want int64 }{
		{800, 800}, {40, 40}, {900, 800}, {42, 42}, {40, 42},
		{400, 42}, {410, 400}, {405, 405}, // slower
		{20, 405}, {21, 21}, {20, 20}, // faster
		{300, 21}, {20, 20}, {22, 22}, // a single slow one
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
	go func() { l.heartbeat(ctx, sess, AgentLinkPeer{}, &liveSession{id: "s1"}); close(done) }()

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

// The host says so while two agents compete for its link.
func TestGetHostShowsDuplicateAgent(t *testing.T) {
	f := newFixture(t)
	links := core.NewAgentLinkService()
	svc := New(Deps{DB: f.db, Links: links})
	want := func(dup bool) {
		t.Helper()
		v, err := svc.GetHost.Do(context.Background(), f.callers["viewer"],
			&GetHostRequest{Project: "A", HostID: f.hostA.ID})
		if err != nil || v.DuplicateAgent != dup {
			t.Fatalf("duplicate_agent = %+v, %v; want %v", v, err, dup)
		}
	}
	want(false)
	for _, id := range []string{"1", "2", "3", "4"} {
		links.NoteDisplaced(core.LinkDisplaced{AgentID: f.hostA.AgentID, LinkSessionID: id, Young: true})
	}
	want(true)
}

// A new Linux host learns its machine id from a plugin that is installed
// after it connected. A clone, whose id another host has, keeps its own
// approved row, without a conflict.
func TestAfterConnectAsksForMachineIDAgain(t *testing.T) {
	for _, tc := range []struct{ name, reported, want string }{
		{"new host", "m-new", "m-new"},
		{"clone", "m-original", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			ctx := context.Background()
			original := f.enrollAs(t, "agent-original", "m-original", storage.HostApprovalApproved)
			before := f.enrollAs(t, "agent-new", "", storage.HostApprovalApproved)
			var installed atomic.Bool
			links := fakeAgents(t, func(string, *v2pb.RpcRequest) *v2pb.RpcResponse {
				s := &v2pb.SysInfoResponse{Hostname: "newcomer"}
				if installed.Load() {
					s.MachineId = tc.reported
				}
				return &v2pb.RpcResponse{Payload: &v2pb.RpcResponse_SysInfo{SysInfo: s}}
			}, "agent-new")
			l := &AgentLink{agent: authz.Agent{AgentID: "agent-new", ProjectID: "A"}, s: New(Deps{DB: f.db, Links: links, AgentLinks: AgentLinkDeps{
				SystemPlugins: func(context.Context, *core.AgentStreams, *storage.Host) { installed.Store(true) },
			}})}
			sess, _ := links.Get("agent-new")
			l.afterConnect(ctx, sess)
			// The page of a clone offers to replace the original (#624).
			conflict := ""
			if tc.want == "" {
				conflict = original.ID
			}

			h, err := f.db.Hosts().GetByAgentID(ctx, "agent-new")
			if err != nil {
				t.Fatal(err)
			}
			if h.ID != before.ID || h.MachineID != tc.want || h.ConflictHostID != conflict || h.ApprovalStatus != storage.HostApprovalApproved {
				t.Fatalf("host = %s, machine id %q, conflict %q, %s", h.ID, h.MachineID, h.ConflictHostID, h.ApprovalStatus)
			}
		})
	}
}

// The drain waits for what a link started: the database may be closed after it.
func TestTheDrainWaitsForTheWorkOfALink(t *testing.T) {
	f, dr := newFixture(t), drain.New()
	begun, release := make(chan struct{}), make(chan struct{})
	var ended atomic.Bool
	links := newLinks()
	l := &AgentLink{agent: authz.Agent{AgentID: f.hostA.AgentID, ProjectID: "A"}, s: New(Deps{DB: f.db, Links: links, AgentLinks: AgentLinkDeps{
		SystemPlugins: func(context.Context, *core.AgentStreams, *storage.Host) {
			close(begun)
			<-release
			ended.Store(true)
		},
	}})}
	client, server := net.Pipe()
	go l.Serve(drain.WithState(context.Background(), dr), server, AgentLinkPeer{Start: time.Now()})
	agent, err := link.NewClientSession(client)
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		for {
			_, st, err := agent.Accept()
			if err != nil {
				return
			}
			_ = st.Close()
		}
	}()
	<-begun
	sess, _ := links.Get(f.hostA.AgentID)
	if !sess.Preparing() {
		t.Error("while its plugins are installed, calls do not wait for them")
	}
	dr.Shutdown(t.Context(), drain.Plan{Handover: func(context.Context, time.Time) {
		_ = agent.Close()
		time.AfterFunc(50*time.Millisecond, func() { close(release) })
	}})
	if !ended.Load() {
		t.Error("Shutdown did not wait")
	}
	if !sess.Preparing() {
		t.Error("what is not installed yet reads as missing for good")
	}
}

// The Linux plugin sends no boot time, only how long the host runs.
func TestBootTime(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	for _, c := range []struct {
		boot, uptime uint64
		want         int64
	}{{0, 90, 1_799_999_910}, {1_700_000_000, 90, 1_700_000_000}, {0, 0, 0}} {
		if got := bootTime(&v2pb.SysInfoResponse{BootTimeUnix: c.boot, UptimeSeconds: c.uptime}, now); got != c.want {
			t.Errorf("boot %d, uptime %d: %d, want %d", c.boot, c.uptime, got, c.want)
		}
	}
}
