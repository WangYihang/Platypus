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
		// What the agent itself is, also in a failed answer and never from the
		// plugin: the server decides by agent_support which plugins it may
		// push, sys-info included, and sees by the build whether an upgrade
		// worked.
		out.AgentSupport = plugin.AdvertisementProto()
		agent.StampBuild(out)
		return out
	}
}
