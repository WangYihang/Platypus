package api

import (
	"context"
	"encoding/base64"
	"net/http"

	"github.com/gin-gonic/gin"

	agentplugin "github.com/WangYihang/Platypus/internal/agent/plugin"
	"github.com/WangYihang/Platypus/internal/operations"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// installRequest is the POST body for inline-source installs. The
// three artefacts are passed as base64 to keep JSON happy. URL-source
// installs (Phase 2) will accept {url:{wasm_url, signature_url, ...}}
// instead of the inline triple.
//
// granted_capabilities mirrors the operator-confirmed dialog: the
// agent enforces this set on every host-function call regardless of
// what the manifest claims, so under-grant is the safe default.
type installRequest struct {
	PluginID            string                     `json:"plugin_id" binding:"required"`
	Version             string                     `json:"version" binding:"required"`
	PublisherPubkey     string                     `json:"publisher_pubkey" binding:"required"` // raw minisign .pub file contents
	ManifestB64         string                     `json:"manifest_b64" binding:"required"`
	WasmB64             string                     `json:"wasm_b64" binding:"required"`
	SignatureB64        string                     `json:"signature_b64" binding:"required"`
	GrantedCapabilities []agentplugin.CapabilityID `json:"granted_capabilities"`
	scopeApprovalJSON
}

// scopeApprovalJSON approves the scope change of an install over a
// plugin the agent already has, which is an upgrade (#475): without it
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
type installProgressJSON struct {
	Phase        string `json:"phase"`
	BytesDone    uint64 `json:"bytes_done,omitempty"`
	BytesTotal   uint64 `json:"bytes_total,omitempty"`
	ErrorCode    string `json:"error_code,omitempty"`
	ErrorMessage string `json:"error_message,omitempty"`
}

// installResponse is what the operator's UI sees.
type installResponse struct {
	Status   string                `json:"status"` // "installed" | "failed" | "in_progress"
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
// @Tags        plugins
// @Accept      json
// @Produce     json
// @Param       pid      path string         true "Project ID"
// @Param       agent_id path string         true "Agent ID"
// @Param       body     body installRequest true "Plugin artefacts"
// @Success     200 {object} installResponse
// @Success     202 {object} installResponse "outcome unknown: the progress stream ended early"
// @Failure     400 {object} map[string]string
// @Failure     409 {object} incompatibleJSON "the agent cannot run this build (code needs_agent_upgrade or unsupported_plugin), the publisher key is refused (publisherRefusedJSON: code publisher_not_trusted or publisher_key_conflict), or the agent has the plugin and the build widens its scope (scopeChangeJSON: code scope_change_needs_approval)"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/agents/{agent_id}/plugins [post]
func (h *AgentPluginsHandler) Install(c *gin.Context) {
	h.install(c, "inline", func(ctx context.Context) (*operations.PluginBuild, operations.ScopeApproval, error) {
		var body installRequest
		if err := c.ShouldBindJSON(&body); err != nil {
			return nil, operations.ScopeApproval{}, replyf(http.StatusBadRequest, "%s", err.Error())
		}
		b, err := inlineBuildFrom(&body)
		if err == nil {
			h.withListedKey(ctx, b)
		}
		return b, body.approval(), err
	})
}

// withListedKey sets the key the marketplace index lists for b's
// plugin version, if it lists the version, so a build signed with it
// is trusted as from the marketplace (#475). A failed lookup lists
// nothing.
func (h *AgentPluginsHandler) withListedKey(ctx context.Context, b *operations.PluginBuild) {
	if h.catalog == nil {
		return
	}
	if row, ok, err := h.catalog.Get(ctx, b.PluginID, b.Version); err == nil && ok {
		b.ListedPubkey = row.PublisherPubkey
	}
}

// inlineBuildFrom decodes the artefacts of an inline-source body.
func inlineBuildFrom(body *installRequest) (*operations.PluginBuild, error) {
	manifest, err := base64.StdEncoding.DecodeString(body.ManifestB64)
	if err != nil {
		return nil, replyf(http.StatusBadRequest, "manifest_b64: %s", err.Error())
	}
	wasm, err := base64.StdEncoding.DecodeString(body.WasmB64)
	if err != nil {
		return nil, replyf(http.StatusBadRequest, "wasm_b64: %s", err.Error())
	}
	sig, err := base64.StdEncoding.DecodeString(body.SignatureB64)
	if err != nil {
		return nil, replyf(http.StatusBadRequest, "signature_b64: %s", err.Error())
	}
	req, reqErr := pluginRequirements.ForBytes(body.PluginID, body.Version, wasm, manifest)
	return &operations.PluginBuild{
		PluginID: body.PluginID, Version: body.Version, PublisherPubkey: []byte(body.PublisherPubkey),
		Manifest: manifest, Wasm: wasm, Signature: sig,
		GrantedCapabilities: agentplugin.CapabilityIDsToStrings(body.GrantedCapabilities),
		Requirements:        req, RequirementsErr: reqErr,
	}, nil
}

// install runs the install_plugin operation with the build resolve
// fetches once the caller is authorized, and renders the progression:
// 200 when the agent reached a terminal phase, 202 when the stream
// ended before one ("we don't know how this finished, poll the audit
// log", as the upgrade route answers). resolve also reads the body's
// scope approval.
func (h *AgentPluginsHandler) install(c *gin.Context, source string,
	resolve func(context.Context) (*operations.PluginBuild, operations.ScopeApproval, error),
) {
	req := &operations.InstallPluginRequest{HostTarget: restAgentTarget(c), Source: source}
	req.Resolve = func(ctx context.Context) (*operations.PluginBuild, error) {
		b, approval, err := resolve(ctx)
		req.ScopeApproval = approval
		return b, err
	}
	res, err := h.ops.InstallPlugin.Do(c.Request.Context(), restCaller(c), req)
	if err != nil {
		writePluginError(c, err)
		return
	}
	resp := installResponse{
		Status:   res.Status,
		PluginID: res.PluginID,
		Version:  res.Version,
		Progress: installProgressRows(res.Progress),
	}
	if res.Unknown {
		c.JSON(http.StatusAccepted, resp)
		return
	}
	c.JSON(http.StatusOK, resp)
}

// installProgressRows renders install progress frames.
func installProgressRows(frames []*v2pb.PluginInstallProgress) []installProgressJSON {
	out := make([]installProgressJSON, 0, len(frames))
	for _, p := range frames {
		out = append(out, installProgressJSON{
			Phase:        p.GetPhase().String(),
			BytesDone:    p.GetBytesDone(),
			BytesTotal:   p.GetBytesTotal(),
			ErrorCode:    p.GetErrorCode(),
			ErrorMessage: p.GetErrorMessage(),
		})
	}
	return out
}
