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

// listDirBrowseSince is the first sys-files-read whose list_dir takes
// `browse` and pages the agent's browse snapshots (#414). Older builds
// ignore the browse fields and answer as for a plain request.
const listDirBrowseSince = "v1.0.4"

// ErrListDirCannotBrowse is the ListDirResponse.error the bridge
// returns when a request needs a browse snapshot (a snapshot id, an
// offset, or filesystem-order paging) but the installed sys-files-read
// cannot serve one: answering with the first page would put the wrong
// entries on the page asked for.
const ErrListDirCannotBrowse = "list_dir_cannot_browse: the installed sys-files-read predates browse snapshots; upgrade it to page this listing"

// listDirPluginPages reports whether the loaded sys-files-read honours
// cursor/limit.
func listDirPluginPages(reg *plugin.Registry) bool {
	return listDirPluginAtLeast(reg, listDirPagingSince)
}

// listDirPluginBrowses reports whether the loaded sys-files-read pages
// browse snapshots.
func listDirPluginBrowses(reg *plugin.Registry) bool {
	return listDirPluginAtLeast(reg, listDirBrowseSince)
}

func listDirPluginAtLeast(reg *plugin.Registry, since string) bool {
	v, ok := reg.LoadedVersion(listDirPluginID)
	if !ok {
		return false
	}
	if !strings.HasPrefix(v, "v") {
		v = "v" + v
	}
	return semver.IsValid(v) && semver.Compare(v, since) >= 0
}

// browseNeedsSnapshot reports whether a browse request asks for more
// than a first page: only a snapshot-capable plugin can answer it
// correctly. Sort and filter alone do not count, because the caller
// sees browse=false on the reply and knows they were not applied.
func browseNeedsSnapshot(req *v2pb.ListDirRequest) bool {
	return req.GetSnapshot() != "" || req.GetOffset() > 0 || req.GetFsOrder()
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
// Browse snapshots (#414): with req.browse and a sys-files-read that
// has them, the request goes to the plugin as a browse request and the
// snapshot id, total, taken_at and too_large come back with browse =
// true. With an older plugin a first-page browse request is answered
// as a plain one (browse = false), and one that needs a snapshot is
// refused with ErrListDirCannotBrowse.
//
// On any plugin-level failure (capability denied, plugin not
// installed, malformed wasm, etc.) the response carries the plugin
// error in ListDirResponse.error, matching the legacy handler's
// failure-encoding contract — clients distinguish read errors from
// transport errors via the per-payload `error` field.
func ListDir(reg *plugin.Registry) func(ctx context.Context, req *v2pb.ListDirRequest) *v2pb.ListDirResponse {
	return func(ctx context.Context, req *v2pb.ListDirRequest) *v2pb.ListDirResponse {
		if req.GetBrowse() && listDirPluginBrowses(reg) {
			return browseListDir(ctx, reg, req)
		}
		if req.GetBrowse() && browseNeedsSnapshot(req) {
			return &v2pb.ListDirResponse{Error: ErrListDirCannotBrowse}
		}
		paged := listDirPluginPages(reg)
		cursor := req.GetCursor()
		if req.GetBrowse() {
			cursor = "" // a browse request never continues a cursor listing
		}
		if !paged && cursor != "" {
			return &v2pb.ListDirResponse{Error: ErrListDirCannotPage}
		}
		var jsonResp listDirJSONResponse
		if out := callListDir(ctx, reg, listDirJSONRequest{Path: req.GetPath(), Cursor: cursor, Limit: req.GetLimit()}, &jsonResp); out != nil {
			return out
		}
		out := &v2pb.ListDirResponse{Entries: jsonResp.protoEntries(), Error: jsonResp.Error, Paged: paged}
		if paged {
			out.NextCursor = jsonResp.NextCursor
		}
		return out
	}
}

// browseListDir forwards a browse request to a snapshot-capable
// sys-files-read.
func browseListDir(ctx context.Context, reg *plugin.Registry, req *v2pb.ListDirRequest) *v2pb.ListDirResponse {
	var jsonResp listDirJSONResponse
	jsonReq := listDirJSONRequest{
		Path:       req.GetPath(),
		Limit:      req.GetLimit(),
		Browse:     true,
		Snapshot:   req.GetSnapshot(),
		Offset:     req.GetOffset(),
		Sort:       req.GetSort(),
		Desc:       req.GetDesc(),
		DirsFirst:  req.GetDirsFirst(),
		HideHidden: req.GetHideHidden(),
		Filter:     req.GetFilter(),
		FSOrder:    req.GetFsOrder(),
	}
	if out := callListDir(ctx, reg, jsonReq, &jsonResp); out != nil {
		return out
	}
	return &v2pb.ListDirResponse{
		Entries:         jsonResp.protoEntries(),
		Error:           jsonResp.Error,
		Paged:           true,
		NextCursor:      jsonResp.NextCursor,
		Browse:          jsonResp.Browse,
		Snapshot:        jsonResp.Snapshot,
		Total:           jsonResp.Total,
		DirTotal:        jsonResp.DirTotal,
		Offset:          jsonResp.Offset,
		TakenAtUnixNano: jsonResp.TakenAtUnixNano,
		TooLarge:        jsonResp.TooLarge,
		HasMore:         jsonResp.HasMore,
	}
}

// callListDir invokes the plugin's list_dir. A non-nil result is the
// error response to return as is.
func callListDir(ctx context.Context, reg *plugin.Registry, req listDirJSONRequest, resp *listDirJSONResponse) *v2pb.ListDirResponse {
	pluginErr, err := invokeJSON(ctx, reg, listDirPluginID, "list_dir", req, resp)
	if err != nil {
		return &v2pb.ListDirResponse{Error: "bridge: " + err.Error()}
	}
	if pluginErr != "" {
		return &v2pb.ListDirResponse{Error: pluginErr}
	}
	return nil
}

func (r *listDirJSONResponse) protoEntries() []*v2pb.FileEntry {
	entries := make([]*v2pb.FileEntry, 0, len(r.Entries))
	for _, e := range r.Entries {
		entries = append(entries, e.proto())
	}
	return entries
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

	// Browse-snapshot fields (#414); only sent to sys-files-read >=
	// listDirBrowseSince.
	Browse     bool   `json:"browse,omitempty"`
	Snapshot   string `json:"snapshot,omitempty"`
	Offset     uint64 `json:"offset,omitempty"`
	Sort       string `json:"sort,omitempty"`
	Desc       bool   `json:"desc,omitempty"`
	DirsFirst  bool   `json:"dirs_first,omitempty"`
	HideHidden bool   `json:"hide_hidden,omitempty"`
	Filter     string `json:"filter,omitempty"`
	FSOrder    bool   `json:"fs_order,omitempty"`
}

type listDirJSONResponse struct {
	Entries    []listDirJSONEntry `json:"entries"`
	NextCursor string             `json:"next_cursor,omitempty"`
	Error      string             `json:"error,omitempty"`

	Browse          bool   `json:"browse,omitempty"`
	Snapshot        string `json:"snapshot,omitempty"`
	Total           uint64 `json:"total,omitempty"`
	DirTotal        uint64 `json:"dir_total,omitempty"`
	Offset          uint64 `json:"offset,omitempty"`
	TakenAtUnixNano int64  `json:"taken_at_unix_nano,omitempty"`
	TooLarge        bool   `json:"too_large,omitempty"`
	HasMore         bool   `json:"has_more,omitempty"`
}

type listDirJSONEntry struct {
	Name          string `json:"name"`
	Mode          uint32 `json:"mode"`
	ModeKnown     bool   `json:"mode_known,omitempty"`
	Size          int64  `json:"size"`
	MtimeUnixNano int64  `json:"mtime_unix_nano"`
	SymlinkTarget string `json:"symlink_target,omitempty"`
}

func (e *listDirJSONEntry) proto() *v2pb.FileEntry {
	return &v2pb.FileEntry{
		Name:          e.Name,
		Mode:          e.Mode,
		ModeKnown:     e.ModeKnown,
		Size:          e.Size,
		MtimeUnixNano: e.MtimeUnixNano,
		SymlinkTarget: e.SymlinkTarget,
	}
}
