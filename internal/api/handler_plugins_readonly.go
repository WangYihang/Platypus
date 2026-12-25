package api

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/operations"
)

// List handles GET .../plugins. Returns the agent's installed-plugin
// inventory as a JSON array, each plugin with its publisher key's
// status.
//
// @Summary     List the plugins of a host
// @Description Needs plugins:read.
// @ID          list_plugins
// @Tags        plugins
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       agent_id path string true "Agent ID"
// @Success     200 {object} object{plugins=[]operations.InstalledPlugin}
// @Failure     403 {object} deniedJSON "missing plugins:read"
// @Failure     404 {object} errorJSON "no such agent in the project, or it is offline"
// @Failure     502 {object} errorJSON "the agent failed"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/agents/{agent_id}/plugins [get]
func (h *AgentPluginsHandler) List(c *gin.Context) {
	res, err := h.ops.ListPlugins.Do(c.Request.Context(), restCaller(c), &operations.PluginsRequest{
		HostTarget: restAgentTarget(c),
	})
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"plugins": res.Plugins})
}

// Reports handles GET /api/v1/projects/:pid/agents/:agent_id/plugin_reports.
//
// @Summary     List the plugins of an agent that have a report
// @Description The enabled plugins with a method "report". It needs the permission to call
// @Description plugins, as the report itself does, and not the one to see all plugins.
// @ID          plugin_reports
// @Tags        plugins
// @Produce     json
// @Param       pid      path string true "Project ID"
// @Param       agent_id path string true "Agent ID"
// @Success     200 {object} operations.PluginReports
// @Failure     403 {object} deniedJSON
// @Failure     404 {object} errorJSON
// @Failure     502 {object} errorJSON
// @Failure     503 {object} errorJSON
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/agents/{agent_id}/plugin_reports [get]
func (h *AgentPluginsHandler) Reports(c *gin.Context) {
	res, err := h.ops.PluginReports.Do(c.Request.Context(), restCaller(c), &operations.PluginsRequest{HostTarget: restAgentTarget(c)})
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, res)
}

// pluginLogEntryJSON mirrors PluginLogEntry, so protobuf field-tag
// changes do not leak into the public API.
type pluginLogEntryJSON struct {
	UnixNano      int64  `json:"unix_nano"`
	Level         string `json:"level"`
	Message       string `json:"message"`
	CorrelationID string `json:"correlation_id,omitempty"`
}

// Logs handles GET .../plugins/:plugin_id/logs?tail=N. Pulls the most
// recent N log entries from the agent's per-plugin in-memory ring.
// tail=0 / unset returns everything currently buffered (capped
// agent-side).
//
// @Summary     Read the log of a plugin
// @Description What the agent keeps in memory, oldest first. Needs plugins:read.
// @ID          plugin_logs
// @Tags        plugins
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       agent_id path string true "Agent ID"
// @Param       plugin_id path string true "Plugin ID" example(com.example.disk-monitor)
// @Param       tail query int false "Only this many of the newest entries; 0 for all"
// @Success     200 {object} object{entries=[]pluginLogEntryJSON}
// @Failure     400 {object} errorJSON "the agent has no such plugin"
// @Failure     403 {object} deniedJSON "missing plugins:read"
// @Failure     404 {object} errorJSON "no such agent in the project, or it is offline"
// @Failure     502 {object} errorJSON "the agent failed"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/agents/{agent_id}/plugins/{plugin_id}/logs [get]
func (h *AgentPluginsHandler) Logs(c *gin.Context) {
	res, err := h.ops.PluginLogs.Do(c.Request.Context(), restCaller(c), &operations.PluginLogsRequest{
		HostTarget: restAgentTarget(c),
		PluginID:   c.Param("plugin_id"),
		Tail:       uint32(parseUintQuery(c, "tail", 0)),
	})
	if err != nil {
		writeError(c, err)
		return
	}
	out := make([]pluginLogEntryJSON, 0, len(res.Entries))
	for _, e := range res.Entries {
		out = append(out, pluginLogEntryJSON{
			UnixNano:      e.GetUnixNano(),
			Level:         e.GetLevel(),
			Message:       e.GetMessage(),
			CorrelationID: e.GetCorrelationId(),
		})
	}
	c.JSON(http.StatusOK, gin.H{"entries": out})
}

// parseUintQuery reads c.Query(key) as an unsigned int with a default.
// Defensive against operators passing junk in URL params; rather than
// 400ing on a typo, falls back to the default and lets the caller
// re-issue with the right value.
func parseUintQuery(c *gin.Context, key string, def uint64) uint64 {
	v := c.Query(key)
	if v == "" {
		return def
	}
	var out uint64
	for i := 0; i < len(v); i++ {
		ch := v[i]
		if ch < '0' || ch > '9' {
			return def
		}
		out = out*10 + uint64(ch-'0')
	}
	return out
}
