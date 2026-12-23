package bridge

import (
	"context"

	"github.com/WangYihang/Platypus/internal/agent/plugin"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// Stat is the plugin-backed replacement for agent.HandleStat.
// Lives in the same com.platypus.sys-files-read bundle as ListDir
// (and read / scan / archive — every fs.read-class capability shares
// one .wasm + one operator-grant boundary).
//
// Wire shape: StatRequest{path} → StatResponse{entry|error}, same
// JSON↔proto bridge pattern as ListDir.
func Stat(reg *plugin.Registry) func(ctx context.Context, req *v2pb.StatRequest) *v2pb.StatResponse {
	return func(ctx context.Context, req *v2pb.StatRequest) *v2pb.StatResponse {
		var jsonResp statJSONResponse
		pluginErr, err := invokeJSON(ctx, reg, listDirPluginID, "stat",
			statJSONRequest{Path: req.GetPath()}, &jsonResp)
		if err != nil {
			return &v2pb.StatResponse{Error: "bridge: " + err.Error()}
		}
		if pluginErr != "" {
			return &v2pb.StatResponse{Error: pluginErr}
		}
		out := &v2pb.StatResponse{Error: jsonResp.Error}
		if jsonResp.Entry != nil {
			out.Entry = jsonResp.Entry.proto()
			out.LinkTo = reg.LinkTo(req.GetPath())
		}
		return out
	}
}

type statJSONRequest struct {
	Path string `json:"path"`
}

type statJSONResponse struct {
	Entry *listDirJSONEntry `json:"entry,omitempty"`
	Error string            `json:"error,omitempty"`
}
