package api

import (
	"context"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/pluginbundle"
)

// bulkInstallRequest is the POST body of a bulk plugin install:
// the agents, and one build, either inline (the fields of
// installRequest), or from the marketplace or the server's own plugins
// (plugin_id and version).
type bulkInstallRequest struct {
	AgentIDs []string `json:"agent_ids" binding:"required"`
	// Selector is how the caller chose agent_ids, e.g. "tag:env=prod".
	// Recorded in the activity log only: the install goes to agent_ids.
	Selector string `json:"selector,omitempty"`
	// Source is inline, marketplace, or system for a plugin that comes with the
	// server.
	Source              string                      `json:"source" binding:"required,oneof=inline marketplace system" example:"marketplace"`
	PluginID            string                      `json:"plugin_id" binding:"required" example:"com.example.disk-monitor"`
	Version             string                      `json:"version" binding:"required" example:"1.2.0"`
	GrantedCapabilities []pluginbundle.CapabilityID `json:"granted_capabilities,omitempty"`
	// Inline source only.
	PublisherPubkey string `json:"publisher_pubkey,omitempty"`
	ManifestB64     string `json:"manifest_b64,omitempty"`
	WasmB64         string `json:"wasm_b64,omitempty"`
	SignatureB64    string `json:"signature_b64,omitempty"`
	// Approves the scope change on agents that already have the
	// plugin: confirm_scope_change needs scope_digest here.
	scopeApprovalJSON
	// Not for an inline source.
	reviewedBuildJSON
	// DryRun answers 200 with what would become of each agent and sends
	// nothing. An agent that would get the build is ready.
	DryRun bool `json:"dry_run,omitempty"`
	// Async answers 202 with the stored bulk task at once instead of
	// waiting for the agents.
	Async bool `json:"async,omitempty"`
}

type bulkInstallResponse struct {
	PluginID string                        `json:"plugin_id"`
	Version  string                        `json:"version"`
	Results  []operations.BulkInstallReply `json:"results"`
}

// BulkInstall handles POST /api/v1/projects/:pid/agents/bulk/install_plugin.
//
// @Summary     Install one plugin on many agents
// @Description Installs one build on every agent_id, four at a time, and returns each
// @Description agent's outcome. The build is uploaded once (source inline: the fields
// @Description of the single-agent install) or fetched once from the marketplace
// @Description (source marketplace: plugin_id and version), or read from the server (source
// @Description system: a plugin that comes with it). Per-agent outcomes never
// @Description fail the call: an agent that cannot run the build is "incompatible"
// @Description (code needs_agent_upgrade or unsupported_plugin), one not connected is
// @Description "offline". At most 500 agent_ids; every one must be in the project and
// @Description the caller needs plugins:manage there. selector is recorded in the
// @Description activity log only. The publisher key is vetted once, before any agent
// @Description gets the build. On an agent that already has the plugin the install is
// @Description an upgrade: a build that widens its scope is "needs_approval" unless
// @Description confirm_scope_change and that agent's scope_digest are sent (#475).
// @Description The install is stored as a bulk task (kind plugin_install), see
// @Description /projects/{pid}/bulk_tasks, and goes on when the caller disconnects or
// @Description the server stops. With "async": true the call answers 202 with it at once.
// @Description With "dry_run": true nothing is sent or stored: an agent that would get the
// @Description build is "ready", with the scope_change if it has the plugin.
// @ID          bulk_install_plugin
// @Tags        plugins
// @Accept      json
// @Produce     json
// @Param       pid  path string             true "Project ID"
// @Param       body body bulkInstallRequest true "Agents and build"
// @Success     200 {object} bulkInstallResponse
// @Success     202 {object} operations.BulkTaskView "async: the stored task"
// @Failure     400 {object} errorJSON "invalid body, agent_ids (none, or more than 500) or artefacts"
// @Failure     403 {object} deniedJSON "no plugins:manage, or an agent not in the project"
// @Failure     404 {object} errorJSON "no such marketplace version"
// @Failure     409 {object} publisherRefusedJSON "the publisher key is refused (code publisher_not_trusted or publisher_key_conflict), or the files are not those of build_sha256 (code build_changed); nothing was sent to any agent"
// @Failure     502 {object} errorJSON
// @Failure     503 {object} errorJSON
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/agents/bulk/install_plugin [post]
func (h *AgentPluginsHandler) BulkInstall(c *gin.Context) {
	var body bulkInstallRequest
	if err := c.ShouldBindJSON(&body); err != nil {
		badRequest(c, "%s", err)
		return
	}
	res, err := h.ops.BulkInstallPlugin.Do(c.Request.Context(), restCaller(c), &operations.BulkInstallPluginRequest{
		BulkRequest:   bulkTargets(c, body.AgentIDs, 0, body.Selector),
		Source:        body.Source,
		Resolve:       h.bulkBuild(&body),
		ScopeApproval: body.approval(),
		Async:         body.Async,
		DryRun:        body.DryRun,
	})
	writeBulkPluginResult(c, res, err)
}

// writeBulkPluginResult renders a bulk install or upgrade.
func writeBulkPluginResult(c *gin.Context, res *operations.BulkInstallResult, err error) {
	if err != nil {
		writeError(c, err)
		return
	}
	if res.Task != nil {
		c.JSON(http.StatusAccepted, res.Task)
		return
	}
	c.JSON(http.StatusOK, bulkInstallResponse{PluginID: res.PluginID, Version: res.Version, Results: res.Replies})
}

// bulkBuild resolves the build body names, as the single-agent routes
// of its source do.
func (h *AgentPluginsHandler) bulkBuild(body *bulkInstallRequest) func(context.Context) (*operations.PluginBuild, error) {
	return func(ctx context.Context) (*operations.PluginBuild, error) {
		switch body.Source {
		case "system":
			b, err := h.systemBuild(&installSystemRequest{PluginID: body.PluginID, Version: body.Version, GrantedCapabilities: body.GrantedCapabilities})
			if err != nil {
				return nil, err
			}
			return b, body.check(b)
		case "marketplace":
			return h.marketplaceBuildFrom(ctx, &installMarketplaceRequest{
				PluginID: body.PluginID, Version: body.Version, GrantedCapabilities: body.GrantedCapabilities,
				reviewedBuildJSON: body.reviewedBuildJSON,
			})
		}
		if body.PublisherPubkey == "" || body.ManifestB64 == "" || body.WasmB64 == "" || body.SignatureB64 == "" {
			return nil, operations.Errorf(apierror.CodeInvalidArgument, "inline source needs publisher_pubkey, manifest_b64, wasm_b64 and signature_b64")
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
