package bridge

import (
	"context"
	"encoding/json"
	"fmt"
	"runtime"

	"github.com/WangYihang/Platypus/internal/agent/plugin"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// procsPluginIDByOS is the plugin that lists the processes, by runtime.GOOS.
// Its answer is protojson of ProcessListResponse already.
var procsPluginIDByOS = map[string]string{
	"linux":   "com.platypus.sys-procs-linux",
	"darwin":  "com.platypus.sys-procs-darwin",
	"windows": "com.platypus.sys-procs-windows",
}

// procsPluginIDFor picks the OS-specific plugin id; falls back to
// the linux plugin on unknown OSes (the plugin will fail at
// host_fs_read of /proc which is the cleanest "not supported"
// surface).
func procsPluginIDFor(goos string) string {
	if id, ok := procsPluginIDByOS[goos]; ok {
		return id
	}
	return procsPluginIDByOS["linux"]
}

// ProcessList is the plugin-backed replacement for
// agent.HandleProcessList.
func ProcessList(reg *plugin.Registry) func(ctx context.Context, req *v2pb.ProcessListRequest) *v2pb.ProcessListResponse {
	return func(ctx context.Context, req *v2pb.ProcessListRequest) *v2pb.ProcessListResponse {
		payload, err := json.Marshal(processListJSON{
			TopN: req.GetTopN(), SortBy: req.GetSortBy(),
		})
		if err != nil {
			return &v2pb.ProcessListResponse{Error: "bridge: " + err.Error()}
		}
		r := reg.Invoke(ctx, &v2pb.PluginCallRequest{
			PluginId: procsPluginIDFor(runtime.GOOS), Method: "process_list", Payload: payload,
		})
		if r.GetError() != "" {
			return &v2pb.ProcessListResponse{Error: r.GetError()}
		}
		var out v2pb.ProcessListResponse
		if err := protoUnmarshalLenient.Unmarshal(r.GetPayload(), &out); err != nil {
			return &v2pb.ProcessListResponse{
				Error: fmt.Sprintf("bridge: unmarshal protojson: %v", err),
			}
		}
		return &out
	}
}

type processListJSON struct {
	TopN   uint32 `json:"top_n"`
	SortBy string `json:"sort_by"`
}
