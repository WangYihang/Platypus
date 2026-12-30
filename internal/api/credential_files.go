package api

import (
	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/operations"
)

// Credential file routes: thin adapters over the operations of
// ops_audits.go.

func registerCredentialFilesRoutes(g *gin.RouterGroup, h *HostsHandler) {
	g.GET("/hosts/:hid/credential-files", h.GetHostCredentialFiles)
	g.GET("/hosts/:hid/credential-files/files", h.ListHostCredentialFiles)
	g.POST("/hosts/:hid/credential-files/refresh", h.RefreshHostCredentialFiles)
}

// auditItemsRequest reads the filters of a list of audit items.
func auditItemsRequest(c *gin.Context) *operations.AuditItemsRequest {
	return &operations.AuditItemsRequest{
		HostTarget: restHostTarget(c), Types: c.QueryArray("type"), User: c.Query("user"), Flag: c.Query("flag"),
		Flagged: c.Query("flagged") == "true", Query: c.Query("q"), ListPage: listPage(c),
	}
}

// GetHostCredentialFiles handles GET /projects/:pid/hosts/:hid/credential-files.
//
// @Summary     Host credential files
// @Description What the last collection of the host's credential files covers: the number
// @Description of files by kind, the findings about who can read or change them, and what
// @Description could not be looked at. Files are recognised by their path and never opened.
// @Description incomplete and incomplete_reasons say what the collection did not cover.
// @ID          get_host_credential_files
// @Tags        inventory
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       hid path string true "Host ID"
// @Success     200 {object} operations.HostAudit
// @Failure     403 {object} deniedJSON "missing inventory:read"
// @Failure     404 {object} errorJSON
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/hosts/{hid}/credential-files [get]
func (h *HostsHandler) GetHostCredentialFiles(c *gin.Context) {
	res, err := h.ops.GetHostCredentialFiles.Do(c.Request.Context(), restCaller(c),
		&operations.HostAuditRequest{HostTarget: restHostTarget(c)})
	writeInventoryResult(c, res, err)
}

// ListHostCredentialFiles handles GET /projects/:pid/hosts/:hid/credential-files/files.
//
// @Summary     Files that hold credentials
// @Description One page of the files that tools keep credentials in, in the homes and in the
// @Description system: path, owner, mode, size, time and flags for who can get at them. The
// @Description server has no content of them.
// @ID          list_host_credential_files
// @Tags        inventory
// @Produce     json
// @Param       pid     path  string true  "Project ID"
// @Param       hid     path  string true  "Host ID"
// @Param       type    query []string false "cloud | cluster | registry | git | database | gpg | mail | tls_key | network | env_file; may be repeated" collectionFormat(multi)
// @Param       user    query string false "Exact name of the user whose home it is in"
// @Param       flag    query string false "Only files with this flag, e.g. readable_by_everyone"
// @Param       flagged query bool   false "Only files with any flag"
// @Param       q       query string false "Substring of the path or the user"
// @Param       limit   query int    false "Files per page (default 50, max 200)"
// @Param       cursor  query string false "next_cursor of the previous page"
// @Success     200 {object} operations.AuditItems[credentialfiles.File]
// @Failure     400 {object} errorJSON "invalid filter, limit or cursor"
// @Failure     403 {object} deniedJSON "missing inventory:read"
// @Failure     404 {object} errorJSON
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/hosts/{hid}/credential-files/files [get]
func (h *HostsHandler) ListHostCredentialFiles(c *gin.Context) {
	res, err := h.ops.ListHostCredentialFiles.Do(c.Request.Context(), restCaller(c), auditItemsRequest(c))
	writeInventoryResult(c, res, err)
}

// RefreshHostCredentialFiles handles POST /projects/:pid/hosts/:hid/credential-files/refresh.
//
// @Summary     Look for the host's credential files now
// @Description Runs the collector on the host, stores the result and answers with the number
// @Description of files, the number of findings by severity and what could not be looked at.
// @Description Rate limited.
// @ID          refresh_host_credential_files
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
// @Router      /api/v1/projects/{pid}/hosts/{hid}/credential-files/refresh [post]
func (h *HostsHandler) RefreshHostCredentialFiles(c *gin.Context) {
	res, err := h.ops.RefreshHostCredentialFiles.Do(c.Request.Context(), restCaller(c),
		&operations.RefreshRequest{HostTarget: restHostTarget(c)})
	writeInventoryResult(c, res, err)
}
