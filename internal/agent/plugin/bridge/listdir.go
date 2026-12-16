package bridge

import (
	"context"
	"strings"

	"golang.org/x/mod/semver"

	"github.com/WangYihang/Platypus/internal/agent/plugin"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// listDirPluginID is the merged sys-files-read plugin: it owns
// list_dir + stat (this file) plus the file_read / file_scan /
// file_archive streams. One id, one wasm, one operator-grant
// boundary for the whole fs.read capability family.
const listDirPluginID = "com.platypus.sys-files-read"

// listDirPagingSince is the first sys-files-read whose list_dir takes
// cursor/limit and returns next_cursor (#403). Older builds ignore the
// paging fields and return one page, which may be cut at the host's
// 10,000-entry maximum with nothing saying so.
const listDirPagingSince = "v1.0.3"

// ErrListDirCannotPage is the ListDirResponse.error the bridge returns
// when a request carries a cursor but the installed sys-files-read
// cannot page: answering with the first page again would duplicate
// entries the caller already has.
const ErrListDirCannotPage = "list_dir_cannot_page: the installed sys-files-read predates directory paging; upgrade it to continue this listing"

// listDirPluginPages reports whether the loaded sys-files-read honours
// cursor/limit.
func listDirPluginPages(reg *plugin.Registry) bool {
	v, ok := reg.LoadedVersion(listDirPluginID)
	if !ok {
		return false
	}
	if !strings.HasPrefix(v, "v") {
		v = "v" + v
	}
	return semver.IsValid(v) && semver.Compare(v, listDirPagingSince) >= 0
}

// ListDir is the plugin-backed replacement for the agent's
// agent.HandleListDir built-in. Drop-in compatible: same proto
// signature, same dispatch slot in AgentRPCHandlers.ListDir; the body
// just delegates to the sys-files-read plugin instead of doing the
// directory walk in Go.
//
// Paging (#409): cursor and limit are forwarded to the plugin and its
// next_cursor comes back in the response. ListDirResponse.paged says
// whether the plugin could page at all, so the caller can tell "this
// is the whole directory" from "this is one page of unknown size".
//
// On any plugin-level failure (capability denied, plugin not
// installed, malformed wasm, etc.) the response carries the plugin
// error in ListDirResponse.error, matching the legacy handler's
// failure-encoding contract — clients distinguish read errors from
// transport errors via the per-payload `error` field.
func ListDir(reg *plugin.Registry) func(ctx context.Context, req *v2pb.ListDirRequest) *v2pb.ListDirResponse {
	return func(ctx context.Context, req *v2pb.ListDirRequest) *v2pb.ListDirResponse {
		paged := listDirPluginPages(reg)
		if !paged && req.GetCursor() != "" {
			return &v2pb.ListDirResponse{Error: ErrListDirCannotPage}
		}
		var jsonResp listDirJSONResponse
		pluginErr, err := invokeJSON(ctx, reg, listDirPluginID, "list_dir",
			listDirJSONRequest{Path: req.GetPath(), Cursor: req.GetCursor(), Limit: req.GetLimit()}, &jsonResp)
		if err != nil {
			return &v2pb.ListDirResponse{Error: "bridge: " + err.Error()}
		}
		if pluginErr != "" {
			return &v2pb.ListDirResponse{Error: pluginErr}
		}
		entries := make([]*v2pb.FileEntry, 0, len(jsonResp.Entries))
		for _, e := range jsonResp.Entries {
			entries = append(entries, &v2pb.FileEntry{
				Name:          e.Name,
				Mode:          e.Mode,
				Size:          e.Size,
				MtimeUnixNano: e.MtimeUnixNano,
				SymlinkTarget: e.SymlinkTarget,
			})
		}
		out := &v2pb.ListDirResponse{Entries: entries, Error: jsonResp.Error, Paged: paged}
		if paged {
			out.NextCursor = jsonResp.NextCursor
		}
		return out
	}
}

// listDirJSONRequest / Response mirror the schema sys-files-read's
// Rust src/lib.rs serializes. Field tags match what serde produces;
// adding/removing a field requires touching both sides. cursor/limit
// are omitted when unset, so a path-only request is byte-identical to
// what older bridges sent.
type listDirJSONRequest struct {
	Path   string `json:"path"`
	Cursor string `json:"cursor,omitempty"`
	Limit  uint32 `json:"limit,omitempty"`
}

type listDirJSONResponse struct {
	Entries    []listDirJSONEntry `json:"entries"`
	NextCursor string             `json:"next_cursor,omitempty"`
	Error      string             `json:"error,omitempty"`
}

type listDirJSONEntry struct {
	Name          string `json:"name"`
	Mode          uint32 `json:"mode"`
	Size          int64  `json:"size"`
	MtimeUnixNano int64  `json:"mtime_unix_nano"`
	SymlinkTarget string `json:"symlink_target,omitempty"`
}
