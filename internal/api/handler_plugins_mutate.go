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
	PurgeState bool `json:"purge_state,omitempty"`
}

// Uninstall handles DELETE .../plugins/:plugin_id. Drops the plugin
// from the agent's catalog + on-disk install dir. When body.purge_state
// is true the plugin's per-id state/ subdir is removed too;
// otherwise it survives for a future reinstall (subject to the Phase 2
// state-relocation noted in registry_lifecycle.go).
//
// @Summary     Remove a plugin from a host
// @Description Needs plugins:manage.
// @ID          uninstall_plugin
// @Tags        plugins
// @Accept      json
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       agent_id path string true "Agent ID"
// @Param       plugin_id path string true "Plugin ID" example(com.example.disk-monitor)
// @Param       body body uninstallRequest false "purge_state also deletes the data of the plugin"
// @Success     200 {object} object{status=string,plugin_id=string}
// @Failure     400 {object} errorJSON "the agent has no such plugin"
// @Failure     403 {object} deniedJSON "missing plugins:manage"
// @Failure     404 {object} errorJSON "no such agent in the project, or it is offline"
// @Failure     502 {object} errorJSON "the agent failed"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/agents/{agent_id}/plugins/{plugin_id} [delete]
func (h *AgentPluginsHandler) Uninstall(c *gin.Context) {
	pluginID := c.Param("plugin_id")
	var body uninstallRequest
	_ = c.ShouldBindJSON(&body) // body is optional

	_, err := h.ops.UninstallPlugin.Do(c.Request.Context(), restCaller(c), &operations.UninstallPluginRequest{
		HostTarget: restAgentTarget(c), PluginID: pluginID, PurgeState: body.PurgeState,
	})
	if err != nil {
		writeError(c, err)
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
//
// @Summary     Turn a plugin on or off
// @Description A plugin that is off stays installed. Needs plugins:manage.
// @ID          enable_plugin
// @Tags        plugins
// @Accept      json
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       agent_id path string true "Agent ID"
// @Param       plugin_id path string true "Plugin ID" example(com.example.disk-monitor)
// @Param       body body enableRequest true "On or off"
// @Success     200 {object} object{status=string,plugin_id=string,enabled=bool}
// @Failure     400 {object} errorJSON "invalid body, or the agent has no such plugin"
// @Failure     403 {object} deniedJSON "missing plugins:manage"
// @Failure     404 {object} errorJSON "no such agent in the project, or it is offline"
// @Failure     502 {object} errorJSON "the agent failed"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/agents/{agent_id}/plugins/{plugin_id} [patch]
func (h *AgentPluginsHandler) Enable(c *gin.Context) {
	pluginID := c.Param("plugin_id")
	req := &operations.EnablePluginRequest{HostTarget: restAgentTarget(c), PluginID: pluginID}
	var body enableRequest
	if err := c.ShouldBindJSON(&body); err != nil {
		req.BadInput = `body must be {"enabled": bool}`
	}
	req.Enabled = body.Enabled

	if _, err := h.ops.EnablePlugin.Do(c.Request.Context(), restCaller(c), req); err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": "ok", "plugin_id": pluginID, "enabled": body.Enabled})
}
