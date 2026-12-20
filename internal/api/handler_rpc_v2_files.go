package api

import (
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/operations"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// The agent file RPC routes (list, stat, remove, rename, mkdir,
// chmod) are thin adapters over the file operations
// (internal/operations): parse the query, call the operation, map
// its error. Who may call them is the operations' decision; their
// routes carry authentication only (#441).

// registerV2FileRPCRoutes mounts the file RPC routes on base, which
// carries RequireAuth. The mutations keep the per-principal RPC rate
// limit (RBAC.RequireRPCRateLimit).
func registerV2FileRPCRoutes(base *gin.RouterGroup, ops *operations.Service, rbac *RBAC) {
	base.GET("/fs/list", logRPCHandler("list_dir", v2RPCListDir(ops)))
	base.GET("/fs/stat", logRPCHandler("stat", v2RPCStat(ops)))

	mutations := base.Group("")
	mutations.Use(rbac.RequireRPCRateLimit())
	mutations.DELETE("/fs/remove", logRPCHandler("delete", v2RPCDelete(ops)))
	mutations.POST("/fs/rename", logRPCHandler("rename", v2RPCRename(ops)))
	mutations.POST("/fs/mkdir", logRPCHandler("mkdir", v2RPCMkdir(ops)))
	mutations.PATCH("/fs/mode", logRPCHandler("chmod", v2RPCChmod(ops)))
}

// The list_dir limits and error prefixes live with the fs_list
// operation; these aliases keep the handler's names.
const (
	listDirAgentPageMax       = operations.ListDirAgentPageMax
	listDirCannotBrowsePrefix = operations.ListDirCannotBrowsePrefix
	listDirCannotPagePrefix   = operations.ListDirCannotPagePrefix
)

// listDirSorts are the accepted ?sort= values.
var listDirSorts = map[string]bool{"": true, "name": true, "size": true, "mtime": true, "mode": true, "type": true}

// listDirResponseJSON is the /fs/list body.
//
//   - entries: this page, in the agent's order (name order for agents
//     that page; the requested sort for browse pages).
//   - next_cursor: pass back as ?cursor= for the next page; absent on
//     the last page and from agents that cannot page.
//   - paged: the agent honoured cursor/limit. False for older agents,
//     which return one page and ignore ?cursor=.
//   - complete: the listing provably reached the end of the directory.
//     False when there is a next_cursor, and when a non-paging agent
//     returned exactly listDirAgentPageMax entries (it may have cut the
//     directory there). On browse pages: no page follows this one.
//
// Browse snapshots (#414), on requests with ?browse=1 or any of
// ?snapshot= ?offset= ?sort= ?q=:
//
//   - browse: the agent served the page from a browse snapshot, so
//     sort, q, hide_hidden and offset were applied over the whole
//     directory. False from agents without snapshots; the page is
//     then a plain first page and the browse fields below are absent.
//   - snapshot: pass back as ?snapshot= for further pages of the same
//     point-in-time view.
//   - total / dir_total: entries matching q (and hide_hidden) / in
//     the directory; absent when too_large.
//   - offset, has_more: where this page starts, whether more follow.
//   - taken_at: when the snapshot was read (RFC 3339).
//   - too_large: the directory is over the agent's snapshot caps; the
//     page is in filesystem order, unsorted and unfiltered. Continue
//     with ?fs_order=1&offset=.
type listDirResponseJSON struct {
	Entries    []*RestFileEntry `json:"entries"`
	NextCursor string           `json:"next_cursor,omitempty"`
	Paged      bool             `json:"paged"`
	Complete   bool             `json:"complete"`

	Browse   bool    `json:"browse"`
	Snapshot string  `json:"snapshot,omitempty"`
	Total    *uint64 `json:"total,omitempty"`
	DirTotal *uint64 `json:"dir_total,omitempty"`
	Offset   uint64  `json:"offset,omitempty"`
	HasMore  bool    `json:"has_more,omitempty"`
	TakenAt  string  `json:"taken_at,omitempty"`
	TooLarge bool    `json:"too_large,omitempty"`
}

// listDirQuery is a parsed /fs/list query.
type listDirQuery struct {
	req *v2pb.ListDirRequest
	// needsSnapshot: only an agent that serves browse snapshots can
	// answer this request correctly (a later page, or fs-order paging).
	needsSnapshot bool
}

func queryUint(c *gin.Context, key string, bits int) (uint64, error) {
	s := c.Query(key)
	if s == "" {
		return 0, nil
	}
	n, err := strconv.ParseUint(s, 10, bits)
	if err != nil {
		return 0, fmt.Errorf("invalid %s %q", key, s)
	}
	return n, nil
}

// isBrowseQuery reports whether the request asks for a browse page.
func isBrowseQuery(c *gin.Context) bool {
	if queryBool(c, "browse") {
		return true
	}
	for _, k := range []string{"snapshot", "offset", "sort", "q"} {
		if _, ok := c.GetQuery(k); ok {
			return true
		}
	}
	return false
}

func parseListDirQuery(c *gin.Context) (listDirQuery, error) {
	limit, err := queryUint(c, "limit", 32)
	if err != nil {
		return listDirQuery{}, err
	}
	req := &v2pb.ListDirRequest{Path: c.Query("path"), Cursor: c.Query("cursor"), Limit: uint32(limit)}
	if !isBrowseQuery(c) {
		return listDirQuery{req: req}, nil
	}
	offset, err := queryUint(c, "offset", 64)
	if err != nil {
		return listDirQuery{}, err
	}
	if !listDirSorts[c.Query("sort")] {
		return listDirQuery{}, fmt.Errorf("invalid sort %q", c.Query("sort"))
	}
	req.Cursor = ""
	req.Browse = true
	req.Snapshot = c.Query("snapshot")
	req.Offset = offset
	req.Sort = c.Query("sort")
	req.Desc = queryBool(c, "desc")
	req.DirsFirst = queryBool(c, "dirs_first")
	req.HideHidden = queryBool(c, "hide_hidden")
	req.Filter = c.Query("q")
	req.FsOrder = queryBool(c, "fs_order")
	return listDirQuery{req: req, needsSnapshot: req.Snapshot != "" || offset > 0 || req.FsOrder}, nil
}

// v2RPCListDir adapts GET /fs/list to the fs_list operation.
func v2RPCListDir(ops *operations.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		q, err := parseListDirQuery(c)
		if err != nil {
			c.String(http.StatusBadRequest, "%s", err)
			return
		}
		res, err := ops.FsList.Do(c.Request.Context(), restCaller(c), &operations.FsListRequest{
			HostTarget:    restAgentTarget(c),
			Dir:           q.req,
			NeedsSnapshot: q.needsSnapshot,
		})
		if err != nil {
			writeRPCOpError(c, err)
			return
		}
		c.JSON(http.StatusOK, listDirReplyBody(res.Reply))
	}
}

// listDirReplyBody builds the /fs/list body from an agent reply.
func listDirReplyBody(ld *v2pb.ListDirResponse) listDirResponseJSON {
	out := listDirResponseJSON{
		Entries: EnrichFileEntries(ld.Entries),
		Paged:   ld.Paged,
	}
	switch {
	case ld.Browse:
		out.Browse = true
		out.Snapshot = ld.Snapshot
		out.Offset = ld.Offset
		out.HasMore = ld.HasMore
		out.TooLarge = ld.TooLarge
		out.Complete = !ld.HasMore
		if !ld.TooLarge {
			total, dirTotal := ld.Total, ld.DirTotal
			out.Total, out.DirTotal = &total, &dirTotal
		}
		if ld.TakenAtUnixNano != 0 {
			out.TakenAt = time.Unix(0, ld.TakenAtUnixNano).UTC().Format(time.RFC3339Nano)
		}
	case ld.Paged:
		out.NextCursor = ld.NextCursor
		out.Complete = ld.NextCursor == ""
	default:
		out.Complete = len(ld.Entries) != listDirAgentPageMax
	}
	return out
}

// v2RPCStat adapts GET /fs/stat to the fs_stat operation.
func v2RPCStat(ops *operations.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		res, err := ops.FsStat.Do(c.Request.Context(), restCaller(c), &operations.FsStatRequest{
			HostTarget: restAgentTarget(c),
			Path:       c.Query("path"),
		})
		if err != nil {
			writeRPCOpError(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"entry": EnrichFileEntry(res.Raw)})
	}
}

// v2RPCDelete adapts DELETE /fs/remove to the fs_remove operation.
func v2RPCDelete(ops *operations.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		_, err := ops.FsRemove.Do(c.Request.Context(), restCaller(c), &operations.FsRemoveRequest{
			HostTarget: restAgentTarget(c),
			Path:       c.Query("path"),
			Recursive:  c.Query("recursive") == "true",
		})
		writeRPCDone(c, err)
	}
}

// v2RPCRename adapts POST /fs/rename to the fs_rename operation.
func v2RPCRename(ops *operations.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		_, err := ops.FsRename.Do(c.Request.Context(), restCaller(c), &operations.FsRenameRequest{
			HostTarget: restAgentTarget(c),
			From:       c.Query("from"),
			To:         c.Query("to"),
		})
		writeRPCDone(c, err)
	}
}

// v2RPCMkdir adapts POST /fs/mkdir to the fs_mkdir operation. An
// unparsable ?mode= is 0, as it always was.
func v2RPCMkdir(ops *operations.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		mode, _ := strconv.ParseUint(c.Query("mode"), 10, 32)
		_, err := ops.FsMkdir.Do(c.Request.Context(), restCaller(c), &operations.FsMkdirRequest{
			HostTarget: restAgentTarget(c),
			Path:       c.Query("path"),
			Mode:       uint32(mode),
			Mkdirs:     c.Query("mkdirs") == "true",
		})
		writeRPCDone(c, err)
	}
}

// v2RPCChmod adapts PATCH /fs/mode to the fs_chmod operation.
func v2RPCChmod(ops *operations.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		_, err := ops.FsChmod.Do(c.Request.Context(), restCaller(c), &operations.FsChmodRequest{
			HostTarget: restAgentTarget(c),
			Path:       c.Query("path"),
			Mode:       c.Query("mode"),
		})
		writeRPCDone(c, err)
	}
}

// writeRPCDone answers a mutation: 200 with no body, or its error.
func writeRPCDone(c *gin.Context, err error) {
	if err != nil {
		writeRPCOpError(c, err)
		return
	}
	c.Status(http.StatusOK)
}
