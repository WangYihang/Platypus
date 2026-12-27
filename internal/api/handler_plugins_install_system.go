package api

import (
	"context"
	"fmt"
	"io/fs"
	"path"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/pluginbundle"
)

// installSystemRequest is the POST body for the
// "install a system plugin from the server's local catalog" path.
//
// System plugins live under <data-dir>/system-plugins/<id>/<v>/ —
// the publisher (or production seeder) writes them there. Distinct
// from the marketplace path because:
//
//	· they're signed by the SYSTEM publisher key, not the
//	  marketplace key (one publisher.pub at the system catalog root
//	  vs. per-row pubkey in the marketplace)
//	· they ship as on-disk files, not URLs — no fetcher dance
//	· they're auto-installable at enroll time via the install
//	  bundle's baseline_plugin_ids, so the post-enroll install
//	  flow is the only "outside the wizard" path the operator has
//	  to add one
//
// granted_capabilities mirrors the operator-confirmed dialog. For
// system plugins the convention is to pass exactly the manifest's
// declared set — they're pre-vetted by the system publisher key,
// so granting their declared caps wholesale matches the trust
// boundary the operator already accepted at enroll time.
type installSystemRequest struct {
	PluginID            string                      `json:"plugin_id" binding:"required" example:"com.platypus.sys-info"`
	Version             string                      `json:"version" binding:"required" example:"1.0.0"`
	GrantedCapabilities []pluginbundle.CapabilityID `json:"granted_capabilities,omitempty"`
	scopeApprovalJSON
	// Async answers 202 with a stored bulk task instead of the outcome, once
	// the host and the approval allow it.
	Async bool `json:"async,omitempty"`
}

// WithSystemBundle decorates the handler with the active system-plugins
// fs.FS (operator-staged disk override or the server binary's
// prebuilt embed). Without this the install_system endpoint returns
// 503.
func (h *AgentPluginsHandler) WithSystemBundle(bundle fs.FS) *AgentPluginsHandler {
	h.systemBundle = bundle
	return h
}

// InstallFromSystem handles
// POST /api/v1/projects/:pid/agents/:agent_id/plugins/install_system.
//
// Reads the three artefacts (plugin.yaml + .wasm + .minisig) and
// the publisher pubkey from the active system-plugins bundle, then
// streams them into the same agent install path the marketplace +
// inline endpoints use. The agent re-verifies sha256 + minisign,
// so a corrupt artefact still surfaces as the expected PHASE_FAILED
// inside the install progress stream rather than a silent partial
// install.
//
// @Summary     Install a system plugin from the server's bundle
// @ID          install_system_plugin
// @Tags        plugins
// @Accept      json
// @Produce     json
// @Param       pid      path string               true "Project ID"
// @Param       agent_id path string               true "Agent ID"
// @Param       body     body installSystemRequest true "Plugin and version"
// @Success     200 {object} installResponse
// @Success     202 {object} operations.BulkTaskView "async: the stored task, or the one that does the same on the host already"
// @Failure     400 {object} errorJSON
// @Failure     404 {object} errorJSON
// @Failure     409 {object} incompatibleJSON "the agent cannot run this build (code needs_agent_upgrade or unsupported_plugin), the publisher key is refused (publisherRefusedJSON; a bundle signed with a custom key that is not trusted), or the agent has the plugin, not every host gets it, and the build widens its scope (scopeChangeJSON)"
// @Failure     503 {object} errorJSON
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/agents/{agent_id}/plugins/install_system [post]
func (h *AgentPluginsHandler) InstallFromSystem(c *gin.Context) {
	h.install(c, "system", func(context.Context) (*operations.PluginBuild, installOptions, error) {
		var body installSystemRequest
		if h.systemBundle != nil {
			if err := c.ShouldBindJSON(&body); err != nil {
				return nil, installOptions{}, operations.Errorf(apierror.CodeInvalidArgument, "%s", err.Error())
			}
		}
		b, err := h.systemBuild(&body)
		return b, installOptions{body.approval(), body.Async}, err
	})
}

// systemBuild reads the requested version off the system bundle.
func (h *AgentPluginsHandler) systemBuild(body *installSystemRequest) (*operations.PluginBuild, error) {
	if h.systemBundle == nil {
		return nil, operations.Errorf(apierror.CodeNotConfigured, "system plugin bundle not configured on this server")
	}
	pubkeyBytes, err := fs.ReadFile(h.systemBundle, "publisher.pub")
	if err != nil {
		// publisher.pub at the catalog root is the trust anchor for
		// every bundle inside. Without it the agent would refuse
		// every install with signature_mismatch — bail early with a
		// clearer error.
		return nil, operations.Errorf(apierror.CodeNotConfigured, "system bundle missing publisher.pub — re-run the publisher")
	}
	manifestBytes, wasmBytes, sigBytes, err := readSystemBundle(h.systemBundle, body.PluginID, body.Version)
	if err != nil {
		return nil, operations.Errorf(apierror.CodeNotFound, "system plugin %s@%s not staged on this server: %s",
			body.PluginID, body.Version, err.Error())
	}
	req, reqErr := pluginRequirements.ForVersion(requirementsSourceSystem, body.PluginID, body.Version,
		func() ([]byte, []byte, error) { return wasmBytes, manifestBytes, nil })
	// The agent verifies sha + signature and loads these the same way
	// as any other source: it cannot tell the bytes came from disk.
	return &operations.PluginBuild{
		PluginID: body.PluginID, Version: body.Version, PublisherPubkey: pubkeyBytes,
		Manifest: manifestBytes, Wasm: wasmBytes, Signature: sigBytes,
		GrantedCapabilities: pluginbundle.CapabilityIDsToStrings(body.GrantedCapabilities),
		Requirements:        req, RequirementsErr: reqErr,
	}, nil
}

// readSystemBundle reads the manifest, the wasm that it names and the
// signature from <plugin_id>/<version>/. Errors name the file that is missing
// or wrong.
func readSystemBundle(fsys fs.FS, pluginID, version string) (manifest, wasm, sig []byte, err error) {
	dir := path.Join(pluginID, version)
	manifest, err = fs.ReadFile(fsys, path.Join(dir, "plugin.yaml"))
	if err != nil {
		return nil, nil, nil, fmt.Errorf("read manifest: %w", err)
	}
	m, err := pluginbundle.ParseManifest(manifest)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("parse manifest: %w", err)
	}
	wasm, err = fs.ReadFile(fsys, path.Join(dir, m.Runtime.Entry))
	if err != nil {
		return nil, nil, nil, fmt.Errorf("read wasm: %w", err)
	}
	sig, err = fs.ReadFile(fsys, path.Join(dir, m.Runtime.Entry+".minisig"))
	if err != nil {
		return nil, nil, nil, fmt.Errorf("read sig: %w", err)
	}
	return manifest, wasm, sig, nil
}
