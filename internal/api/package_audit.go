package api

import (
	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/operations"
)

// Package audit routes: thin adapters over the operations of
// ops_audits.go.

func registerPackageAuditRoutes(g *gin.RouterGroup, h *HostsHandler) {
	g.GET("/hosts/:hid/package-audit", h.GetHostPackageAudit)
	g.GET("/hosts/:hid/package-audit/items", h.ListHostPackageAudit)
	g.POST("/hosts/:hid/package-audit/refresh", h.RefreshHostPackageAudit)
	g.POST("/hosts/:hid/package-audit/check-files", h.CheckHostPackageFiles)
}

// GetHostPackageAudit handles GET /projects/:pid/hosts/:hid/package-audit.
//
// @Summary     Host updates and package trust
// @Description What the last collection of the host's updates and package trust covers: the
// @Description number of items by type, the findings about them, and what could not be looked at.
// @Description The host refreshes no package lists, installs nothing and connects to nothing.
// @Description incomplete and incomplete_reasons say what the collection did not cover.
// @ID          get_host_package_audit
// @Tags        inventory
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       hid path string true "Host ID"
// @Success     200 {object} operations.HostAudit
// @Failure     403 {object} deniedJSON "missing inventory:read"
// @Failure     404 {object} errorJSON
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/hosts/{hid}/package-audit [get]
func (h *HostsHandler) GetHostPackageAudit(c *gin.Context) {
	res, err := h.ops.GetHostPackageAudit.Do(c.Request.Context(), restCaller(c),
		&operations.HostAuditRequest{HostTarget: restHostTarget(c)})
	writeInventoryResult(c, res, err)
}

// ListHostPackageAudit handles GET /projects/:pid/hosts/:hid/package-audit/items.
//
// @Summary     Pending updates, repositories and trusted keys
// @Description One page of the pending updates, their numbers and how old they are, whether the
// @Description host updates by itself or needs a restart, its repositories and the keys it trusts.
// @Description Each item has a type and the field of that name. A number that is absent is not
// @Description known, which is not zero.
// @ID          list_host_package_audit
// @Tags        inventory
// @Produce     json
// @Param       pid     path  string true  "Project ID"
// @Param       hid     path  string true  "Host ID"
// @Param       type    query []string false "updates | automatic_updates | restart | patch | update | repository | key | file; may be repeated" collectionFormat(multi)
// @Param       flag    query string false "Only items with this flag, e.g. repository_not_signed"
// @Param       flagged query bool   false "Only items with any flag"
// @Param       q       query string false "Substring of a package, version, advisory, repository, address, path, or the name or fingerprint of a key"
// @Param       limit   query int    false "Items per page (default 50, max 200)"
// @Param       cursor  query string false "next_cursor of the previous page"
// @Success     200 {object} operations.AuditItems[packageaudit.Item]
// @Failure     400 {object} errorJSON "invalid filter, limit or cursor"
// @Failure     403 {object} deniedJSON "missing inventory:read"
// @Failure     404 {object} errorJSON
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/hosts/{hid}/package-audit/items [get]
func (h *HostsHandler) ListHostPackageAudit(c *gin.Context) {
	res, err := h.ops.ListHostPackageAudit.Do(c.Request.Context(), restCaller(c), auditItemsRequest(c))
	writeInventoryResult(c, res, err)
}

// RefreshHostPackageAudit handles POST /projects/:pid/hosts/:hid/package-audit/refresh.
//
// @Summary     Collect the host's updates and package trust now
// @Description Runs the collector on the host, stores the result and answers with the number
// @Description of items, the number of findings by severity and what could not be looked at.
// @Description Rate limited.
// @ID          refresh_host_package_audit
// @Tags        inventory
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       hid path string true "Host ID"
// @Success     200 {object} operations.AuditRefreshed
// @Success     202 {object} stillReadingJSON "it takes longer, or waits until the server is less busy: the result will be stored, and the inventory status says when"
// @Failure     403 {object} deniedJSON "missing inventory:refresh"
// @Failure     404 {object} errorJSON
// @Failure     409 {object} errorJSON "collector missing, or collection disabled by policy"
// @Failure     429 {object} errorJSON "rate limited"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/hosts/{hid}/package-audit/refresh [post]
func (h *HostsHandler) RefreshHostPackageAudit(c *gin.Context) {
	res, err := h.ops.RefreshHostPackageAudit.Do(c.Request.Context(), restCaller(c),
		&operations.RefreshRequest{HostTarget: restHostTarget(c)})
	writeInventoryResult(c, res, err)
}

// CheckHostPackageFiles handles POST /projects/:pid/hosts/:hid/package-audit/check-files.
//
// @Summary     Compare the host's programs and libraries with their packages now
// @Description Has the package manager read every installed file, which can take
// @Description minutes, and stores which programs and libraries differ, as items of the types
// @Description file_check and changed_file. They stay until the next check. A check that
// @Description fails or takes over 4 minutes stores nothing. It goes on when the client leaves. Rate limited.
// @ID          check_host_package_files
// @Tags        inventory
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       hid path string true "Host ID"
// @Success     200 {object} operations.PackageFileCheck
// @Success     202 {object} stillReadingJSON "it takes longer, or waits until the server is less busy: the result will be stored, and the inventory status says when"
// @Failure     403 {object} deniedJSON "missing inventory:refresh"
// @Failure     404 {object} errorJSON
// @Failure     409 {object} errorJSON "nothing collected yet, plugin missing or too old, a check is running, or collection disabled by policy"
// @Failure     429 {object} errorJSON "rate limited"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/hosts/{hid}/package-audit/check-files [post]
func (h *HostsHandler) CheckHostPackageFiles(c *gin.Context) {
	res, err := h.ops.CheckHostPackageFiles.Do(c.Request.Context(), restCaller(c),
		&operations.RefreshRequest{HostTarget: restHostTarget(c)})
	writeInventoryResult(c, res, err)
}
