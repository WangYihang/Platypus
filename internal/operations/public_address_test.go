package operations

import (
	"context"
	"slices"
	"testing"

	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/settings"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/storage/storagetest"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// The agent hears on each link how to find its address, and what it found is
// kept until it says something else.
func TestPublicAddresses(t *testing.T) {
	core.SetSTUN(core.STUN{On: true, Port: 3478})
	t.Cleanup(func() { core.SetSTUN(core.STUN{}) })
	f := newFixtureOn(t, storagetest.OpenDB(t))
	reg := settings.New(f.db, nil)
	for key, v := range map[string]string{settings.KeyPublicAddressWebsites: `false`, settings.KeyPublicAddressSTUNServers: `["other:3478"]`} {
		if err := reg.Set(t.Context(), key, v, "u-global-admin"); err != nil {
			t.Fatal(err)
		}
	}
	var asked *v2pb.PublicAddressSources
	var answer v2pb.SysInfoResponse
	links := fakeAgents(t, func(_ string, r *v2pb.RpcRequest) *v2pb.RpcResponse {
		asked = r.GetSysInfo().GetPublicAddress()
		return &v2pb.RpcResponse{Payload: &v2pb.RpcResponse_SysInfo{SysInfo: &answer}}
	}, f.hostA.AgentID)
	l := &AgentLink{s: New(Deps{DB: f.db, Links: links, Settings: reg}), seen: "198.51.100.7", agent: authz.Agent{AgentID: f.hostA.AgentID, ProjectID: "A"}}
	stored := func() []storage.PublicAddress {
		t.Helper()
		l.refreshHost(context.Background())
		h, err := f.db.Hosts().GetByAgentID(t.Context(), f.hostA.AgentID)
		if err != nil {
			t.Fatal(err)
		}
		return h.PublicAddresses
	}

	answer.PublicIpv4 = "198.51.100.7"
	answer.PublicAddresses = []*v2pb.PublicAddress{
		{Ip: "198.51.100.7", Source: "link"}, {Ip: "203.0.113.9", Source: "stun", By: "other:3478"},
		{Ip: "nonsense", Source: "stun"}, {Ip: "203.0.113.10", Source: "dream"},
	}
	want := []storage.PublicAddress{{IP: "198.51.100.7", Source: "link"}, {IP: "203.0.113.9", Source: "stun", By: "other:3478"}}
	if got := stored(); !slices.Equal(got, want) {
		t.Errorf("stored %v; want %v", got, want)
	}
	if asked.GetSeen() != "198.51.100.7" || !asked.GetStun() || asked.GetStunPort() != 3478 || !asked.GetNoWebsites() || !slices.Equal(asked.GetStunServers(), []string{"other:3478"}) {
		t.Errorf("the agent was told %v", asked)
	}
	answer.PublicIpv4, answer.PublicAddresses = "", nil
	if got := stored(); !slices.Equal(got, want) {
		t.Errorf("after an answer without any: %v; want %v", got, want)
	}
	answer.PublicIpv4 = "203.0.113.11" // an old agent
	if got := stored(); got != nil {
		t.Errorf("an old agent's address comes with %v", got)
	}
}
