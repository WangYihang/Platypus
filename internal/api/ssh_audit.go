package api

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/operations"
)

// SSH audit routes: thin adapters over the SSH audit operations.

func registerSSHAuditRoutes(g *gin.RouterGroup, h *HostsHandler) {
	g.GET("/hosts/:hid/ssh-audit", h.GetHostSSHAudit)
	g.POST("/hosts/:hid/ssh-audit/refresh", h.RefreshHostSSHAudit)
	g.GET("/hosts/:hid/ssh-keys", h.ListHostSSHKeys)
	g.GET("/inventory/ssh-keys/search", h.SearchSSHKeys)
}

// stillReadingJSON is the 202 body of a collection that takes longer.
type stillReadingJSON struct {
	Reading *operations.StillReading `json:"reading"`
}

// writeInventoryResult answers an inventory operation.
func writeInventoryResult(c *gin.Context, res any, err error) {
	if on, ok := errors.AsType[*operations.StillReading](err); ok {
		c.JSON(http.StatusAccepted, stillReadingJSON{on})
		return
	}
	if err != nil {
		writeError(c, err)
		return
	}
	writeInventoryJSON(c, res)
}

// GetHostSSHAudit handles GET /projects/:pid/hosts/:hid/ssh-audit.
//
// @Summary     Host SSH audit
// @Description The host's stored SSH audit: the sshd configuration, the findings, and
// @Description the accounts with the state of their ~/.ssh. Accounts are paged; the
// @Description rest comes with the first page only. incomplete and
// @Description incomplete_reasons say what the collection did not cover. Commands in
// @Description the configuration are masked unless the caller holds
// @Description inventory:secrets.
// @ID          get_host_ssh_audit
// @Tags        inventory
// @Produce     json
// @Param       pid    path  string true  "Project ID"
// @Param       hid    path  string true  "Host ID"
// @Param       limit  query int    false "Accounts per page (default 50, max 200)"
// @Param       cursor query string false "next_cursor of the previous page"
// @Success     200 {object} operations.HostSSHAudit
// @Failure     400 {object} errorJSON "invalid limit or cursor"
// @Failure     403 {object} deniedJSON "missing inventory:read"
// @Failure     404 {object} errorJSON
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/hosts/{hid}/ssh-audit [get]
func (h *HostsHandler) GetHostSSHAudit(c *gin.Context) {
	res, err := h.ops.GetHostSSHAudit.Do(c.Request.Context(), restCaller(c),
		&operations.HostSSHAuditRequest{HostTarget: restHostTarget(c), ListPage: listPage(c)})
	writeInventoryResult(c, res, err)
}

// RefreshHostSSHAudit handles POST /projects/:pid/hosts/:hid/ssh-audit/refresh.
//
// @Summary     Collect the host SSH audit now
// @Description Runs the SSH collector on the host, stores the audit and answers with
// @Description its counts, the number of findings by severity and what could not be
// @Description read. Rate limited.
// @ID          refresh_host_ssh_audit
// @Tags        inventory
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       hid path string true "Host ID"
// @Success     200 {object} operations.SSHAuditRefreshed
// @Success     202 {object} stillReadingJSON "it takes longer, or waits until the server is less busy: the result will be stored, and the inventory status says when"
// @Failure     403 {object} deniedJSON "missing inventory:refresh"
// @Failure     404 {object} errorJSON
// @Failure     409 {object} errorJSON "collector missing, or collection disabled by policy"
// @Failure     429 {object} errorJSON "rate limited"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/hosts/{hid}/ssh-audit/refresh [post]
func (h *HostsHandler) RefreshHostSSHAudit(c *gin.Context) {
	res, err := h.ops.RefreshHostSSHAudit.Do(c.Request.Context(), restCaller(c),
		&operations.RefreshRequest{HostTarget: restHostTarget(c)})
	writeInventoryResult(c, res, err)
}

// ListHostSSHKeys handles GET /projects/:pid/hosts/:hid/ssh-keys.
//
// @Summary     Host SSH keys
// @Description One page of the public keys of the host's SSH audit: its own host keys,
// @Description then the authorized keys by user. Values of options such as command=
// @Description are masked unless the caller holds inventory:secrets.
// @ID          list_host_ssh_keys
// @Tags        inventory
// @Produce     json
// @Param       pid    path  string true  "Project ID"
// @Param       hid    path  string true  "Host ID"
// @Param       kind   query string false "authorized | host"
// @Param       user   query string false "Only this user's authorized keys"
// @Param       limit  query int    false "Keys per page (default 50, max 200)"
// @Param       cursor query string false "next_cursor of the previous page"
// @Success     200 {object} operations.HostSSHKeys
// @Failure     400 {object} errorJSON "invalid kind, limit or cursor"
// @Failure     403 {object} deniedJSON "missing inventory:read"
// @Failure     404 {object} errorJSON
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/hosts/{hid}/ssh-keys [get]
func (h *HostsHandler) ListHostSSHKeys(c *gin.Context) {
	res, err := h.ops.ListHostSSHKeys.Do(c.Request.Context(), restCaller(c), &operations.HostSSHKeysRequest{
		HostTarget: restHostTarget(c), Kind: c.Query("kind"), User: c.Query("user"), ListPage: listPage(c),
	})
	writeInventoryResult(c, res, err)
}

// SearchSSHKeys handles GET /projects/:pid/inventory/ssh-keys/search.
//
// @Summary     Search SSH keys across a project
// @Description Every place a key is in over the project's hosts that are not archived,
// @Description by fingerprint or comment, or without either every key, as of each
// @Description host's last collection. Option values are masked as in the per-host list.
// @ID          search_ssh_keys
// @Tags        inventory
// @Produce     json
// @Param       pid         path  string true  "Project ID"
// @Param       fingerprint query string false "Exact SHA256 fingerprint"
// @Param       comment     query string false "Substring of the key's comment"
// @Param       kind        query string false "authorized | host"
// @Param       limit       query int    false "Keys per page (default 50, max 200)"
// @Param       cursor      query string false "next_cursor of the previous page"
// @Success     200 {object} operations.SSHKeySearchResult
// @Failure     400 {object} errorJSON "invalid kind, limit or cursor"
// @Failure     403 {object} deniedJSON "missing inventory:read"
// @Failure     404 {object} errorJSON "no such project"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/inventory/ssh-keys/search [get]
func (h *HostsHandler) SearchSSHKeys(c *gin.Context) {
	res, err := h.ops.SearchSSHKeys.Do(c.Request.Context(), restCaller(c), &operations.SSHKeySearchRequest{
		Project: c.Param("pid"), Fingerprint: c.Query("fingerprint"), Comment: c.Query("comment"),
		Kind: c.Query("kind"), ListPage: listPage(c),
	})
	writeInventoryResult(c, res, err)
}
