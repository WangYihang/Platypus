package api

import (
	"context"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/operations"
)

// Plugin upgrade and rollback (#475): REST adapters over the
// plugin_updates, plugin_upgrade_preview, upgrade_plugin and
// bulk_upgrade_plugin operations. Upgrades fetch the target version
// from the marketplace; a rollback is an upgrade to an older version.

// scopeChangeJSON is the 409 body of an install or upgrade whose scope
// change needs approval: send confirm_scope_change (and, to approve
// exactly this change, scope_digest = scope_change.digest).
type scopeChangeJSON struct {
	Error       string                  `json:"error"`
	Code        string                  `json:"code"` // scope_change_needs_approval
	PluginID    string                  `json:"plugin_id"`
	Version     string                  `json:"version"`
	ScopeChange *operations.ScopeChange `json:"scope_change"`
}

// pluginUpgradePreviewRequest is the POST body of an upgrade preview.
type pluginUpgradePreviewRequest struct {
	Version string `json:"version" binding:"required"`
	// GrantedCapabilities are families to grant beyond the installed
	// grant the new version still requests.
	GrantedCapabilities []string `json:"granted_capabilities,omitempty"`
}

// pluginUpgradeRequest is the POST body of an upgrade.
type pluginUpgradeRequest struct {
	Version             string   `json:"version" binding:"required"`
	GrantedCapabilities []string `json:"granted_capabilities,omitempty"`
	scopeApprovalJSON
}

// pluginUpgradeResponse is an upgrade's progression and the change it made.
type pluginUpgradeResponse struct {
	installResponse
	FromVersion string                  `json:"from_version"`
	ScopeChange *operations.ScopeChange `json:"scope_change"`
}

// bulkPluginUpgradeRequest is the POST body of a bulk upgrade.
type bulkPluginUpgradeRequest struct {
	AgentIDs []string `json:"agent_ids" binding:"required"`
	// Selector is how the caller chose agent_ids; recorded only.
	Selector            string   `json:"selector,omitempty"`
	PluginID            string   `json:"plugin_id" binding:"required"`
	Version             string   `json:"version" binding:"required"`
	GrantedCapabilities []string `json:"granted_capabilities,omitempty"`
	// confirm_scope_change needs scope_digest: it approves the agents
	// whose change has that digest.
	scopeApprovalJSON
	// Async answers 202 with the stored bulk task at once instead of
	// waiting for the agents.
	Async bool `json:"async,omitempty"`
}

// marketplaceResolver fetches pluginID@version from the marketplace.
func (h *AgentPluginsHandler) marketplaceResolver(pluginID, version string) func(context.Context) (*operations.PluginBuild, error) {
	return func(ctx context.Context) (*operations.PluginBuild, error) {
		return h.marketplaceBuildFrom(ctx, &installMarketplaceRequest{PluginID: pluginID, Version: version})
	}
}

// UpgradePreview handles
// POST /api/v1/projects/:pid/agents/:agent_id/plugins/:plugin_id/upgrade_preview.
//
// @Summary     Preview a plugin upgrade or rollback
// @Description Fetches the version from the marketplace and compares it with the plugin
// @Description the agent runs now (a live list): the scope change over the grant the
// @Description upgrade would keep (granted families the new version still requests, plus
// @Description granted_capabilities), whether it needs approval, the publisher key's status
// @Description and whether the agent can run it. An older version previews a rollback. An
// @Description agent that does not report declared scopes gives scope_change.known false.
// @Tags        plugins
// @Accept      json
// @Produce     json
// @Param       pid       path string                true "Project ID"
// @Param       agent_id  path string                true "Agent ID"
// @Param       plugin_id path string                true "Plugin ID"
// @Param       body      body pluginUpgradePreviewRequest true "Target version"
// @Success     200 {object} operations.PluginUpgradePreview
// @Failure     400 {object} map[string]string "invalid body, or granted_capabilities the version does not request"
// @Failure     403 {object} map[string]string "no plugins:read"
// @Failure     404 {object} map[string]string "no such marketplace version, or the plugin is not installed on the agent"
// @Failure     502 {object} map[string]string
// @Failure     503 {object} map[string]string "agent offline or no marketplace"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/agents/{agent_id}/plugins/{plugin_id}/upgrade_preview [post]
func (h *AgentPluginsHandler) UpgradePreview(c *gin.Context) {
	var body pluginUpgradePreviewRequest
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	pluginID := c.Param("plugin_id")
	res, err := h.ops.PluginUpgradePreview.Do(c.Request.Context(), restCaller(c), &operations.PluginUpgradePreviewRequest{
		HostTarget: restAgentTarget(c), PluginID: pluginID, Version: body.Version,
		GrantedCapabilities: body.GrantedCapabilities, Resolve: h.marketplaceResolver(pluginID, body.Version),
	})
	if err != nil {
		writePluginError(c, err)
		return
	}
	c.JSON(http.StatusOK, res)
}

// Upgrade handles
// POST /api/v1/projects/:pid/agents/:agent_id/plugins/:plugin_id/upgrade.
//
// @Summary     Upgrade or roll back a plugin
// @Description Installs another marketplace version of a plugin the agent has, keeping
// @Description its grant: granted families the new version still requests, plus
// @Description granted_capabilities. The publisher key is vetted as for an install. A
// @Description version that widens what the plugin may do (a family granted, a path,
// @Description command or host added, another publisher key, or a change the agent cannot
// @Description describe) is refused with 409 scope_change_needs_approval unless
// @Description confirm_scope_change is true (and scope_digest, when sent, matches);
// @Description the system publisher's builds need no approval.
// @Tags        plugins
// @Accept      json
// @Produce     json
// @Param       pid       path string         true "Project ID"
// @Param       agent_id  path string         true "Agent ID"
// @Param       plugin_id path string         true "Plugin ID"
// @Param       body      body pluginUpgradeRequest true "Target version and approval"
// @Success     200 {object} pluginUpgradeResponse
// @Success     202 {object} pluginUpgradeResponse "outcome unknown: the progress stream ended early"
// @Failure     400 {object} map[string]string
// @Failure     403 {object} map[string]string "no plugins:manage"
// @Failure     404 {object} map[string]string "no such marketplace version, or the plugin is not installed on the agent"
// @Failure     409 {object} scopeChangeJSON "the scope change needs approval (code scope_change_needs_approval), the publisher key is refused (publisherRefusedJSON), or the agent cannot run the version (incompatibleJSON)"
// @Failure     424 {object} map[string]string
// @Failure     502 {object} map[string]string
// @Failure     503 {object} map[string]string
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/agents/{agent_id}/plugins/{plugin_id}/upgrade [post]
func (h *AgentPluginsHandler) Upgrade(c *gin.Context) {
	var body pluginUpgradeRequest
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	pluginID := c.Param("plugin_id")
	res, err := h.ops.UpgradePlugin.Do(c.Request.Context(), restCaller(c), &operations.UpgradePluginRequest{
		HostTarget: restAgentTarget(c), PluginID: pluginID, Version: body.Version,
		GrantedCapabilities: body.GrantedCapabilities, ScopeApproval: body.approval(),
		Resolve: h.marketplaceResolver(pluginID, body.Version),
	})
	if err != nil {
		writePluginError(c, err)
		return
	}
	resp := pluginUpgradeResponse{
		installResponse: installResponse{
			Status: res.Status, PluginID: res.PluginID, Version: res.Version, Progress: operations.InstallProgressRows(res.Progress),
		},
		FromVersion: res.FromVersion, ScopeChange: res.ScopeChange,
	}
	if res.Unknown {
		c.JSON(http.StatusAccepted, resp)
		return
	}
	c.JSON(http.StatusOK, resp)
}

// BulkUpgrade handles POST /api/v1/projects/:pid/agents/bulk/upgrade_plugin.
//
// @Summary     Upgrade one plugin on many agents
// @Description Upgrades (or rolls back) plugin_id to a marketplace version on every
// @Description agent_id, four at a time, each keeping its own grant. The build is fetched
// @Description and its publisher vetted once. Per agent: up_to_date (already runs the
// @Description version), needs_approval (the change widens the plugin's scope; nothing
// @Description sent; scope_change carries the change and its digest), failed with code
// @Description plugin_not_installed, incompatible, offline, or the install outcome.
// @Description confirm_scope_change approves one exact change: it needs scope_digest, and
// @Description only agents whose change has that digest are upgraded. At most 500 agents.
// @Description The upgrade is stored as a bulk task (kind plugin_upgrade), see
// @Description /projects/{pid}/bulk_tasks, and goes on when the caller disconnects or
// @Description the server stops. With "async": true the call answers 202 with it at once.
// @Tags        plugins
// @Accept      json
// @Produce     json
// @Param       pid  path string             true "Project ID"
// @Param       body body bulkPluginUpgradeRequest true "Agents, version and approval"
// @Success     200 {object} bulkInstallResponse
// @Success     202 {object} operations.BulkTaskView "async: the stored task"
// @Failure     400 {object} map[string]string "invalid body, agent_ids, granted_capabilities, or confirm_scope_change without scope_digest"
// @Failure     403 {object} map[string]string "no plugins:manage, or an agent not in the project"
// @Failure     404 {object} map[string]string "no such marketplace version"
// @Failure     409 {object} publisherRefusedJSON "the publisher key is refused; nothing was sent to any agent"
// @Failure     424 {object} map[string]string
// @Failure     502 {object} map[string]string
// @Failure     503 {object} map[string]string
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/agents/bulk/upgrade_plugin [post]
func (h *AgentPluginsHandler) BulkUpgrade(c *gin.Context) {
	var body bulkPluginUpgradeRequest
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	res, err := h.ops.BulkUpgradePlugin.Do(c.Request.Context(), restCaller(c), &operations.BulkUpgradePluginRequest{
		BulkRequest: bulkTargets(c, body.AgentIDs, 0, body.Selector),
		PluginID:    body.PluginID, Version: body.Version, GrantedCapabilities: body.GrantedCapabilities,
		ScopeApproval: body.approval(), BulkTaskOptions: operations.BulkTaskOptions{Async: body.Async},
		Resolve: h.marketplaceResolver(body.PluginID, body.Version),
	})
	writeBulkPluginResult(c, res, err)
}

// Updates handles GET /api/v1/projects/:pid/plugins/updates (mounted
// with the marketplace routes, whose operations hold the index).
//
// @Summary     List available plugin updates
// @Description Per plugin and publisher key, from the server's snapshot of what the
// @Description project's agents reported installed (refreshed on connect and whenever the
// @Description server lists or changes an agent's plugins): the versions installed and on
// @Description how many hosts, the newest version the marketplace index lists signed by the
// @Description same key (versions compared by semver), and how many hosts run an older
// @Description one. A version signed by another key is never offered. Paged by plugin id
// @Description (?limit=, default 50, at most 200; ?cursor=next_cursor).
// @Tags        plugins
// @Produce     json
// @Param       pid    path  string true  "Project ID"
// @Param       limit  query int    false "Page size"
// @Param       cursor query string false "next_cursor of the previous page"
// @Success     200 {object} operations.PluginUpdates
// @Failure     400 {object} map[string]string "invalid limit or cursor"
// @Failure     403 {object} map[string]string "no plugins:read"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/plugins/updates [get]
func (h *MarketplaceHandler) Updates(c *gin.Context) {
	res, err := h.ops.PluginUpdates.Do(c.Request.Context(), restCaller(c), &operations.PluginUpdatesRequest{
		Project: c.Param("pid"), ListPage: listPage(c),
	})
	if err != nil {
		writeOpJSONError(c, err)
		return
	}
	c.JSON(http.StatusOK, res)
}
