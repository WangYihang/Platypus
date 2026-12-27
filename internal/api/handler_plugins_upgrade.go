package api

import (
	"context"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/pluginbundle"
)

// Plugin upgrade and rollback: REST adapters over the
// plugin_updates, plugin_upgrade_preview, upgrade_plugin and
// bulk_upgrade_plugin operations. Upgrades fetch the target version from the
// marketplace, or from the server for a plugin that comes with it; a rollback
// is an upgrade to an older version.

// pluginUpgradePreviewRequest is the POST body of an upgrade preview.
type pluginUpgradePreviewRequest struct {
	Version string `json:"version" binding:"required" example:"1.3.0"`
	// GrantedCapabilities are families to grant beyond the installed
	// grant the new version still requests.
	GrantedCapabilities []string `json:"granted_capabilities,omitempty"`
}

// pluginUpgradeRequest is the POST body of an upgrade.
type pluginUpgradeRequest struct {
	Version             string   `json:"version" binding:"required" example:"1.3.0"`
	GrantedCapabilities []string `json:"granted_capabilities,omitempty"`
	scopeApprovalJSON
	reviewedBuildJSON
	// Async answers 202 with a stored bulk task instead of the outcome, once
	// the host and the approval allow it.
	Async bool `json:"async,omitempty"`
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
	PluginID            string   `json:"plugin_id" binding:"required" example:"com.example.disk-monitor"`
	Version             string   `json:"version" binding:"required" example:"1.3.0"`
	GrantedCapabilities []string `json:"granted_capabilities,omitempty"`
	// confirm_scope_change needs scope_digest: it approves the agents
	// whose change has that digest.
	scopeApprovalJSON
	reviewedBuildJSON
	// Async answers 202 with the stored bulk task at once instead of
	// waiting for the agents.
	Async bool `json:"async,omitempty"`
}

// upgradeResolver fetches pluginID@version from the server's own plugins or the
// marketplace, and refuses other files than those sha256 names, if it is set.
func (h *AgentPluginsHandler) upgradeResolver(pluginID, version, sha256 string) func(context.Context) (*operations.PluginBuild, error) {
	return func(ctx context.Context) (*operations.PluginBuild, error) {
		if h.systemBundle != nil && strings.HasPrefix(pluginID, pluginbundle.ReservedIDPrefix) {
			b, err := h.systemBuild(&installSystemRequest{PluginID: pluginID, Version: version})
			if err != nil {
				return nil, err
			}
			return b, reviewedBuildJSON{sha256}.check(b)
		}
		return h.marketplaceBuildFrom(ctx, &installMarketplaceRequest{PluginID: pluginID, Version: version, reviewedBuildJSON: reviewedBuildJSON{sha256}})
	}
}

// UpgradePreview handles
// POST /api/v1/projects/:pid/agents/:agent_id/plugins/:plugin_id/upgrade_preview.
//
// @Summary     Preview a plugin upgrade or rollback
// @Description Fetches the version from the marketplace, or from the server for a plugin that comes with it, and compares it with the plugin
// @Description the agent runs now (a live list): the scope change over the grant the
// @Description upgrade would keep (granted families the new version still requests, plus
// @Description granted_capabilities), whether it needs approval, the publisher key's status
// @Description and whether the agent can run it. An older version previews a rollback. An
// @Description agent that does not report declared scopes gives scope_change.known false.
// @ID          plugin_upgrade_preview
// @Tags        plugins
// @Accept      json
// @Produce     json
// @Param       pid       path string                true "Project ID"
// @Param       agent_id  path string                true "Agent ID"
// @Param       plugin_id path string                true "Plugin ID" example(com.example.disk-monitor)
// @Param       body      body pluginUpgradePreviewRequest true "Target version"
// @Success     200 {object} operations.PluginUpgradePreview
// @Failure     400 {object} errorJSON "invalid body, or granted_capabilities the version does not request"
// @Failure     403 {object} deniedJSON "no plugins:read"
// @Failure     404 {object} errorJSON "no such marketplace version, or the plugin is not installed on the agent"
// @Failure     502 {object} errorJSON
// @Failure     503 {object} errorJSON "no marketplace"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/agents/{agent_id}/plugins/{plugin_id}/upgrade_preview [post]
func (h *AgentPluginsHandler) UpgradePreview(c *gin.Context) {
	var body pluginUpgradePreviewRequest
	if err := c.ShouldBindJSON(&body); err != nil {
		badRequest(c, "%s", err)
		return
	}
	pluginID := c.Param("plugin_id")
	res, err := h.ops.PluginUpgradePreview.Do(c.Request.Context(), restCaller(c), &operations.PluginUpgradePreviewRequest{
		HostTarget: restAgentTarget(c), PluginID: pluginID, Version: body.Version,
		GrantedCapabilities: body.GrantedCapabilities, Resolve: h.upgradeResolver(pluginID, body.Version, ""),
	})
	if err != nil {
		writeError(c, err)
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
// @ID          upgrade_plugin
// @Tags        plugins
// @Accept      json
// @Produce     json
// @Param       pid       path string         true "Project ID"
// @Param       agent_id  path string         true "Agent ID"
// @Param       plugin_id path string         true "Plugin ID" example(com.example.disk-monitor)
// @Param       body      body pluginUpgradeRequest true "Target version and approval"
// @Success     200 {object} pluginUpgradeResponse
// @Success     202 {object} operations.BulkTaskView "async: the stored task, or the one that does the same on the host already"
// @Failure     400 {object} errorJSON
// @Failure     403 {object} deniedJSON "no plugins:manage"
// @Failure     404 {object} errorJSON "no such marketplace version, or the plugin is not installed on the agent"
// @Failure     409 {object} scopeChangeJSON "the scope change needs approval (code scope_change_needs_approval), the publisher key is refused (publisherRefusedJSON), the agent cannot run the version (incompatibleJSON), or the files are not those of build_sha256 (code build_changed)"
// @Failure     502 {object} errorJSON
// @Failure     503 {object} errorJSON
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/agents/{agent_id}/plugins/{plugin_id}/upgrade [post]
func (h *AgentPluginsHandler) Upgrade(c *gin.Context) {
	var body pluginUpgradeRequest
	if err := c.ShouldBindJSON(&body); err != nil {
		badRequest(c, "%s", err)
		return
	}
	pluginID := c.Param("plugin_id")
	res, err := h.ops.UpgradePlugin.Do(c.Request.Context(), restCaller(c), &operations.UpgradePluginRequest{
		HostTarget: restAgentTarget(c), PluginID: pluginID, Version: body.Version,
		GrantedCapabilities: body.GrantedCapabilities, ScopeApproval: body.approval(), Async: body.Async,
		Resolve: h.upgradeResolver(pluginID, body.Version, body.BuildSHA256),
	})
	if err != nil {
		writeError(c, err)
		return
	}
	if res.Task != nil {
		c.JSON(http.StatusAccepted, res.Task)
		return
	}
	resp := pluginUpgradeResponse{
		Status: res.Status, PluginID: res.PluginID, Version: res.Version, Progress: operations.InstallProgressRows(res.Progress),
		FromVersion: res.FromVersion, ScopeChange: res.ScopeChange,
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
// @ID          bulk_upgrade_plugin
// @Tags        plugins
// @Accept      json
// @Produce     json
// @Param       pid  path string             true "Project ID"
// @Param       body body bulkPluginUpgradeRequest true "Agents, version and approval"
// @Success     200 {object} bulkInstallResponse
// @Success     202 {object} operations.BulkTaskView "async: the stored task"
// @Failure     400 {object} errorJSON "invalid body, agent_ids, granted_capabilities, or confirm_scope_change without scope_digest"
// @Failure     403 {object} deniedJSON "no plugins:manage, or an agent not in the project"
// @Failure     404 {object} errorJSON "no such marketplace version"
// @Failure     409 {object} publisherRefusedJSON "the publisher key is refused; nothing was sent to any agent"
// @Failure     502 {object} errorJSON
// @Failure     503 {object} errorJSON
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/agents/bulk/upgrade_plugin [post]
func (h *AgentPluginsHandler) BulkUpgrade(c *gin.Context) {
	var body bulkPluginUpgradeRequest
	if err := c.ShouldBindJSON(&body); err != nil {
		badRequest(c, "%s", err)
		return
	}
	res, err := h.ops.BulkUpgradePlugin.Do(c.Request.Context(), restCaller(c), &operations.BulkUpgradePluginRequest{
		BulkRequest: bulkTargets(c, body.AgentIDs, 0, body.Selector),
		PluginID:    body.PluginID, Version: body.Version, GrantedCapabilities: body.GrantedCapabilities,
		ScopeApproval: body.approval(), Async: body.Async,
		Resolve: h.upgradeResolver(body.PluginID, body.Version, body.BuildSHA256),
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
// @ID          plugin_updates
// @Tags        plugins
// @Produce     json
// @Param       pid    path  string true  "Project ID"
// @Param       limit  query int    false "Page size"
// @Param       cursor query string false "next_cursor of the previous page"
// @Success     200 {object} operations.PluginUpdates
// @Failure     400 {object} errorJSON "invalid limit or cursor"
// @Failure     403 {object} deniedJSON "no plugins:read"
// @Failure     404 {object} errorJSON "no such project"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/plugins/updates [get]
func (h *MarketplaceHandler) Updates(c *gin.Context) {
	res, err := h.ops.PluginUpdates.Do(c.Request.Context(), restCaller(c), &operations.PluginUpdatesRequest{
		Project: c.Param("pid"), ListPage: listPage(c),
	})
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, res)
}
