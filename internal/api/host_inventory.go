package api

import (
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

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
	SysPkgAuditPluginID        = inventory.PackageAuditPluginID
	SysPkgAuditWindowsPluginID = inventory.PackageAuditWindowsPluginID
	SysHardwarePluginID        = inventory.HardwarePluginID
	SysDevtoolsPluginID        = inventory.DeveloperToolsPluginID
	SysGitReposPluginID        = inventory.GitRepositoriesPluginID
)

// ---------- HTTP handlers: thin adapters over internal/operations ----------

// GetHostEnvironment handles GET /projects/:pid/hosts/:hid/env.
//
// @Summary     Host environment snapshot
// @Description The host's stored environment-variable snapshot, redacted for the
// @Description caller. Values are masked unless the caller holds inventory:secrets
// @Description and the host's policy is not "masked"; redaction reports which rule
// @Description applied.
// @ID          get_host_environment
// @Tags        inventory
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       hid path string true "Host ID"
// @Success     200 {object} operations.HostEnvironmentResult
// @Failure     403 {object} deniedJSON "missing inventory:read"
// @Failure     404 {object} errorJSON
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/hosts/{hid}/env [get]
func (h *HostsHandler) GetHostEnvironment(c *gin.Context) {
	res, err := h.ops.GetHostEnvironment.Do(c.Request.Context(), restCaller(c),
		&operations.HostEnvironmentRequest{HostTarget: restHostTarget(c)})
	if err != nil {
		writeError(c, err)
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
// @ID          get_host_environment_summary
// @Tags        inventory
// @Produce     json
// @Param       pid   path  string true  "Project ID"
// @Param       hid   path  string true  "Host ID"
// @Param       limit query int    false "Rows of each list (default: all)"
// @Success     200 {object} operations.HostEnvironmentSummary
// @Failure     403 {object} deniedJSON "missing inventory:read"
// @Failure     404 {object} errorJSON
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/hosts/{hid}/env/summary [get]
func (h *HostsHandler) GetHostEnvironmentSummary(c *gin.Context) {
	res, err := h.ops.GetHostEnvironmentSummary.Do(c.Request.Context(), restCaller(c), &operations.HostEnvironmentSummaryRequest{
		HostTarget: restHostTarget(c), Limit: parsePositiveInt(c.Query("limit"), 0),
	})
	if err != nil {
		writeError(c, err)
		return
	}
	writeInventoryJSON(c, res)
}

// RefreshHostEnvironment handles POST /projects/:pid/hosts/:hid/env/refresh.
//
// @Summary     Collect the host environment now
// @Description Runs the environment collector on the host and returns the fresh
// @Description snapshot, redacted for the caller. Rate limited.
// @ID          refresh_host_environment
// @Tags        inventory
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       hid path string true "Host ID"
// @Success     200 {object} operations.HostEnvironmentResult
// @Success     202 {object} stillReadingJSON "it takes longer, or waits until the server is less busy: the result will be stored, and the inventory status says when"
// @Failure     403 {object} deniedJSON "missing inventory:refresh"
// @Failure     404 {object} errorJSON
// @Failure     429 {object} errorJSON "rate limited"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/hosts/{hid}/env/refresh [post]
func (h *HostsHandler) RefreshHostEnvironment(c *gin.Context) {
	res, err := h.ops.RefreshHostEnvironment.Do(c.Request.Context(), restCaller(c),
		&operations.RefreshRequest{HostTarget: restHostTarget(c)})
	if err != nil {
		writeError(c, err)
		return
	}
	writeInventoryJSON(c, res)
}

// ListHostCommandHistory handles GET /projects/:pid/hosts/:hid/command-history.
//
// @Summary     Host command history
// @Description One page of the command history recorded on the host, newest first,
// @Description redacted under the host's policy. Filter by user, shell or substring.
// @ID          list_command_history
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
// @Failure     403 {object} deniedJSON "missing inventory:history"
// @Failure     404 {object} errorJSON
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
		writeError(c, err)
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
// @ID          refresh_command_history
// @Tags        inventory
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       hid path string true "Host ID"
// @Success     200 {object} operations.RefreshHistoryResult
// @Success     202 {object} stillReadingJSON "it takes longer, or waits until the server is less busy: the result will be stored, and the inventory status says when"
// @Failure     403 {object} deniedJSON "missing inventory:refresh"
// @Failure     404 {object} errorJSON
// @Failure     429 {object} errorJSON "rate limited"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/hosts/{hid}/command-history/refresh [post]
func (h *HostsHandler) RefreshHostCommandHistory(c *gin.Context) {
	res, err := h.ops.RefreshCommandHistory.Do(c.Request.Context(), restCaller(c),
		&operations.RefreshRequest{HostTarget: restHostTarget(c)})
	if err != nil {
		writeError(c, err)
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
// @Description The project's inventory collection policy, whether it is inherited and
// @Description the default redact patterns.
// @ID          get_inventory_policy
// @Tags        inventory
// @Produce     json
// @Param       pid path string true  "Project ID"
// @Success     200 {object} operations.InventoryPolicyView
// @Failure     403 {object} deniedJSON "missing inventory:read"
// @Failure     404 {object} errorJSON
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/inventory/policy [get]
func (h *HostsHandler) GetInventoryPolicy(c *gin.Context) {
	req := inventoryPolicyTarget(c)
	res, err := h.ops.GetInventoryPolicy.Do(c.Request.Context(), restCaller(c), &req)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, res)
}

// GetHostInventoryPolicy is GetInventoryPolicy for the policy of one host.
//
// @Summary     Inventory policy in effect for a host
// @Description The host's inventory collection policy, whether it is inherited from the
// @Description project and the default redact patterns.
// @ID          get_host_inventory_policy
// @Tags        inventory
// @Produce     json
// @Param       pid path string true  "Project ID"
// @Param       hid path string true "Host ID"
// @Success     200 {object} operations.InventoryPolicyView
// @Failure     403 {object} deniedJSON "missing inventory:read"
// @Failure     404 {object} errorJSON
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/hosts/{hid}/inventory/policy [get]
func (h *HostsHandler) GetHostInventoryPolicy(c *gin.Context) { h.GetInventoryPolicy(c) }

// PutInventoryPolicy handles PUT .../inventory/policy with
// {"mode": "full"|"masked"|"disabled", "redact_patterns": [...]} or
// {"inherit": true}.
//
// @Summary     Set the inventory policy
// @Description Replaces the project's inventory policy. {"inherit": true} removes it, so
// @Description that the default applies. Needs inventory:policy.
// @ID          set_inventory_policy
// @Tags        inventory
// @Accept      json
// @Produce     json
// @Param       pid  path string                              true  "Project ID"
// @Param       body body operations.SetInventoryPolicyRequest true "New policy"
// @Success     200 {object} operations.InventoryPolicyView
// @Failure     400 {object} errorJSON "invalid body"
// @Failure     403 {object} deniedJSON "missing inventory:policy"
// @Failure     404 {object} errorJSON
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/inventory/policy [put]
func (h *HostsHandler) PutInventoryPolicy(c *gin.Context) {
	var req operations.SetInventoryPolicyRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		badRequest(c, "invalid body: %s", err)
		return
	}
	req.InventoryPolicyRequest = inventoryPolicyTarget(c)
	res, err := h.ops.SetInventoryPolicy.Do(c.Request.Context(), restCaller(c), &req)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, res)
}

// PutHostInventoryPolicy is PutInventoryPolicy for the policy of one host.
//
// @Summary     Set the inventory policy of a host
// @Description Replaces the host's inventory policy. {"inherit": true} removes it, so
// @Description that the project's applies. Needs inventory:policy.
// @ID          set_host_inventory_policy
// @Tags        inventory
// @Accept      json
// @Produce     json
// @Param       pid  path string                              true  "Project ID"
// @Param       hid  path string                              true  "Host ID"
// @Param       body body operations.SetInventoryPolicyRequest true "New policy"
// @Success     200 {object} operations.InventoryPolicyView
// @Failure     400 {object} errorJSON "invalid body"
// @Failure     403 {object} deniedJSON "missing inventory:policy"
// @Failure     404 {object} errorJSON
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/hosts/{hid}/inventory/policy [put]
func (h *HostsHandler) PutHostInventoryPolicy(c *gin.Context) { h.PutInventoryPolicy(c) }

// GetInventoryStatus handles GET /projects/:pid/hosts/:hid/inventory/status.
//
// @Summary     Host inventory collection status
// @Description Per-kind collection status for the host: whether automatic collection
// @Description is on, the last attempt and success, the next scheduled run, and any
// @Description collector held back because the agent is too old.
// @ID          get_inventory_status
// @Tags        inventory
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       hid path string true "Host ID"
// @Success     200 {object} operations.InventoryStatusResult
// @Failure     403 {object} deniedJSON "missing inventory:read"
// @Failure     404 {object} errorJSON
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/hosts/{hid}/inventory/status [get]
func (h *HostsHandler) GetInventoryStatus(c *gin.Context) {
	res, err := h.ops.GetInventoryStatus.Do(c.Request.Context(), restCaller(c),
		&operations.InventoryStatusRequest{HostTarget: restHostTarget(c)})
	if err != nil {
		writeError(c, err)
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
	g.GET("/hosts/:hid/inventory/policy", h.GetHostInventoryPolicy)
	g.PUT("/hosts/:hid/inventory/policy", h.PutHostInventoryPolicy)
	g.GET("/hosts/:hid/inventory/status", h.GetInventoryStatus)
	g.GET("/hosts/:hid/metrics", h.GetHostMetrics)
	g.GET("/hosts/:hid/disk-space", h.GetHostDiskSpace)
	g.POST("/hosts/:hid/disk-space/search", h.SearchHostDiskSpace)
	g.POST("/logs/search", h.SearchLogs)
	registerHostReportRoutes(g, h)
	registerInventorySearchRoutes(g, h)
	registerInventoryCompareRoutes(g, h)
	registerSSHAuditRoutes(g, h)
	registerAutostartRoutes(g, h)
	registerContainersRoutes(g, h)
	registerCredentialFilesRoutes(g, h)
	registerNetworkSecurityRoutes(g, h)
	registerPackageAuditRoutes(g, h)
	g.GET("/hosts/:hid/listeners", h.ListHostListeners)
	registerHardwareRoutes(g, h)
	registerServicesRoutes(g, h)
	registerBackupsRoutes(g, h)
	registerDeveloperToolsRoutes(g, h)
	registerInventoryChangesRoutes(g, h)
	registerFileIntegrityRoutes(g, h)
	g.GET("/hosts/:hid/timeline", h.ListHostTimeline)
	registerGitRepositoriesRoutes(g, h)
	registerNetworkMachinesRoutes(g, h)
	registerProblemsRoutes(g, h)
	g.GET("/host_work", h.ListHostWork)
	registerVulnerabilitiesRoutes(g, h)
	registerAuthEventRoutes(g, h)
}
