package api

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/operations"
)

// List handles GET .../plugins. Returns the agent's installed-plugin
// inventory as a JSON array. Maps directly onto the agent's
// PluginListResponse.
func (h *AgentPluginsHandler) List(c *gin.Context) {
	res, err := h.ops.ListPlugins.Do(c.Request.Context(), restCaller(c), &operations.PluginsRequest{
		HostTarget: restAgentTarget(c),
	})
	if err != nil {
		writePluginError(c, err)
		return
	}
	out := make([]pluginInfoJSON, 0, len(res.Plugins))
	for _, p := range res.Plugins {
		out = append(out, toPluginInfoJSON(p))
	}
	c.JSON(http.StatusOK, gin.H{"plugins": out})
}

// pluginLogEntryJSON mirrors PluginLogEntry. Same schema-isolation
// reason as pluginInfoJSON.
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
func (h *AgentPluginsHandler) Logs(c *gin.Context) {
	res, err := h.ops.PluginLogs.Do(c.Request.Context(), restCaller(c), &operations.PluginLogsRequest{
		HostTarget: restAgentTarget(c),
		PluginID:   c.Param("plugin_id"),
		Tail:       uint32(parseUintQuery(c, "tail", 0)),
	})
	if err != nil {
		writePluginError(c, err)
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
