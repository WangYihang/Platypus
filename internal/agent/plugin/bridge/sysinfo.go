package bridge

import (
	"context"
	"fmt"

	"github.com/WangYihang/Platypus/internal/agent"
	"github.com/WangYihang/Platypus/internal/agent/plugin"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// sysInfoPluginID owns the SysInfo RPC. Like sys-procs, the plugin
// forwards to a host fn (host_collect_sysinfo) and the response is
// already protojson — no JSON-struct intermediate needed in the
// bridge.
const sysInfoPluginID = "com.platypus.sys-info"

// SysInfo is the plugin-backed replacement for agent.HandleSysInfo.
// SysInfoRequest is currently a single empty message, so the wire
// payload is empty bytes — we still send it through Invoke for
// consistent audit + capability accounting.
func SysInfo(reg *plugin.Registry) func(ctx context.Context, req *v2pb.SysInfoRequest) *v2pb.SysInfoResponse {
	return func(ctx context.Context, _ *v2pb.SysInfoRequest) *v2pb.SysInfoResponse {
		r := reg.Invoke(ctx, &v2pb.PluginCallRequest{
			PluginId: sysInfoPluginID, Method: "sys_info",
		})
		out := &v2pb.SysInfoResponse{}
		if r.GetError() != "" {
			out.Error = r.GetError()
		} else if err := protoUnmarshalLenient.Unmarshal(r.GetPayload(), out); err != nil {
			out = &v2pb.SysInfoResponse{Error: fmt.Sprintf("bridge: unmarshal protojson: %v", err)}
		}
		// What the agent itself is, on every reply, failed ones
		// included, and never taken from the plugin's payload. The
		// server reads agent_support to decide which plugin versions it
		// may push ("sys-info not installed yet" is one of the states
		// that decision has to fix), and the build to know the agent's
		// version after an upgrade.
		out.AgentSupport = plugin.AdvertisementProto()
		agent.StampBuild(out)
		return out
	}
}
