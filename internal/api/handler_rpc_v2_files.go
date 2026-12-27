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
// routes carry authentication only.

// registerV2FileRPCRoutes mounts the file RPC routes on base, which
// carries RequireAuth. The mutations draw on the per-principal RPC
// rate limit inside their operations, after authorization: a denied
// caller gets 403 and is not charged.
func registerV2FileRPCRoutes(base *gin.RouterGroup, ops *operations.Service) {
	base.GET("/fs/list", logRPCHandler("list_dir", v2RPCListDir(ops)))
	base.GET("/fs/stat", logRPCHandler("stat", v2RPCStat(ops)))
	base.DELETE("/fs/remove", logRPCHandler("delete", v2RPCDelete(ops)))
	base.POST("/fs/delete", fsDeleteMany(ops))
	base.POST("/fs/trash", fsTrash(ops))
	base.POST("/fs/rename", logRPCHandler("rename", v2RPCRename(ops)))
	base.POST("/fs/mkdir", logRPCHandler("mkdir", v2RPCMkdir(ops)))
	base.PATCH("/fs/mode", logRPCHandler("chmod", v2RPCChmod(ops)))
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
// Browse snapshots, on requests with ?browse=1 or any of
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
//
// @Summary     List a directory
// @Description Three ways to read a large one. Plain: pass next_cursor back as cursor;
// @Description the order is by name. Browse, with browse, snapshot, offset, sort or q:
// @Description the agent keeps a snapshot, and sort, q and hide_hidden apply to the whole
// @Description directory; pass snapshot and offset for further pages. If too_large is
// @Description true it was not sorted or filtered; continue with fs_order and offset. An
// @Description old agent answers only the first page: paged and browse are then false,
// @Description and complete says whether that was all. Needs files:read.
// @ID          fs_list
// @Tags        files
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       agent_id path string true "Agent ID"
// @Param       path query string true "Absolute path on the host" example(/var/log)
// @Param       limit query int false "Page size"
// @Param       cursor query string false "next_cursor of the previous page"
// @Param       browse query bool false "Read from a snapshot"
// @Param       snapshot query string false "snapshot of the previous page; one that has expired is made anew"
// @Param       offset query int false "Start of the page in the snapshot"
// @Param       sort query string false "Order in the snapshot" Enums(name, size, mtime, mode, type)
// @Param       desc query bool false "Reverse the order"
// @Param       dirs_first query bool false "Directories before files"
// @Param       hide_hidden query bool false "Without names that start with a dot"
// @Param       q query string false "Text in the name"
// @Param       fs_order query bool false "In the order of the file system, not sorted"
// @Success     200 {object} listDirResponseJSON
// @Failure     400 {object} errorJSON "invalid limit, offset or sort"
// @Failure     403 {object} deniedJSON "missing files:read"
// @Failure     404 {object} errorJSON "no such agent in the project, or it is offline"
// @Failure     501 {object} errorJSON "the agent is too old to page this directory"
// @Failure     502 {object} errorJSON "the agent failed, for example because there is no such file"
// @Failure     504 {object} errorJSON "no answer in time"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/agents/{agent_id}/fs/list [get]
func v2RPCListDir(ops *operations.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		q, err := parseListDirQuery(c)
		if err != nil {
			badRequest(c, "%s", err)
			return
		}
		res, err := ops.FsList.Do(c.Request.Context(), restCaller(c), &operations.FsListRequest{
			HostTarget:    restAgentTarget(c),
			Dir:           q.req,
			NeedsSnapshot: q.needsSnapshot,
		})
		if err != nil {
			writeError(c, err)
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
//
// @Summary     Get a file or directory entry
// @Description Needs files:read. The entry is what the path leads to; link_to, set when the path
// @Description itself is a link, is the file that an upload to it would replace.
// @ID          fs_stat
// @Tags        files
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       agent_id path string true "Agent ID"
// @Param       path query string true "Absolute path on the host" example(/etc/hosts)
// @Success     200 {object} object{entry=RestFileEntry,link_to=string}
// @Failure     403 {object} deniedJSON "missing files:read"
// @Failure     404 {object} errorJSON "no such file; or no such agent in the project, or it is offline"
// @Failure     502 {object} errorJSON "the agent failed"
// @Failure     504 {object} errorJSON "no answer in time"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/agents/{agent_id}/fs/stat [get]
func v2RPCStat(ops *operations.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		res, err := ops.FsStat.Do(c.Request.Context(), restCaller(c), &operations.FsStatRequest{
			HostTarget: restAgentTarget(c),
			Path:       c.Query("path"),
		})
		if err != nil {
			writeError(c, err)
			return
		}
		body := gin.H{"entry": EnrichFileEntry(res.Raw)}
		if res.LinkTo != "" {
			body["link_to"] = res.LinkTo
		}
		c.JSON(http.StatusOK, body)
	}
}

// v2RPCDelete adapts DELETE /fs/remove to the fs_remove operation.
//
// @Summary     Delete a file or directory
// @Description Needs files:delete.
// @ID          fs_remove
// @Tags        files
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       agent_id path string true "Agent ID"
// @Param       path query string true "Absolute path on the host" example(/tmp/old.log)
// @Param       recursive query bool false "Also a directory that is not empty"
// @Success     200
// @Failure     403 {object} deniedJSON "missing files:delete"
// @Failure     404 {object} errorJSON "no such agent in the project, or it is offline"
// @Failure     429 {object} errorJSON "rate limited"
// @Failure     502 {object} errorJSON "the agent failed, for example because there is no such file"
// @Failure     504 {object} errorJSON "no answer in time"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/agents/{agent_id}/fs/remove [delete]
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

// PathsToDelete is the body of deleting many paths of a host.
type PathsToDelete struct {
	// Paths are 1 to 1000 absolute paths on the host.
	Paths []string `json:"paths" example:"/srv/old.log,/srv/cache"`
	// Recursive deletes folders with all that is in them.
	Recursive bool `json:"recursive,omitempty"`
}

// PathsToTrash is the body of moving many paths of a host to its trash.
type PathsToTrash struct {
	// Paths are 1 to 1000 absolute paths on the host.
	Paths []string `json:"paths" example:"/srv/old.log,/srv/cache"`
}

// fsDeleteMany adapts POST /fs/delete to the fs_delete_many operation.
//
// @Summary     Delete many files or folders
// @Description Deletes them one after another, also when the caller leaves, and goes on after one that
// @Description cannot be deleted. The answer is a bulk task of kind file_delete: its host says how many are
// @Description gone and which stayed. The same call again, while the task runs, returns that task. Needs
// @Description files:delete.
// @ID          fs_delete_many
// @Tags        files
// @Accept      json
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       agent_id path string true "Agent ID"
// @Param       body body PathsToDelete true "what to delete"
// @Success     202 {object} operations.BulkTaskView
// @Failure     400 {object} errorJSON "invalid body, no path or more than 1000"
// @Failure     403 {object} deniedJSON "missing files:delete"
// @Failure     404 {object} errorJSON "no such agent in the project"
// @Failure     429 {object} errorJSON "rate limited"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/agents/{agent_id}/fs/delete [post]
func fsDeleteMany(ops *operations.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		var body PathsToDelete
		if err := c.ShouldBindJSON(&body); err != nil {
			badRequest(c, "invalid json: %v", err)
			return
		}
		res, err := ops.DeletePaths.Do(c.Request.Context(), restCaller(c), &operations.RemovePathsRequest{
			HostTarget: restAgentTarget(c), Paths: body.Paths, Recursive: body.Recursive,
		})
		writeOpResult(c, http.StatusAccepted, res, err)
	}
}

// fsTrash adapts POST /fs/trash to the fs_trash operation.
//
// @Summary     Move files or folders to the trash
// @Description Renames them into /tmp/.platypus-trash, on Windows into the folder .platypus-trash of the
// @Description drive, with the time before the name. It goes on when the caller leaves and after one that
// @Description cannot be moved. The answer is a bulk task of kind file_trash: its host says how many are
// @Description moved and which stayed. The same call again, while the task runs, returns that task. Needs
// @Description files:write.
// @ID          fs_trash
// @Tags        files
// @Accept      json
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       agent_id path string true "Agent ID"
// @Param       body body PathsToTrash true "what to move"
// @Success     202 {object} operations.BulkTaskView
// @Failure     400 {object} errorJSON "invalid body, no path or more than 1000"
// @Failure     403 {object} deniedJSON "missing files:write"
// @Failure     404 {object} errorJSON "no such agent in the project"
// @Failure     429 {object} errorJSON "rate limited"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/agents/{agent_id}/fs/trash [post]
func fsTrash(ops *operations.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		var body PathsToTrash
		if err := c.ShouldBindJSON(&body); err != nil {
			badRequest(c, "invalid json: %v", err)
			return
		}
		res, err := ops.TrashPaths.Do(c.Request.Context(), restCaller(c), &operations.RemovePathsRequest{
			HostTarget: restAgentTarget(c), Paths: body.Paths,
		})
		writeOpResult(c, http.StatusAccepted, res, err)
	}
}

// v2RPCRename adapts POST /fs/rename to the fs_rename operation.
//
// @Summary     Rename or move a file or directory
// @Description Needs files:write.
// @ID          fs_rename
// @Tags        files
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       agent_id path string true "Agent ID"
// @Param       from query string true "Absolute path now" example(/srv/www/index.new)
// @Param       to query string true "Absolute path then" example(/srv/www/index.html)
// @Success     200
// @Failure     403 {object} deniedJSON "missing files:write"
// @Failure     404 {object} errorJSON "no such agent in the project, or it is offline"
// @Failure     429 {object} errorJSON "rate limited"
// @Failure     502 {object} errorJSON "the agent failed, for example because there is no such file"
// @Failure     504 {object} errorJSON "no answer in time"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/agents/{agent_id}/fs/rename [post]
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
//
// @Summary     Create a directory
// @Description Needs files:write.
// @ID          fs_mkdir
// @Tags        files
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       agent_id path string true "Agent ID"
// @Param       path query string true "Absolute path on the host" example(/srv/www/releases)
// @Param       mode query int false "Permissions as a decimal number: 493 is 0755"
// @Param       mkdirs query bool false "Also the directories above it"
// @Success     200
// @Failure     403 {object} deniedJSON "missing files:write"
// @Failure     404 {object} errorJSON "no such agent in the project, or it is offline"
// @Failure     429 {object} errorJSON "rate limited"
// @Failure     502 {object} errorJSON "the agent failed, for example because there is no such file"
// @Failure     504 {object} errorJSON "no answer in time"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/agents/{agent_id}/fs/mkdir [post]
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
//
// @Summary     Change the permissions of a file
// @Description Needs files:write.
// @ID          fs_chmod
// @Tags        files
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       agent_id path string true "Agent ID"
// @Param       path query string true "Absolute path on the host" example(/srv/www/index.html)
// @Param       mode query int true "Permissions as a decimal number: 420 is 0644. At most 511 (0777)" example(420)
// @Success     200
// @Failure     400 {object} errorJSON "mode is not a number, or has setuid, setgid, sticky or other bits beyond 0777"
// @Failure     403 {object} deniedJSON "missing files:write"
// @Failure     404 {object} errorJSON "no such agent in the project, or it is offline"
// @Failure     429 {object} errorJSON "rate limited"
// @Failure     502 {object} errorJSON "the agent failed, for example because there is no such file"
// @Failure     504 {object} errorJSON "no answer in time"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/agents/{agent_id}/fs/mode [patch]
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
		writeError(c, err)
		return
	}
	c.Status(http.StatusOK)
}
