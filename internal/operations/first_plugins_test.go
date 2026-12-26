package operations

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// A host without the plugins that people wait for gets these in a turn of
// their own, whatever its system tells of itself. One that has them does not.
func TestNewHostsGetWhatPeopleWaitForFirst(t *testing.T) {
	f := newFixture(t)
	const agentID, last = "agent-first", "com.platypus.sys-files-write"
	host := f.enrollAs(t, agentID, "m-known", storage.HostApprovalApproved)
	links := fakeAgents(t, func(string, *v2pb.RpcRequest) *v2pb.RpcResponse {
		return &v2pb.RpcResponse{Payload: &v2pb.RpcResponse_SysInfo{SysInfo: &v2pb.SysInfoResponse{Hostname: "first", MachineId: "m-known"}}}
	}, agentID)
	var later []bool
	l := &AgentLink{agent: authz.Agent{AgentID: agentID, ProjectID: "A"}, s: New(Deps{DB: f.db, Links: links, AgentLinks: AgentLinkDeps{
		SystemPlugins: func(ctx context.Context, _ *core.AgentStreams, _ *storage.Host) {
			if ForLater(ctx, last) || ForLater(ctx, "com.platypus.sys-process") {
				t.Error("what people wait for is left for later")
			}
			later = append(later, ForLater(ctx, "com.platypus.sys-info"))
		},
	}})}
	sess, _ := links.Get(agentID)
	// Even while others take every turn for the rest.
	for range maxInstalling {
		l.s.pluginTurns.most <- struct{}{}
	}
	busy, stop := context.WithTimeout(t.Context(), 300*time.Millisecond)
	defer stop()
	l.afterConnect(busy, sess)
	if !slices.Equal(later, []bool{true}) {
		t.Errorf("with a full line for the rest: %v, want the first round alone", later)
	}
	for range maxInstalling {
		<-l.s.pluginTurns.most
	}
	later = nil
	l.afterConnect(t.Context(), sess)
	if !slices.Equal(later, []bool{true, false}) {
		t.Errorf("a new host: the rest is left for later in %v, want first yes, then no", later)
	}
	if err := f.db.HostPlugins().RecordReported(t.Context(), host.ID, storage.ReportedPlugin{PluginID: last, Version: "1.0.0", Enabled: true}, time.Now()); err != nil {
		t.Fatal(err)
	}
	later = nil
	l.afterConnect(t.Context(), sess)
	if !slices.Equal(later, []bool{false}) {
		t.Errorf("a known host: %v, want one round", later)
	}
}
