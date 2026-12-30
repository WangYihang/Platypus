package api

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/storage"
)

// Routes of the backup checks: thin adapters over the operations of
// ops_backups.go.

func registerBackupsRoutes(g *gin.RouterGroup, h *HostsHandler) {
	g.GET("/hosts/:hid/backups", h.GetHostBackups)
	g.GET("/hosts/:hid/backups/:cid", h.ListHostBackups)
	g.POST("/hosts/:hid/backups/refresh", h.RefreshHostBackups)
	g.GET("/inventory/backup-checks", h.ListBackupChecks)
	g.POST("/inventory/backup-checks", h.CreateBackupCheck)
	g.GET("/inventory/backup-check-preview", h.PreviewBackupCheck)
	g.PUT("/inventory/backup-checks/:cid", h.UpdateBackupCheck)
	g.DELETE("/inventory/backup-checks/:cid", h.DeleteBackupCheck)
	g.GET("/inventory/backup-checks/:cid/hosts", h.ListBackupCheckHosts)
}

// GetHostBackups handles GET /projects/:pid/hosts/:hid/backups.
//
// @Summary     Backups of a host
// @Description How the project's checks that apply to the host went, as of the last look: the newest
// @Description files with size and time, or the last good run of a systemd unit. This says that a file is
// @Description there, not that it can be restored. The state unchecked is neither good nor bad.
// @ID          get_host_backups
// @Tags        inventory
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       hid path string true "Host ID"
// @Success     200 {object} operations.HostBackups
// @Failure     403 {object} deniedJSON "missing inventory:read"
// @Failure     404 {object} errorJSON
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/hosts/{hid}/backups [get]
func (h *HostsHandler) GetHostBackups(c *gin.Context) {
	res, err := h.ops.GetHostBackups.Do(c.Request.Context(), restCaller(c),
		&operations.HostAuditRequest{HostTarget: restHostTarget(c)})
	writeInventoryResult(c, res, err)
}

// ListHostBackups handles GET /projects/:pid/hosts/:hid/backups/:cid.
//
// @Summary     What a backup check found over time
// @Description One page of the newest files, the last first: path, size and time of each new one, or of
// @Description each good run of a unit. Files that were deleted since are in it too.
// @ID          list_host_backups
// @Tags        inventory
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       hid path string true "Host ID"
// @Param       cid path string true "Check ID"
// @Param       limit query int false "Per page (default 50, max 200)"
// @Param       cursor query string false "next_cursor of the previous page"
// @Success     200 {object} operations.BackupFiles
// @Failure     400 {object} errorJSON "invalid limit or cursor"
// @Failure     403 {object} deniedJSON "missing inventory:read"
// @Failure     404 {object} errorJSON
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/hosts/{hid}/backups/{cid} [get]
func (h *HostsHandler) ListHostBackups(c *gin.Context) {
	res, err := h.ops.ListHostBackups.Do(c.Request.Context(), restCaller(c),
		&operations.BackupFilesRequest{HostTarget: restHostTarget(c), CheckID: c.Param("cid"), ListPage: listPage(c)})
	writeInventoryResult(c, res, err)
}

// RefreshHostBackups handles POST /projects/:pid/hosts/:hid/backups/refresh.
//
// @Summary     Look for the host's backups now
// @Description Lists the directories of the checks on the host, stores the result and answers with it. No
// @Description file is opened. Rate limited.
// @ID          refresh_host_backups
// @Tags        inventory
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       hid path string true "Host ID"
// @Success     200 {object} operations.HostBackups
// @Success     202 {object} stillReadingJSON "it takes longer, or waits until the server is less busy: the result will be stored, and the inventory status says when"
// @Failure     403 {object} deniedJSON "missing inventory:refresh"
// @Failure     404 {object} errorJSON
// @Failure     409 {object} errorJSON "collection disabled by policy"
// @Failure     429 {object} errorJSON "rate limited"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/hosts/{hid}/backups/refresh [post]
func (h *HostsHandler) RefreshHostBackups(c *gin.Context) {
	res, err := h.ops.RefreshHostBackups.Do(c.Request.Context(), restCaller(c),
		&operations.RefreshRequest{HostTarget: restHostTarget(c)})
	writeInventoryResult(c, res, err)
}

// ListBackupChecks handles GET /projects/:pid/inventory/backup-checks.
//
// @Summary     Backup checks of a project
// @Description What backups the project expects, on which hosts, and on how many of them each check is good,
// @Description has a problem or could not be checked.
// @ID          list_backup_checks
// @Tags        inventory
// @Produce     json
// @Param       pid path string true "Project ID"
// @Success     200 {object} operations.BackupChecks
// @Failure     403 {object} deniedJSON "missing inventory:read"
// @Failure     404 {object} errorJSON
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/inventory/backup-checks [get]
func (h *HostsHandler) ListBackupChecks(c *gin.Context) {
	res, err := h.ops.ListBackupChecks.Do(c.Request.Context(), restCaller(c),
		&operations.BackupChecksRequest{Project: c.Param("pid")})
	writeOpResult(c, http.StatusOK, res, err)
}

// ListBackupCheckHosts handles GET /projects/:pid/inventory/backup-checks/:cid/hosts.
//
// @Summary     Hosts of a backup check
// @Description One page of the hosts that the check applies to and how it went there, those with a problem
// @Description first.
// @ID          list_backup_check_hosts
// @Tags        inventory
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       cid path string true "Check ID"
// @Param       state query string false "good | problem | unchecked | absent | stale | none"
// @Param       limit query int false "Per page (default 50, max 200)"
// @Param       cursor query string false "next_cursor of the previous page"
// @Success     200 {object} operations.BackupCheckHosts
// @Failure     400 {object} errorJSON "invalid state, limit or cursor"
// @Failure     403 {object} deniedJSON "missing inventory:read"
// @Failure     404 {object} errorJSON
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/inventory/backup-checks/{cid}/hosts [get]
func (h *HostsHandler) ListBackupCheckHosts(c *gin.Context) {
	res, err := h.ops.ListBackupCheckHosts.Do(c.Request.Context(), restCaller(c),
		&operations.BackupCheckHostsRequest{Project: c.Param("pid"), ID: c.Param("cid"), State: c.Query("state"), ListPage: listPage(c)})
	writeOpResult(c, http.StatusOK, res, err)
}

// PreviewBackupCheck handles GET /projects/:pid/inventory/backup-check-preview.
//
// @Summary     Hosts that a backup check would apply to
// @Description The number of hosts with a tag, or of all hosts, and the names of the first 20.
// @ID          preview_backup_check
// @x-web-ui    true
// @Tags        inventory
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       tag query string false "A key, or key=value"
// @Success     200 {object} operations.BackupCheckPreview
// @Failure     400 {object} errorJSON "invalid tag"
// @Failure     403 {object} deniedJSON "missing inventory:read"
// @Failure     404 {object} errorJSON
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/inventory/backup-check-preview [get]
func (h *HostsHandler) PreviewBackupCheck(c *gin.Context) {
	res, err := h.ops.PreviewBackupCheck.Do(c.Request.Context(), restCaller(c),
		&operations.PreviewBackupCheckRequest{Project: c.Param("pid"), Tag: c.Query("tag")})
	writeOpResult(c, http.StatusOK, res, err)
}

// CreateBackupCheck handles POST /projects/:pid/inventory/backup-checks.
//
// @Summary     Add a backup check
// @Description A path, which may have * and ?, or a systemd unit, with the hosts by tag and the limits. A
// @Description project has at most 50. Connected hosts are looked at within a minute. Needs
// @Description inventory:policy.
// @ID          create_backup_check
// @Tags        inventory
// @Accept      json
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       body body operations.SaveBackupCheckRequest true "The check"
// @Success     201 {object} storage.BackupCheck
// @Failure     400 {object} errorJSON "a path, unit, tag or limit that is not possible, or too many checks"
// @Failure     403 {object} deniedJSON "missing inventory:policy"
// @Failure     404 {object} errorJSON
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/inventory/backup-checks [post]
func (h *HostsHandler) CreateBackupCheck(c *gin.Context) {
	if res, sent, err := saveBackupCheck(c, h.ops.CreateBackupCheck); sent {
		writeOpResult(c, http.StatusCreated, res, err)
	}
}

// UpdateBackupCheck handles PUT /projects/:pid/inventory/backup-checks/:cid.
//
// @Summary     Change a backup check
// @Description Replaces the check. Its history stays. With another path or unit, what was known on the
// @Description hosts is forgotten. Needs inventory:policy.
// @ID          update_backup_check
// @Tags        inventory
// @Accept      json
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       cid path string true "Check ID"
// @Param       body body operations.SaveBackupCheckRequest true "The check"
// @Success     200 {object} storage.BackupCheck
// @Failure     400 {object} errorJSON "a path, unit, tag or limit that is not possible, or too many checks"
// @Failure     403 {object} deniedJSON "missing inventory:policy"
// @Failure     404 {object} errorJSON
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/inventory/backup-checks/{cid} [put]
func (h *HostsHandler) UpdateBackupCheck(c *gin.Context) {
	if res, sent, err := saveBackupCheck(c, h.ops.UpdateBackupCheck); sent {
		writeOpResult(c, http.StatusOK, res, err)
	}
}

// saveBackupCheck runs op with the body; sent is false when that cannot be read, which it answers.
func saveBackupCheck(c *gin.Context, op *operations.Op[operations.SaveBackupCheckRequest, storage.BackupCheck]) (res *storage.BackupCheck, sent bool, err error) {
	var req operations.SaveBackupCheckRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		badRequest(c, "invalid body: %s", err)
		return nil, false, nil
	}
	req.Project, req.ID = c.Param("pid"), c.Param("cid")
	res, err = op.Do(c.Request.Context(), restCaller(c), &req)
	return res, true, err
}

// DeleteBackupCheck handles DELETE /projects/:pid/inventory/backup-checks/:cid.
//
// @Summary     Delete a backup check
// @Description Deletes the check, its problems and its history on all hosts. No backup is touched. Needs
// @Description inventory:policy.
// @ID          delete_backup_check
// @Tags        inventory
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       cid path string true "Check ID"
// @Success     204 "deleted"
// @Failure     403 {object} deniedJSON "missing inventory:policy"
// @Failure     404 {object} errorJSON
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/inventory/backup-checks/{cid} [delete]
func (h *HostsHandler) DeleteBackupCheck(c *gin.Context) {
	_, err := h.ops.DeleteBackupCheck.Do(c.Request.Context(), restCaller(c),
		&operations.BackupCheckRequest{Project: c.Param("pid"), ID: c.Param("cid")})
	writeDone(c, err)
}
