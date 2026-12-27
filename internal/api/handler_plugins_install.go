package api

import (
	"context"
	"encoding/base64"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/pluginbundle"
)

// installRequest is an install with the three files inline, as base64. The
// agent enforces granted_capabilities whatever the manifest says.
type installRequest struct {
	PluginID            string                      `json:"plugin_id" binding:"required" example:"com.example.disk-monitor"`
	Version             string                      `json:"version" binding:"required" example:"1.2.0"`
	PublisherPubkey     string                      `json:"publisher_pubkey" binding:"required" example:"RWQf6LRCGA9i53mlYecO4IzT51TGPpvWucNSCh1CBM0QTaLn73Y7GFO3"` // raw minisign .pub file contents
	ManifestB64         string                      `json:"manifest_b64" binding:"required" example:"<plugin.yaml in base64>"`
	WasmB64             string                      `json:"wasm_b64" binding:"required" example:"<plugin.wasm in base64>"`
	SignatureB64        string                      `json:"signature_b64" binding:"required" example:"<plugin.yaml.minisig in base64>"`
	GrantedCapabilities []pluginbundle.CapabilityID `json:"granted_capabilities,omitempty"`
	scopeApprovalJSON
	// Async answers 202 with a stored bulk task instead of the outcome, once
	// the host and the approval allow it.
	Async bool `json:"async,omitempty"`
}

// scopeApprovalJSON approves the scope change of an install over a
// plugin the agent already has, which is an upgrade: without it
// a build that widens what the plugin may do is refused with 409
// scope_change_needs_approval, carrying the change and its digest.
type scopeApprovalJSON struct {
	// ConfirmScopeChange approves the change.
	ConfirmScopeChange bool `json:"confirm_scope_change,omitempty"`
	// ScopeDigest, when set, approves only the change with this digest
	// (scope_change.digest of the refusal or the preview). Required
	// with confirm_scope_change in bulk calls.
	ScopeDigest string `json:"scope_digest,omitempty"`
}

func (a scopeApprovalJSON) approval() operations.ScopeApproval {
	return operations.ScopeApproval{Confirm: a.ConfirmScopeChange, Digest: a.ScopeDigest}
}

// installProgressJSON is the per-frame progress shape rendered in the
// JSON response. The REST endpoint blocks until a terminal phase, so
// the response carries the FULL progression rather than streaming it
// — small and bounded (~7 phases), and avoids forcing the UI to
// wire SSE for the MVP.
type installProgressJSON = operations.InstallProgress

// installResponse is what the operator's UI sees.
type installResponse struct {
	Status   string                `json:"status" enums:"installed,failed,in_progress"` // "installed" | "failed" | "in_progress"
	PluginID string                `json:"plugin_id"`
	Version  string                `json:"version"`
	Progress []installProgressJSON `json:"progress"`
}

// Install handles POST .../plugins. Mirrors the agent-upgrade endpoint
// shape but (a) carries the artefact bytes inline rather than fetching
// from a distributor, (b) drains PluginInstallProgress instead of
// UpgradeProgress, and (c) does not exit the agent on success.
//
// @Summary     Install a plugin from inline artefacts
// @Description Streams the manifest, wasm and signature to the agent and returns
// @Description the install progression. Refused with 409 when the agent's advertised
// @Description support lacks a host function or feature the build needs; the agent
// @Description refuses such a build itself too (progress error_code needs_agent_upgrade).
// @ID          install_plugin
// @Tags        plugins
// @Accept      json
// @Produce     json
// @Param       pid      path string         true "Project ID"
// @Param       agent_id path string         true "Agent ID"
// @Param       body     body installRequest true "Plugin artefacts"
// @Success     200 {object} installResponse
// @Success     202 {object} operations.BulkTaskView "async: the stored task, or the one that does the same on the host already"
// @Failure     400 {object} errorJSON
// @Failure     404 {object} errorJSON "no such project"
// @Failure     409 {object} incompatibleJSON "the agent cannot run this build (code needs_agent_upgrade or unsupported_plugin), the publisher key is refused (publisherRefusedJSON: code publisher_not_trusted or publisher_key_conflict), or the agent has the plugin and the build widens its scope (scopeChangeJSON: code scope_change_needs_approval)"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/agents/{agent_id}/plugins [post]
func (h *AgentPluginsHandler) Install(c *gin.Context) {
	h.install(c, "inline", func(ctx context.Context) (*operations.PluginBuild, installOptions, error) {
		var body installRequest
		if err := c.ShouldBindJSON(&body); err != nil {
			return nil, installOptions{}, operations.Errorf(apierror.CodeInvalidArgument, "%s", err.Error())
		}
		b, err := inlineBuildFrom(&body)
		if err == nil {
			h.withListedKey(ctx, b)
		}
		return b, installOptions{body.approval(), body.Async}, err
	})
}

// withListedKey sets the key the marketplace index lists for b's
// plugin version, if it lists the version, so a build signed with it
// is trusted as from the marketplace.
func (h *AgentPluginsHandler) withListedKey(ctx context.Context, b *operations.PluginBuild) {
	b.ListedPubkey = h.listedKey(ctx, b.PluginID, b.Version)
}

// listedKey is the publisher key the marketplace index lists for a
// plugin version, nil when it lists none. A failed lookup lists nothing.
func (h *AgentPluginsHandler) listedKey(ctx context.Context, pluginID, version string) []byte {
	if h.catalog == nil {
		return nil
	}
	if row, ok, err := h.catalog.Get(ctx, pluginID, version); err == nil && ok {
		return row.PublisherPubkey
	}
	return nil
}

// inlineBuildFrom decodes the artefacts of an inline-source body.
func inlineBuildFrom(body *installRequest) (*operations.PluginBuild, error) {
	manifest, err := base64.StdEncoding.DecodeString(body.ManifestB64)
	if err != nil {
		return nil, operations.Errorf(apierror.CodeInvalidArgument, "manifest_b64: %s", err.Error())
	}
	wasm, err := base64.StdEncoding.DecodeString(body.WasmB64)
	if err != nil {
		return nil, operations.Errorf(apierror.CodeInvalidArgument, "wasm_b64: %s", err.Error())
	}
	sig, err := base64.StdEncoding.DecodeString(body.SignatureB64)
	if err != nil {
		return nil, operations.Errorf(apierror.CodeInvalidArgument, "signature_b64: %s", err.Error())
	}
	req, reqErr := pluginRequirements.ForBytes(body.PluginID, body.Version, wasm, manifest)
	return &operations.PluginBuild{
		PluginID: body.PluginID, Version: body.Version, PublisherPubkey: []byte(body.PublisherPubkey),
		Manifest: manifest, Wasm: wasm, Signature: sig,
		GrantedCapabilities: pluginbundle.CapabilityIDsToStrings(body.GrantedCapabilities),
		Requirements:        req, RequirementsErr: reqErr,
	}, nil
}

// installOptions are how the body wants the build installed.
type installOptions struct {
	approval operations.ScopeApproval
	async    bool
}

// install runs install_plugin with the build that resolve fetches once the
// caller is authorized. The status is in_progress when the stream ended before
// the agent reached an end.
func (h *AgentPluginsHandler) install(c *gin.Context, source string,
	resolve func(context.Context) (*operations.PluginBuild, installOptions, error),
) {
	req := &operations.InstallPluginRequest{HostTarget: restAgentTarget(c), Source: source}
	req.Resolve = func(ctx context.Context) (*operations.PluginBuild, error) {
		b, how, err := resolve(ctx)
		req.ScopeApproval, req.Async = how.approval, how.async
		return b, err
	}
	res, err := h.ops.InstallPlugin.Do(c.Request.Context(), restCaller(c), req)
	if err != nil {
		writeError(c, err)
		return
	}
	if res.Task != nil {
		c.JSON(http.StatusAccepted, res.Task)
		return
	}
	resp := installResponse{
		Status:   res.Status,
		PluginID: res.PluginID,
		Version:  res.Version,
		Progress: operations.InstallProgressRows(res.Progress),
	}
	c.JSON(http.StatusOK, resp)
}
