package api

import (
	"context"
	"net/http"

	"github.com/gin-gonic/gin"

	agentplugin "github.com/WangYihang/Platypus/internal/agent/plugin"
	"github.com/WangYihang/Platypus/internal/operations"
)

// bulkInstallRequest is the POST body of a bulk plugin install (#508):
// the agents, and one build, either inline (the fields of
// installRequest) or from the marketplace (plugin_id and version).
type bulkInstallRequest struct {
	AgentIDs []string `json:"agent_ids" binding:"required"`
	// Selector is how the caller chose agent_ids, e.g. "tag:env=prod".
	// Recorded in the activity log only: the install goes to agent_ids.
	Selector string `json:"selector,omitempty"`
	// Source is inline or marketplace.
	Source              string                     `json:"source" binding:"required,oneof=inline marketplace"`
	PluginID            string                     `json:"plugin_id" binding:"required"`
	Version             string                     `json:"version" binding:"required"`
	GrantedCapabilities []agentplugin.CapabilityID `json:"granted_capabilities"`
	// Inline source only.
	PublisherPubkey string `json:"publisher_pubkey,omitempty"`
	ManifestB64     string `json:"manifest_b64,omitempty"`
	WasmB64         string `json:"wasm_b64,omitempty"`
	SignatureB64    string `json:"signature_b64,omitempty"`
	// Approves the scope change on agents that already have the
	// plugin: confirm_scope_change needs scope_digest here.
	scopeApprovalJSON
}

// bulkInstallRow is one agent's outcome.
type bulkInstallRow struct {
	AgentID string `json:"agent_id"`
	// Status is installed, failed, in_progress (the progress stream
	// ended early: outcome unknown), incompatible, offline,
	// needs_approval (the agent has the plugin and the build widens
	// its scope; nothing was sent) or, for an upgrade, up_to_date.
	Status string `json:"status"`
	// Code is the agent's error code of a failed install,
	// needs_agent_upgrade / unsupported_plugin for an incompatible one,
	// scope_change_needs_approval, or plugin_not_installed for an
	// upgrade of an agent without the plugin.
	Code     string                `json:"code,omitempty"`
	Error    string                `json:"error,omitempty"`
	Missing  []string              `json:"missing,omitempty"`
	Progress []installProgressJSON `json:"progress,omitempty"`
	// FromVersion is the version the agent had, if any.
	FromVersion string `json:"from_version,omitempty"`
	// ScopeChange is the change over the installed plugin, if any;
	// approve a needs_approval agent by sending its digest back.
	ScopeChange *operations.ScopeChange `json:"scope_change,omitempty"`
}

type bulkInstallResponse struct {
	PluginID string           `json:"plugin_id"`
	Version  string           `json:"version"`
	Results  []bulkInstallRow `json:"results"`
}

// BulkInstall handles POST /api/v1/projects/:pid/agents/bulk/install_plugin.
//
// @Summary     Install one plugin on many agents
// @Description Installs one build on every agent_id, four at a time, and returns each
// @Description agent's outcome. The build is uploaded once (source inline: the fields
// @Description of the single-agent install) or fetched once from the marketplace
// @Description (source marketplace: plugin_id and version). Per-agent outcomes never
// @Description fail the call: an agent that cannot run the build is "incompatible"
// @Description (code needs_agent_upgrade or unsupported_plugin), one not connected is
// @Description "offline". At most 500 agent_ids; every one must be in the project and
// @Description the caller needs plugins:manage there. selector is recorded in the
// @Description activity log only. The publisher key is vetted once, before any agent
// @Description gets the build. On an agent that already has the plugin the install is
// @Description an upgrade: a build that widens its scope is "needs_approval" unless
// @Description confirm_scope_change and that agent's scope_digest are sent (#475).
// @Tags        plugins
// @Accept      json
// @Produce     json
// @Param       pid  path string             true "Project ID"
// @Param       body body bulkInstallRequest true "Agents and build"
// @Success     200 {object} bulkInstallResponse
// @Failure     400 {object} map[string]string "invalid body, agent_ids (none, or more than 500) or artefacts"
// @Failure     403 {object} map[string]string "no plugins:manage, or an agent not in the project"
// @Failure     404 {object} map[string]string "no such marketplace version"
// @Failure     409 {object} publisherRefusedJSON "the publisher key is refused (code publisher_not_trusted or publisher_key_conflict); nothing was sent to any agent"
// @Failure     424 {object} map[string]string
// @Failure     502 {object} map[string]string
// @Failure     503 {object} map[string]string
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/agents/bulk/install_plugin [post]
func (h *AgentPluginsHandler) BulkInstall(c *gin.Context) {
	var body bulkInstallRequest
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	res, err := h.ops.BulkInstallPlugin.Do(c.Request.Context(), restCaller(c), &operations.BulkInstallPluginRequest{
		BulkRequest:   bulkTargets(c, body.AgentIDs, 0, body.Selector),
		Source:        body.Source,
		Resolve:       h.bulkBuild(&body),
		ScopeApproval: body.approval(),
	})
	writeBulkPluginResult(c, res, err)
}

// writeBulkPluginResult renders a bulk install or upgrade.
func writeBulkPluginResult(c *gin.Context, res *operations.BulkInstallResult, err error) {
	if err != nil {
		writePluginError(c, err)
		return
	}
	out := bulkInstallResponse{PluginID: res.PluginID, Version: res.Version, Results: make([]bulkInstallRow, len(res.Replies))}
	for i, r := range res.Replies {
		out.Results[i] = bulkInstallRow{
			AgentID: r.AgentID, Status: r.Status, Code: r.Code, Error: r.Error, Missing: r.Missing,
			Progress: installProgressRows(r.Progress), FromVersion: r.FromVersion, ScopeChange: r.ScopeChange,
		}
	}
	c.JSON(http.StatusOK, out)
}

// bulkBuild resolves the build body names, as the single-agent routes
// of its source do.
func (h *AgentPluginsHandler) bulkBuild(body *bulkInstallRequest) func(context.Context) (*operations.PluginBuild, error) {
	return func(ctx context.Context) (*operations.PluginBuild, error) {
		if body.Source == "marketplace" {
			return h.marketplaceBuildFrom(ctx, &installMarketplaceRequest{
				PluginID: body.PluginID, Version: body.Version, GrantedCapabilities: body.GrantedCapabilities,
			})
		}
		if body.PublisherPubkey == "" || body.ManifestB64 == "" || body.WasmB64 == "" || body.SignatureB64 == "" {
			return nil, replyf(http.StatusBadRequest, "inline source needs publisher_pubkey, manifest_b64, wasm_b64 and signature_b64")
		}
		b, err := inlineBuildFrom(&installRequest{
			PluginID: body.PluginID, Version: body.Version, PublisherPubkey: body.PublisherPubkey,
			ManifestB64: body.ManifestB64, WasmB64: body.WasmB64, SignatureB64: body.SignatureB64,
			GrantedCapabilities: body.GrantedCapabilities,
		})
		if err == nil {
			h.withListedKey(ctx, b)
		}
		return b, err
	}
}
