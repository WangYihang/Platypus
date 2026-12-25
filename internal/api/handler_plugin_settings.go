package api

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/operations"
)

type pluginSettingsRequest struct {
	// Digest is that of the GET: of the version, the publisher and the
	// permissions of the plugin which the settings are for.
	Digest string `json:"digest" binding:"required" example:"5f2b9c0d1e3a47586970a1b2c3d4e5f6"`
	// Settings are a value for each setting. A field of secret_fields takes
	// {"$secret": "sec_..."}, a secret of the project.
	Settings map[string]any `json:"settings" binding:"required"`
}

// Settings handles GET .../plugins/:plugin_id/settings.
//
// @Summary     Read the settings of a plugin
// @Description The settings of this plugin on this host, and their JSON Schema. A secret shows as
// @Description {"$secret": "sec_..."}, never with its value. need says why the plugin does not get them:
// @Description secret_gone, a secret was revoked; plugin_changed, the plugin may do more than when the
// @Description secret was chosen, or its publisher or schema is another. Send digest back to save: it is of
// @Description the version, the publisher and the permissions answered here. Needs plugins:read.
// @ID          get_plugin_settings
// @Tags        plugins
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       agent_id path string true "Agent ID"
// @Param       plugin_id path string true "Plugin ID" example(com.example.disk-monitor)
// @Success     200 {object} operations.PluginSettings
// @Failure     403 {object} deniedJSON "missing plugins:read"
// @Failure     404 {object} errorJSON "no such agent in the project, no such plugin on it, or it is offline"
// @Failure     502 {object} errorJSON "the agent failed"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/agents/{agent_id}/plugins/{plugin_id}/settings [get]
func (h *AgentPluginsHandler) Settings(c *gin.Context) {
	res, err := h.ops.GetPluginSettings.Do(c.Request.Context(), restCaller(c), &operations.PluginSettingsRequest{
		HostTarget: restAgentTarget(c), PluginID: c.Param("plugin_id"),
	})
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, res)
}

// SaveSettings handles PUT .../plugins/:plugin_id/settings.
//
// @Summary     Save the settings of a plugin
// @Description Replaces all settings of this plugin on this host and sends them to it; {} takes them away.
// @Description The plugin, and whoever controls the host, can read the value of each secret named here.
// @Description not_sent says why the host does not have them yet: it gets them when it connects.
// @Description Needs plugins:manage; to name a secret, also projects:secrets.
// @ID          save_plugin_settings
// @Tags        plugins
// @Accept      json
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       agent_id path string true "Agent ID"
// @Param       plugin_id path string true "Plugin ID" example(com.example.disk-monitor)
// @Param       body body pluginSettingsRequest true "Digest and settings"
// @x-example   {"digest":"5f2b9c0d1e3a47586970a1b2c3d4e5f6","settings":{"url":"https://hooks.example.com","password":{"$secret":"sec_01"}}}
// @Success     200 {object} operations.PluginSettings
// @Failure     400 {object} errorJSON "settings that do not fit the schema, a value in a field that takes a secret, or no such secret"
// @Failure     403 {object} deniedJSON "missing plugins:manage, or projects:secrets to name a secret"
// @Failure     404 {object} errorJSON "no such agent in the project, no such plugin on it, or it is offline"
// @Failure     409 {object} errorJSON "the plugin has changed, look again: another version, publisher or permissions"
// @Failure     502 {object} errorJSON "the agent failed"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/agents/{agent_id}/plugins/{plugin_id}/settings [put]
func (h *AgentPluginsHandler) SaveSettings(c *gin.Context) {
	req := &operations.SavePluginSettingsRequest{HostTarget: restAgentTarget(c), PluginID: c.Param("plugin_id")}
	var body pluginSettingsRequest
	if err := c.ShouldBindJSON(&body); err != nil {
		req.BadInput = `body must be {"digest": "...", "settings": {...}}`
	}
	req.Digest, req.Settings = body.Digest, body.Settings
	res, err := h.ops.SavePluginSettings.Do(c.Request.Context(), restCaller(c), req)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, res)
}
