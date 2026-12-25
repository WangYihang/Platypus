package api

import (
	"maps"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/logingest"
	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/storage"
)

// HostLogsHandler serves the recent log lines a host's agent
// forwarded out of the server's in-memory window: the Web UI's
// logs view reads here instead of asking the agent.
type HostLogsHandler struct {
	ops *operations.Service
	// fwd sends the request to the replica holding the agent's link,
	// whose window has its lines. Nil on a single server.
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
	return &HostLogsHandler{ops: operations.New(operations.Deps{DB: db, Logs: hub})}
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
	Level string `json:"level" enums:"off,error,warn,info,debug"`
}

type hostLogsResponse struct {
	Entries    []logingest.Entry `json:"entries"`
	Forwarding hostLogForwarding `json:"forwarding"`
	// Counts is how many lines the server keeps from each plugin, by its ID,
	// and from the agent itself, as "agent".
	Counts map[string]int `json:"counts"`
	// Since is when the server started: it has no line from before.
	Since time.Time `json:"since"`
}

// List handles GET /projects/:pid/hosts/:hid/logs?limit=N&plugin=ID&source=agent|plugin.
// Returns the newest forwarded lines (oldest first), at most limit
// (default 200, capped at the window size).
//
// @Summary     Recent log lines a host's agent forwarded
// @Description Newest forwarded agent and plugin log lines, oldest first, from the
// @Description server's in-memory window, how many lines each plugin has there, plus whether the agent supports and is
// @Description currently streaming log forwarding.
// @ID          host_logs
// @Tags        hosts
// @Produce     json
// @Param       pid    path  string true  "Project ID"
// @Param       hid    path  string true  "Host ID"
// @Param       limit  query int    false "Max lines (default 200)"
// @Param       plugin query string false "Only lines from this plugin"
// @Param       source query string false "agent | plugin"
// @Success     200 {object} hostLogsResponse
// @Failure     404 {object} errorJSON
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/hosts/{hid}/logs [get]
func (h *HostLogsHandler) List(c *gin.Context) {
	res, err := h.ops.HostLogs.Do(c.Request.Context(), restCaller(c), &operations.HostLogsRequest{
		HostTarget: restHostTarget(c),
		Limit:      int(parseUintQuery(c, "limit", defaultHostLogsLimit)),
		Plugin:     c.Query("plugin"),
		Source:     c.Query("source"),
		Relay:      func(agentID string) bool { return forwardToAgentReplica(c, h.fwd, agentID) },
	})
	if err != nil {
		writeError(c, err)
		return
	}
	if res.Relayed {
		return
	}
	counts := maps.Clone(res.Counts)
	if n, ok := counts[""]; ok {
		delete(counts, "")
		counts["agent"] = n
	}
	c.JSON(http.StatusOK, hostLogsResponse{
		Entries: res.Entries,
		Counts:  counts,
		Since:   res.Since,
		Forwarding: hostLogForwarding{
			Supported: res.Supported,
			Streaming: res.Streaming,
			Level:     string(res.Level),
		},
	})
}

// RegisterV1HostLogsRoutes mounts GET /api/v1/projects/:pid/hosts/:hid/logs.
// Authentication only: the operation needs hosts:logs, which the
// builtin admin role holds (host and plugin logs can carry operational
// detail viewers do not otherwise see).
func RegisterV1HostLogsRoutes(engine *gin.Engine, h *HostLogsHandler, rbac *RBAC) {
	g := engine.Group("/api/v1/projects/:pid/hosts")
	g.Use(rbac.RequireAuth())
	g.GET("/:hid/logs", h.List)
}
