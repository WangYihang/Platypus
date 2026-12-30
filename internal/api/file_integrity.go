package api

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/operations"
)

// Routes of the watched files: thin adapters over the operations of
// ops_file_integrity.go.

func registerFileIntegrityRoutes(g *gin.RouterGroup, h *HostsHandler) {
	g.GET("/hosts/:hid/file-integrity", h.GetHostFileIntegrity)
	g.GET("/hosts/:hid/file-integrity/files", h.ListWatchedFiles)
	g.GET("/hosts/:hid/file-integrity/changes", h.ListFileChanges)
	g.GET("/hosts/:hid/file-integrity/changes/:id/diff", h.DiffFileChange)
	g.POST("/hosts/:hid/file-integrity/refresh", h.RefreshHostFileIntegrity)
	g.POST("/hosts/:hid/file-integrity/accept", h.AcceptFileChanges)
	g.GET("/inventory/file-changes", h.ListFileGroups)
	g.POST("/inventory/file-changes/accept", h.AcceptFileGroup)
	g.GET("/inventory/file-watch", h.GetFileWatch)
	g.GET("/inventory/stopped", h.ListStoppedInventory)
	g.PUT("/inventory/file-watch", h.PutFileWatch)
}

// GetHostFileIntegrity handles GET /projects/:pid/hosts/:hid/file-integrity.
//
// @Summary     Watched files of a host
// @Description How many files the last scan looked at, how many changes nobody has reviewed,
// @Description by severity, and what could not be read. Needs inventory:read.
// @ID          get_host_file_integrity
// @Tags        inventory
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       hid path string true "Host ID"
// @Success     200 {object} operations.HostFileIntegrity
// @Failure     403 {object} deniedJSON "missing inventory:read"
// @Failure     404 {object} errorJSON
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/hosts/{hid}/file-integrity [get]
func (h *HostsHandler) GetHostFileIntegrity(c *gin.Context) {
	res, err := h.ops.GetHostFileIntegrity.Do(c.Request.Context(), restCaller(c), &operations.HostAuditRequest{HostTarget: restHostTarget(c)})
	writeInventoryResult(c, res, err)
}

// ListWatchedFiles handles GET /projects/:pid/hosts/:hid/file-integrity/files.
//
// @Summary     List the watched files of a host
// @Description One page of the watched files by path, each in its last known state. One that is
// @Description known not to exist has the type missing. Checksums need files:read, the rest
// @Description inventory:read.
// @ID          list_watched_files
// @Tags        inventory
// @Produce     json
// @Param       pid    path  string true  "Project ID"
// @Param       hid    path  string true  "Host ID"
// @Param       q      query string false "Substring of the path"
// @Param       limit  query int    false "Files per page (default 50, max 200)"
// @Param       cursor query string false "next_cursor of the previous page"
// @Success     200 {object} operations.WatchedFiles
// @Failure     400 {object} errorJSON "invalid limit or cursor"
// @Failure     403 {object} deniedJSON "missing inventory:read"
// @Failure     404 {object} errorJSON
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/hosts/{hid}/file-integrity/files [get]
func (h *HostsHandler) ListWatchedFiles(c *gin.Context) {
	res, err := h.ops.ListWatchedFiles.Do(c.Request.Context(), restCaller(c),
		&operations.WatchedFilesRequest{HostTarget: restHostTarget(c), Query: c.Query("q"), ListPage: listPage(c)})
	writeInventoryResult(c, res, err)
}

// ListFileChanges handles GET /projects/:pid/hosts/:hid/file-integrity/changes.
//
// @Summary     Changes of the watched files of a host
// @Description One page of the changes, the last first, with the state before and after. A change
// @Description happened between after_at_unix and seen_at_unix; who made it is not known. With a
// @Description path, also the file as the first scan found it. Checksums need files:read, the rest
// @Description inventory:read.
// @ID          list_file_changes
// @Tags        inventory
// @Produce     json
// @Param       pid    path  string   true  "Project ID"
// @Param       hid    path  string   true  "Host ID"
// @Param       path   query string   false "Exact path of a file"
// @Param       review query []string false "open | accepted | package | undone | superseded | unwatched | baseline; may be repeated" collectionFormat(multi)
// @Param       limit  query int      false "Changes per page (default 50, max 200)"
// @Param       cursor query string   false "next_cursor of the previous page"
// @Success     200 {object} operations.FileChanges
// @Failure     400 {object} errorJSON "invalid filter, limit or cursor"
// @Failure     403 {object} deniedJSON "missing inventory:read"
// @Failure     404 {object} errorJSON
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/hosts/{hid}/file-integrity/changes [get]
func (h *HostsHandler) ListFileChanges(c *gin.Context) {
	res, err := h.ops.ListFileChanges.Do(c.Request.Context(), restCaller(c), &operations.FileChangesRequest{
		HostTarget: restHostTarget(c), Path: c.Query("path"), Reviews: c.QueryArray("review"), ListPage: listPage(c),
	})
	writeInventoryResult(c, res, err)
}

// DiffFileChange handles GET /projects/:pid/hosts/:hid/file-integrity/changes/:id/diff.
//
// @Summary     Which lines of a watched file changed
// @Description The lines that differ from the accepted version, or from the one before, with some
// @Description around them. reason says why there are none: the file is private, too large or
// @Description binary, for example. Every call is in the activity log. Needs files:read.
// @ID          diff_file_change
// @Tags        inventory
// @Produce     json
// @Param       pid     path  string true  "Project ID"
// @Param       hid     path  string true  "Host ID"
// @Param       id      path  string true  "ID of the change"
// @Param       against query string false "accepted (the default) or previous"
// @Success     200 {object} operations.FileDiff
// @Failure     400 {object} errorJSON
// @Failure     403 {object} deniedJSON "missing files:read"
// @Failure     404 {object} errorJSON
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/hosts/{hid}/file-integrity/changes/{id}/diff [get]
func (h *HostsHandler) DiffFileChange(c *gin.Context) {
	res, err := h.ops.DiffFileChange.Do(c.Request.Context(), restCaller(c),
		&operations.FileDiffRequest{HostTarget: restHostTarget(c), ID: c.Param("id"), Against: c.Query("against")})
	writeInventoryResult(c, res, err)
}

// RefreshHostFileIntegrity handles POST /projects/:pid/hosts/:hid/file-integrity/refresh.
//
// @Summary     Scan the watched files of a host now
// @Description Looks at the watched files, records what changed and answers as the read does.
// @Description Rate limited. Needs inventory:refresh.
// @ID          refresh_host_file_integrity
// @Tags        inventory
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       hid path string true "Host ID"
// @Success     200 {object} operations.HostFileIntegrity
// @Success     202 {object} stillReadingJSON "it takes longer, or waits until the server is less busy: the result will be stored, and the inventory status says when"
// @Failure     403 {object} deniedJSON "missing inventory:refresh"
// @Failure     404 {object} errorJSON
// @Failure     409 {object} errorJSON "collector missing, or collection disabled by policy"
// @Failure     429 {object} errorJSON "rate limited"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/hosts/{hid}/file-integrity/refresh [post]
func (h *HostsHandler) RefreshHostFileIntegrity(c *gin.Context) {
	res, err := h.ops.RefreshHostFileIntegrity.Do(c.Request.Context(), restCaller(c), &operations.RefreshRequest{HostTarget: restHostTarget(c)})
	writeInventoryResult(c, res, err)
}

// AcceptFileChanges handles POST /projects/:pid/hosts/:hid/file-integrity/accept.
//
// @Summary     Accept changes of watched files
// @Description Makes the versions with these ids the ones that later scans compare with, and ends
// @Description the alerts about them. All or none: 409 when one of the files changed again. It
// @Description changes nothing on the host. Needs inventory:accept.
// @ID          accept_file_changes
// @Tags        inventory
// @Accept      json
// @Produce     json
// @Param       pid  path string                              true "Project ID"
// @Param       hid  path string                              true "Host ID"
// @Param       body body operations.AcceptFileChangesRequest true "Ids of changes, and a note"
// @Success     200 {object} operations.FileChangesAccepted
// @Failure     400 {object} errorJSON
// @Failure     403 {object} deniedJSON "missing inventory:accept"
// @Failure     404 {object} errorJSON
// @Failure     409 {object} errorJSON "a file changed again"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/hosts/{hid}/file-integrity/accept [post]
func (h *HostsHandler) AcceptFileChanges(c *gin.Context) {
	var req operations.AcceptFileChangesRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		badRequest(c, "invalid body: %s", err)
		return
	}
	req.HostTarget = restHostTarget(c)
	res, err := h.ops.AcceptFileChanges.Do(c.Request.Context(), restCaller(c), &req)
	writeOpResult(c, http.StatusOK, res, err)
}

// ListFileGroups handles GET /projects/:pid/inventory/file-changes.
//
// @Summary     Changed files on the hosts of a project
// @Description The changes of watched files that nobody has reviewed. The same new state of the
// @Description same path on several hosts is one, those on the most hosts first; at most 200.
// @Description Needs inventory:read.
// @ID          list_file_groups
// @Tags        inventory
// @Produce     json
// @Param       pid path  string true  "Project ID"
// @Param       q   query string false "Substring of the path"
// @Success     200 {object} operations.FileGroups
// @Failure     403 {object} deniedJSON "missing inventory:read"
// @Failure     404 {object} errorJSON
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/inventory/file-changes [get]
func (h *HostsHandler) ListFileGroups(c *gin.Context) {
	res, err := h.ops.ListFileGroups.Do(c.Request.Context(), restCaller(c), &operations.FileGroupsRequest{Project: c.Param("pid"), Query: c.Query("q")})
	writeOpResult(c, http.StatusOK, res, err)
}

// AcceptFileGroup handles POST /projects/:pid/inventory/file-changes/accept.
//
// @Summary     Accept a change on all hosts
// @Description Accepts the new state of a path on every host of the project that has it now. It
// @Description changes nothing on the hosts. Needs inventory:accept.
// @ID          accept_file_group
// @Tags        inventory
// @Accept      json
// @Produce     json
// @Param       pid  path string                            true "Project ID"
// @Param       body body operations.AcceptFileGroupRequest true "Path and state_hash of the change, and a note"
// @Success     200 {object} operations.FileChangesAccepted
// @Failure     400 {object} errorJSON
// @Failure     403 {object} deniedJSON "missing inventory:accept"
// @Failure     404 {object} errorJSON
// @Failure     409 {object} errorJSON "a file changed again"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/inventory/file-changes/accept [post]
func (h *HostsHandler) AcceptFileGroup(c *gin.Context) {
	var req operations.AcceptFileGroupRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		badRequest(c, "invalid body: %s", err)
		return
	}
	req.Project = c.Param("pid")
	res, err := h.ops.AcceptFileGroup.Do(c.Request.Context(), restCaller(c), &req)
	writeOpResult(c, http.StatusOK, res, err)
}

// GetFileWatch handles GET /projects/:pid/inventory/file-watch.
//
// @Summary     Which files a project watches
// @Description The defaults, which of them are off, and the project's own paths. Needs
// @Description inventory:read.
// @ID          get_file_watch
// @Tags        inventory
// @Produce     json
// @Param       pid path string true "Project ID"
// @Success     200 {object} operations.FileWatchView
// @Failure     403 {object} deniedJSON "missing inventory:read"
// @Failure     404 {object} errorJSON
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/inventory/file-watch [get]
func (h *HostsHandler) GetFileWatch(c *gin.Context) {
	res, err := h.ops.GetFileWatch.Do(c.Request.Context(), restCaller(c), &operations.FileWatchRequest{Project: c.Param("pid")})
	writeOpResult(c, http.StatusOK, res, err)
}

// PutFileWatch handles PUT /projects/:pid/inventory/file-watch.
//
// @Summary     Change which files a project watches
// @Description Replaces the project's own paths, at most 50, and the defaults that are off. The
// @Description next scan of each host uses it. Needs inventory:policy.
// @ID          put_file_watch
// @Tags        inventory
// @Accept      json
// @Produce     json
// @Param       pid  path string                         true "Project ID"
// @Param       body body operations.PutFileWatchRequest true "New list"
// @Success     200 {object} operations.FileWatchView
// @Failure     400 {object} errorJSON "a path that cannot be watched"
// @Failure     403 {object} deniedJSON "missing inventory:policy"
// @Failure     404 {object} errorJSON
// @Security    BearerAuth
// @x-example   {"entries": [{"path": "/etc/nginx", "severity": "medium", "exclude": ["*.bak"]}]}
// @Router      /api/v1/projects/{pid}/inventory/file-watch [put]
func (h *HostsHandler) PutFileWatch(c *gin.Context) {
	var req operations.PutFileWatchRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		badRequest(c, "invalid body: %s", err)
		return
	}
	req.Project = c.Param("pid")
	res, err := h.ops.PutFileWatch.Do(c.Request.Context(), restCaller(c), &req)
	writeOpResult(c, http.StatusOK, res, err)
}

// ListStoppedInventory handles GET /projects/:pid/inventory/stopped.
//
// @Summary     Hosts whose stored inventory is no longer updated
// @Description The look-only hosts that do not provide data that is stored of them, with the
// @Description time of the newest of it. Needs inventory:read.
// @ID          list_stopped_inventory
// @Tags        inventory
// @Produce     json
// @Param       pid  path  string   true  "Project ID"
// @Param       kind query []string false "Only these inventory kinds" collectionFormat(multi)
// @Success     200 {object} operations.StoppedInventory
// @Failure     400 {object} errorJSON
// @Failure     403 {object} deniedJSON "missing inventory:read"
// @Failure     404 {object} errorJSON
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/inventory/stopped [get]
func (h *HostsHandler) ListStoppedInventory(c *gin.Context) {
	res, err := h.ops.ListStoppedInventory.Do(c.Request.Context(), restCaller(c), &operations.StoppedInventoryRequest{Project: c.Param("pid"), Kinds: c.QueryArray("kind")})
	writeOpResult(c, http.StatusOK, res, err)
}
