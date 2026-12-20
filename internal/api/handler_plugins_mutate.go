package api

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/operations"
)

// uninstallRequest is the optional POST body for DELETE .../plugins/:id.
// Body is fully optional — the path param is the source of truth for
// the id; the body just carries flags.
type uninstallRequest struct {
	PurgeState bool `json:"purge_state"`
}

// Uninstall handles DELETE .../plugins/:plugin_id. Drops the plugin
// from the agent's catalog + on-disk install dir. When body.purge_state
// is true the plugin's per-id state/ subdir is removed too;
// otherwise it survives for a future reinstall (subject to the Phase 2
// state-relocation noted in registry_lifecycle.go).
func (h *AgentPluginsHandler) Uninstall(c *gin.Context) {
	pluginID := c.Param("plugin_id")
	var body uninstallRequest
	_ = c.ShouldBindJSON(&body) // body is optional

	_, err := h.ops.UninstallPlugin.Do(c.Request.Context(), restCaller(c), &operations.UninstallPluginRequest{
		HostTarget: restAgentTarget(c), PluginID: pluginID, PurgeState: body.PurgeState,
	})
	if err != nil {
		writePluginError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": "ok", "plugin_id": pluginID})
}

// enableRequest is the PATCH body for plugin enable/disable.
type enableRequest struct {
	Enabled bool `json:"enabled"`
}

// Enable handles PATCH .../plugins/:plugin_id with body {enabled: bool}.
// Disabled plugins stay loaded (cheap) but Invoke returns
// "plugin disabled" without entering the wasm runtime.
func (h *AgentPluginsHandler) Enable(c *gin.Context) {
	pluginID := c.Param("plugin_id")
	req := &operations.EnablePluginRequest{HostTarget: restAgentTarget(c), PluginID: pluginID}
	var body enableRequest
	if err := c.ShouldBindJSON(&body); err != nil {
		req.BadInput = `body must be {"enabled": bool}`
	}
	req.Enabled = body.Enabled

	if _, err := h.ops.EnablePlugin.Do(c.Request.Context(), restCaller(c), req); err != nil {
		writePluginError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": "ok", "plugin_id": pluginID, "enabled": body.Enabled})
}
