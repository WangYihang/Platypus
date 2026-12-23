package api

import (
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"

	"github.com/gin-gonic/gin"

	agentplugin "github.com/WangYihang/Platypus/internal/agent/plugin"
	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/operations"
)

// inspectRequest carries the manifest of a plugin the operator built
// and signed (#509), and optionally its publisher's public key.
type inspectRequest struct {
	ManifestB64     string `json:"manifest_b64" binding:"required"`
	PublisherPubkey string `json:"publisher_pubkey,omitempty"` // raw minisign .pub file contents
}

// inspectResponse is the parsed manifest. KeyIDError is set when the
// manifest's signature.key_id does not name the supplied public key.
type inspectResponse struct {
	*agentplugin.BundleInfo
	// Set when the manifest's key id does not name the public key.
	KeyIDError string `json:"key_id_error,omitempty"`
	// PublisherStatus is how the server would classify the public key
	// in an install of this plugin (#475): system, trusted,
	// marketplace or unknown. Absent without a usable key.
	PublisherStatus string `json:"publisher_status,omitempty" enums:"system,trusted,marketplace,unknown"`
	// WithdrawnReason is why the plugin index withdrew this version; absent
	// when it did not.
	WithdrawnReason string `json:"withdrawn_reason,omitempty"`
}

// InspectPluginManifest handles POST /api/v1/plugins/inspect.
//
// @Summary     Read a plugin manifest before installing it
// @Description Parses and validates a plugin.yaml and returns the plugin id, version,
// @Description publisher key id and requested capabilities, so the web UI can show
// @Description them before an install from files. With publisher_pubkey, also checks
// @Description that the manifest's signature.key_id names that key (key_id_error when
// @Description not) and returns publisher_status, how an install would classify the key
// @Description (system, trusted, marketplace or unknown). withdrawn_reason says why the
// @Description plugin index withdrew this version, if it did. Touches no agent and stores
// @Description nothing; the agent verifies the signature at install time.
// @ID          inspect_plugin
// @Tags        plugins
// @Accept      json
// @Produce     json
// @Param       body body     inspectRequest true "Manifest and optional public key"
// @Success     200  {object} inspectResponse
// @Failure     400  {object} errorJSON
// @Failure     413 {object} errorJSON "larger than 1 MiB"
// @Security    BearerAuth
// @Router      /api/v1/plugins/inspect [post]
func InspectPluginManifest(c *gin.Context) { inspectManifest(c, nil) }

// Inspect is InspectPluginManifest with the publisher key's status.
func (h *AgentPluginsHandler) Inspect(c *gin.Context) { inspectManifest(c, h.ops) }

func inspectManifest(c *gin.Context, ops *operations.Service) {
	var body inspectRequest
	var tooLarge *http.MaxBytesError
	switch err := c.ShouldBindJSON(&body); {
	case errors.As(err, &tooLarge):
		writeCode(c, apierror.CodeTooLarge, "the request is larger than %d bytes", tooLarge.Limit)
		return
	case err != nil:
		badRequest(c, "%s", err)
		return
	}
	manifest, err := base64.StdEncoding.DecodeString(body.ManifestB64)
	if err != nil {
		badRequest(c, "manifest_b64: %s", err)
		return
	}
	info, err := agentplugin.InspectBundle(manifest, []byte(body.PublisherPubkey))
	switch {
	case errors.Is(err, agentplugin.ErrPublisherKeyIDMismatch):
		c.JSON(http.StatusOK, inspectResponse{BundleInfo: info, KeyIDError: fmt.Sprintf(
			"plugin.yaml names publisher key %s, but this public key is %s", info.ManifestKeyID, info.PublisherKeyID)})
	case err != nil:
		badRequest(c, "%s", err)
	default:
		out := inspectResponse{BundleInfo: info}
		if ops != nil {
			out.WithdrawnReason = ops.WithdrawnVersions(c.Request.Context(), info.ID)[info.Version]
			if info.PublisherKeyID != "" {
				out.PublisherStatus = ops.PublisherKeyStatus(c.Request.Context(), []byte(body.PublisherPubkey), info.ID)
			}
		}
		c.JSON(http.StatusOK, out)
	}
}
