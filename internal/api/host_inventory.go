package api

import (
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/inventory"
	"github.com/WangYihang/Platypus/internal/operations"
)

// System plugins that collect host environment variables, user command
// history, the SSH audit and login events. Reconciled onto every Linux
// host (mandatory list) and invoked automatically after each agent connect.
const (
	SysEnvPluginID             = inventory.EnvPluginID
	SysCommandHistoryPluginID  = inventory.HistoryPluginID
	SysSSHAuditPluginID        = inventory.SSHAuditPluginID
	SysLoginsPluginID          = inventory.AuthEventsPluginID
	SysAutostartPluginID       = inventory.AutostartPluginID
	SysContainersPluginID      = inventory.ContainersPluginID
	SysCredentialFilesPluginID = inventory.CredentialFilesPluginID
	SysNetSecurityPluginID     = inventory.NetworkSecurityPluginID
)

// ---------- HTTP handlers: thin adapters over internal/operations ----------

// writeInventoryError writes an inventory operation error as
// {"error": msg}; a missing permission adds "permission" so the UI can
// say which one.
func writeInventoryError(c *gin.Context, err error) {
	body := gin.H{"error": err.Error()}
	if p := authz.PermissionOf(err); p != "" {
		body["permission"] = string(p)
	}
	c.JSON(operations.HTTPStatus(err), body)
}

// GetHostEnvironment handles GET /projects/:pid/hosts/:hid/env.
//
// @Summary     Host environment snapshot
// @Description The host's stored environment-variable snapshot, redacted for the
// @Description caller. Values are masked unless the caller holds inventory:secrets
// @Description and the host's policy is not "masked"; redaction reports which rule
// @Description applied.
// @Tags        inventory
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       hid path string true "Host ID"
// @Success     200 {object} operations.HostEnvironmentResult
// @Failure     403 {object} map[string]string "missing inventory:read"
// @Failure     404 {object} map[string]string
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/hosts/{hid}/env [get]
func (h *HostsHandler) GetHostEnvironment(c *gin.Context) {
	res, err := h.ops.GetHostEnvironment.Do(c.Request.Context(), restCaller(c),
		&operations.HostEnvironmentRequest{HostTarget: restHostTarget(c)})
	if err != nil {
		writeInventoryError(c, err)
		return
	}
	writeInventoryJSON(c, res)
}

// GetHostEnvironmentSummary handles GET /projects/:pid/hosts/:hid/env/summary.
//
// @Summary     Host environment summary
// @Description The host's stored environment snapshot without any variable value:
// @Description collection time, counts, collector errors, and the processes (command
// @Description lines masked under the host's policy) and environment files with their
// @Description number of variables. The same view as the MCP tool of the same name.
// @Tags        inventory
// @Produce     json
// @Param       pid   path  string true  "Project ID"
// @Param       hid   path  string true  "Host ID"
// @Param       limit query int    false "Rows of each list (default: all)"
// @Success     200 {object} operations.HostEnvironmentSummary
// @Failure     403 {object} map[string]string "missing inventory:read"
// @Failure     404 {object} map[string]string
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/hosts/{hid}/env/summary [get]
func (h *HostsHandler) GetHostEnvironmentSummary(c *gin.Context) {
	res, err := h.ops.GetHostEnvironmentSummary.Do(c.Request.Context(), restCaller(c), &operations.HostEnvironmentSummaryRequest{
		HostTarget: restHostTarget(c), Limit: parsePositiveInt(c.Query("limit"), 0),
	})
	if err != nil {
		writeInventoryError(c, err)
		return
	}
	writeInventoryJSON(c, res)
}

// RefreshHostEnvironment handles POST /projects/:pid/hosts/:hid/env/refresh.
//
// @Summary     Collect the host environment now
// @Description Runs the environment collector on the host and returns the fresh
// @Description snapshot, redacted for the caller. Rate limited.
// @Tags        inventory
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       hid path string true "Host ID"
// @Success     200 {object} operations.HostEnvironmentResult
// @Failure     403 {object} map[string]string "missing inventory:refresh"
// @Failure     404 {object} map[string]string
// @Failure     429 {object} map[string]string "rate limited"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/hosts/{hid}/env/refresh [post]
func (h *HostsHandler) RefreshHostEnvironment(c *gin.Context) {
	res, err := h.ops.RefreshHostEnvironment.Do(c.Request.Context(), restCaller(c),
		&operations.RefreshRequest{HostTarget: restHostTarget(c)})
	if err != nil {
		writeInventoryError(c, err)
		return
	}
	writeInventoryJSON(c, res)
}

// ListHostCommandHistory handles GET /projects/:pid/hosts/:hid/command-history.
//
// @Summary     Host command history
// @Description One page of the command history recorded on the host, newest first,
// @Description redacted under the host's policy. Filter by user, shell or substring.
// @Tags        inventory
// @Produce     json
// @Param       pid    path  string true  "Project ID"
// @Param       hid    path  string true  "Host ID"
// @Param       user   query string false "Only this user's history"
// @Param       shell  query string false "Only this shell"
// @Param       q      query string false "Match a command substring"
// @Param       offset query int    false "Rows to skip (default 0)"
// @Param       limit  query int    false "Max rows (default 200)"
// @Success     200 {object} operations.CommandHistoryResult
// @Failure     403 {object} map[string]string "missing inventory:history"
// @Failure     404 {object} map[string]string
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/hosts/{hid}/command-history [get]
func (h *HostsHandler) ListHostCommandHistory(c *gin.Context) {
	res, err := h.ops.ListCommandHistory.Do(c.Request.Context(), restCaller(c), &operations.CommandHistoryRequest{
		HostTarget: restHostTarget(c),
		User:       c.Query("user"),
		Shell:      c.Query("shell"),
		Query:      c.Query("q"),
		Offset:     parsePositiveInt(c.Query("offset"), 0),
		Limit:      parsePositiveInt(c.Query("limit"), 200),
	})
	if err != nil {
		writeInventoryError(c, err)
		return
	}
	writeInventoryJSON(c, res)
}

func parsePositiveInt(raw string, fallback int) int {
	if raw == "" {
		return fallback
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 0 {
		return fallback
	}
	return n
}

// RefreshHostCommandHistory handles
// POST /projects/:pid/hosts/:hid/command-history/refresh.
//
// @Summary     Collect the host command history now
// @Description Runs the command-history collector on the host and reports how many
// @Description entries were recorded. Rate limited.
// @Tags        inventory
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       hid path string true "Host ID"
// @Success     200 {object} operations.RefreshHistoryResult
// @Failure     403 {object} map[string]string "missing inventory:refresh"
// @Failure     404 {object} map[string]string
// @Failure     429 {object} map[string]string "rate limited"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/hosts/{hid}/command-history/refresh [post]
func (h *HostsHandler) RefreshHostCommandHistory(c *gin.Context) {
	res, err := h.ops.RefreshCommandHistory.Do(c.Request.Context(), restCaller(c),
		&operations.RefreshRequest{HostTarget: restHostTarget(c)})
	if err != nil {
		writeInventoryError(c, err)
		return
	}
	c.JSON(http.StatusOK, res)
}

// inventoryPolicyTarget is the policy a route names: the project's on
// /projects/:pid/inventory/policy, a host's on
// /projects/:pid/hosts/:hid/inventory/policy.
func inventoryPolicyTarget(c *gin.Context) operations.InventoryPolicyRequest {
	return operations.InventoryPolicyRequest{Project: c.Param("pid"), HostID: c.Param("hid")}
}

// GetInventoryPolicy handles GET .../inventory/policy.
//
// @Summary     Inventory policy in effect
// @Description The inventory collection policy in effect, at the project level or,
// @Description when the path names a host, that host's. Reports whether the value
// @Description is inherited and the default redact patterns.
// @Tags        inventory
// @Produce     json
// @Param       pid path string true  "Project ID"
// @Param       hid path string true "Host ID (host-scoped route only)"
// @Success     200 {object} operations.InventoryPolicyView
// @Failure     403 {object} map[string]string "missing inventory:read"
// @Failure     404 {object} map[string]string
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/inventory/policy [get]
// @Router      /api/v1/projects/{pid}/hosts/{hid}/inventory/policy [get]
func (h *HostsHandler) GetInventoryPolicy(c *gin.Context) {
	req := inventoryPolicyTarget(c)
	res, err := h.ops.GetInventoryPolicy.Do(c.Request.Context(), restCaller(c), &req)
	if err != nil {
		writeInventoryError(c, err)
		return
	}
	c.JSON(http.StatusOK, res)
}

// PutInventoryPolicy handles PUT .../inventory/policy with
// {"mode": "full"|"masked"|"disabled", "redact_patterns": [...]} or
// {"inherit": true}.
//
// @Summary     Set the inventory policy
// @Description Replaces the project's inventory policy, or a host's when the path
// @Description names one. {"inherit": true} removes the row so it falls back to the
// @Description project (or the default). Needs inventory:policy.
// @Tags        inventory
// @Accept      json
// @Produce     json
// @Param       pid  path string                              true  "Project ID"
// @Param       hid  path string                              true  "Host ID (host-scoped route only)"
// @Param       body body operations.SetInventoryPolicyRequest true "New policy"
// @Success     200 {object} operations.InventoryPolicyView
// @Failure     400 {object} map[string]string "invalid body"
// @Failure     403 {object} map[string]string "missing inventory:policy"
// @Failure     404 {object} map[string]string
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/inventory/policy [put]
// @Router      /api/v1/projects/{pid}/hosts/{hid}/inventory/policy [put]
func (h *HostsHandler) PutInventoryPolicy(c *gin.Context) {
	var req operations.SetInventoryPolicyRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid body: " + err.Error()})
		return
	}
	req.InventoryPolicyRequest = inventoryPolicyTarget(c)
	res, err := h.ops.SetInventoryPolicy.Do(c.Request.Context(), restCaller(c), &req)
	if err != nil {
		writeInventoryError(c, err)
		return
	}
	c.JSON(http.StatusOK, res)
}

// GetInventoryStatus handles GET /projects/:pid/hosts/:hid/inventory/status.
//
// @Summary     Host inventory collection status
// @Description Per-kind collection status for the host: whether automatic collection
// @Description is on, the last attempt and success, the next scheduled run, and any
// @Description collector held back because the agent is too old.
// @Tags        inventory
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       hid path string true "Host ID"
// @Success     200 {object} operations.InventoryStatusResult
// @Failure     403 {object} map[string]string "missing inventory:read"
// @Failure     404 {object} map[string]string
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/hosts/{hid}/inventory/status [get]
func (h *HostsHandler) GetInventoryStatus(c *gin.Context) {
	res, err := h.ops.GetInventoryStatus.Do(c.Request.Context(), restCaller(c),
		&operations.InventoryStatusRequest{HostTarget: restHostTarget(c)})
	if err != nil {
		writeInventoryError(c, err)
		return
	}
	c.JSON(http.StatusOK, res)
}

// registerInventoryRoutes mounts the host inventory routes. They carry
// authentication only: each is an operation that declares its
// permission (inventory:*) and is authorized by internal/authz.
func registerInventoryRoutes(engine *gin.Engine, h *HostsHandler, rbac *RBAC) {
	g := engine.Group("/api/v1/projects/:pid")
	g.Use(rbac.RequireAuth())
	g.GET("/inventory/policy", h.GetInventoryPolicy)
	g.PUT("/inventory/policy", h.PutInventoryPolicy)
	g.GET("/hosts/:hid/env", h.GetHostEnvironment)
	g.GET("/hosts/:hid/env/summary", h.GetHostEnvironmentSummary)
	g.POST("/hosts/:hid/env/refresh", h.RefreshHostEnvironment)
	g.GET("/hosts/:hid/command-history", h.ListHostCommandHistory)
	g.POST("/hosts/:hid/command-history/refresh", h.RefreshHostCommandHistory)
	g.GET("/hosts/:hid/inventory/policy", h.GetInventoryPolicy)
	g.PUT("/hosts/:hid/inventory/policy", h.PutInventoryPolicy)
	g.GET("/hosts/:hid/inventory/status", h.GetInventoryStatus)
	registerHostReportRoutes(g, h)
	registerInventorySearchRoutes(g, h)
	registerInventoryCompareRoutes(g, h)
	registerSSHAuditRoutes(g, h)
	registerAutostartRoutes(g, h)
	registerContainersRoutes(g, h)
	registerCredentialFilesRoutes(g, h)
	registerNetworkSecurityRoutes(g, h)
	registerAuthEventRoutes(g, h)
}
