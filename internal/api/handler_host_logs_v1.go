package api

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/logfwd"
	"github.com/WangYihang/Platypus/internal/logingest"
	"github.com/WangYihang/Platypus/internal/plugincompat"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
)

// HostLogsHandler serves the recent log lines a host's agent
// forwarded (#418) out of the server's in-memory window: the Web UI's
// logs view reads here instead of asking the agent.
type HostLogsHandler struct {
	db  *storage.DB
	hub *logingest.Hub
	// fwd sends the request to the replica holding the agent's link,
	// whose window has its lines (#425). Nil on a single server.
	fwd AgentRequestForwarder
}

// WithForwarder serves hosts whose agent another replica holds from
// that replica.
func (h *HostLogsHandler) WithForwarder(f AgentRequestForwarder) *HostLogsHandler {
	h.fwd = f
	return h
}

// NewHostLogsHandler builds the handler.
func NewHostLogsHandler(db *storage.DB, hub *logingest.Hub) *HostLogsHandler {
	return &HostLogsHandler{db: db, hub: hub}
}

// defaultHostLogsLimit is the number of lines returned without ?limit.
const defaultHostLogsLimit = 200

// hostLogForwarding tells the UI what to expect from a host.
type hostLogForwarding struct {
	// Supported is false for an agent that does not advertise log
	// forwarding: its window stays empty.
	Supported bool `json:"supported"`
	// Streaming is true while the agent has its log stream open.
	Streaming bool `json:"streaming"`
	// Level is the project's forwarding level.
	Level string `json:"level"`
}

type hostLogsResponse struct {
	Entries    []logingest.Entry `json:"entries"`
	Forwarding hostLogForwarding `json:"forwarding"`
}

// List handles GET /projects/:pid/hosts/:hid/logs?limit=N&plugin=ID&source=agent|plugin.
// Returns the newest forwarded lines (oldest first), at most limit
// (default 200, capped at the window size).
//
// @Summary     Recent log lines a host's agent forwarded
// @Description Newest forwarded agent and plugin log lines, oldest first, from the
// @Description server's in-memory window, plus whether the agent supports and is
// @Description currently streaming log forwarding.
// @Tags        hosts
// @Produce     json
// @Param       pid    path  string true  "Project ID"
// @Param       hid    path  string true  "Host ID"
// @Param       limit  query int    false "Max lines (default 200)"
// @Param       plugin query string false "Only lines from this plugin"
// @Param       source query string false "agent | plugin"
// @Success     200 {object} hostLogsResponse
// @Failure     404 {object} map[string]string
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/hosts/{hid}/logs [get]
func (h *HostLogsHandler) List(c *gin.Context) {
	pid := c.Param("pid")
	host, err := h.db.Hosts().GetByID(c.Request.Context(), c.Param("hid"))
	if errors.Is(err, storage.ErrNotFound) || (err == nil && host.ProjectID != pid) {
		c.JSON(http.StatusNotFound, gin.H{"error": "host not found"})
		return
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "lookup host"})
		return
	}
	if forwardToAgentReplica(c, h.fwd, host.AgentID) {
		return
	}
	resp := hostLogsResponse{
		Entries: []logingest.Entry{},
		Forwarding: hostLogForwarding{
			Supported: plugincompat.Resolve(host.AgentSupport).HasFeature(plugincompat.FeatureLogForward),
			Level:     string(projectLogLevel(c.Request.Context(), h.db, pid)),
		},
	}
	if host.AgentID != "" {
		resp.Entries = h.hub.Recent(host.AgentID, logingest.Query{
			Limit:  int(parseUintQuery(c, "limit", defaultHostLogsLimit)),
			Plugin: logfwd.NormalizeLabel(c.Query("plugin"), true),
			Source: c.Query("source"),
		})
		resp.Forwarding.Streaming = h.hub.Status(host.AgentID).Streaming
	}
	c.JSON(http.StatusOK, resp)
}

// RegisterV1HostLogsRoutes mounts GET /api/v1/projects/:pid/hosts/:hid/logs.
// Project admins only, like the per-plugin log ring it replaces in the
// UI: host and plugin logs can carry operational detail viewers do not
// otherwise see.
func RegisterV1HostLogsRoutes(engine *gin.Engine, h *HostLogsHandler, rbac *RBAC) {
	admin := engine.Group("/api/v1/projects/:pid/hosts")
	admin.Use(rbac.RequireAuth(), rbac.RequireProjectRole("pid", user.RoleAdmin))
	admin.GET("/:hid/logs", h.List)
}
