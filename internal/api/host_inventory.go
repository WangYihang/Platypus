package api

import (
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/inventory"
	"github.com/WangYihang/Platypus/internal/operations"
)

// System plugins that collect host environment variables and user
// command history. Reconciled onto every Linux host (mandatory list)
// and invoked automatically after each agent connect.
const (
	SysEnvPluginID            = inventory.EnvPluginID
	SysCommandHistoryPluginID = inventory.HistoryPluginID
)

// collectHostInventory runs both inventory collectors after a link
// connect, unless the host's policy disables collection.
func (h *AgentLinkHandler) collectHostInventory(agentID, projectID string) {
	inventory.CollectOnConnect(h.db, h.svc, agentID, projectID)
}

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
func (h *HostsHandler) GetHostEnvironment(c *gin.Context) {
	res, err := h.ops.GetHostEnvironment.Do(c.Request.Context(), restCaller(c),
		&operations.HostEnvironmentRequest{HostTarget: restHostTarget(c)})
	if err != nil {
		writeInventoryError(c, err)
		return
	}
	writeInventoryJSON(c, res)
}

// RefreshHostEnvironment handles POST /projects/:pid/hosts/:hid/env/refresh.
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
	g.POST("/hosts/:hid/env/refresh", h.RefreshHostEnvironment)
	g.GET("/hosts/:hid/command-history", h.ListHostCommandHistory)
	g.POST("/hosts/:hid/command-history/refresh", h.RefreshHostCommandHistory)
	g.GET("/hosts/:hid/inventory/policy", h.GetInventoryPolicy)
	g.PUT("/hosts/:hid/inventory/policy", h.PutInventoryPolicy)
	g.GET("/hosts/:hid/inventory/status", h.GetInventoryStatus)
	registerInventorySearchRoutes(g, h)
}
