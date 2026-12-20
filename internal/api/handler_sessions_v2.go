package api

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/ipinfo"
	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/storage"
)

// SessionsV2Handler exposes per-project + per-host session queries
// and the project-scoped dispatch route. Each route is a thin adapter
// over an operation (internal/operations): list_sessions,
// list_host_sessions and dispatch authorize, query and fan out.
type SessionsV2Handler struct {
	links *core.AgentLinkService
	ops   *operations.Service
}

func NewSessionsV2Handler(links *core.AgentLinkService) *SessionsV2Handler {
	return &SessionsV2Handler{links: links}
}

type sessionResponse struct {
	ID             string       `json:"id"`
	ProjectID      string       `json:"project_id"`
	IngressAddr    string       `json:"ingress_addr"`
	HostID         string       `json:"host_id"`
	Alias          string       `json:"alias,omitempty"`
	User           string       `json:"user,omitempty"`
	RemoteAddr     string       `json:"remote_addr,omitempty"`
	RemoteInfo     *ipinfo.Info `json:"remote_info,omitempty"`
	Version        string       `json:"version,omitempty"`
	GroupDispatch  bool         `json:"group_dispatch"`
	ConnectedAt    time.Time    `json:"connected_at"`
	DisconnectedAt *time.Time   `json:"disconnected_at,omitempty"`
}

func toSessionResponse(s *storage.Session) sessionResponse {
	resp := sessionResponse{
		ID: s.ID, ProjectID: s.ProjectID, IngressAddr: s.IngressAddr, HostID: s.HostID,
		Alias: s.Alias, User: s.User, RemoteAddr: s.RemoteAddr, Version: s.Version,
		GroupDispatch: s.GroupDispatch,
		ConnectedAt:   s.ConnectedAt, DisconnectedAt: s.DisconnectedAt,
	}
	if s.RemoteAddr != "" {
		info := ipinfo.Lookup(s.RemoteAddr)
		resp.RemoteInfo = &info
	}
	return resp
}

// writeSessionsOpError writes an operation error as the JSON
// {"error": ...} body these routes have always used.
func writeSessionsOpError(c *gin.Context, err error) {
	if writeOpRefusal(c, err) {
		return
	}
	writeOpJSONError(c, err)
}

// sessionsResponse renders a page of sessions.
func sessionsResponse(c *gin.Context, res *operations.Sessions) {
	out := make([]sessionResponse, 0, len(res.Sessions))
	for _, s := range res.Sessions {
		out = append(out, toSessionResponse(s))
	}
	c.JSON(http.StatusOK, gin.H{"sessions": out, "next_cursor": res.NextCursor})
}

// sessionPage reads the shared keyset-pagination query params
// (?limit=N, ?cursor=…); the operation validates them.
func sessionPage(c *gin.Context) operations.SessionPage {
	return operations.SessionPage{Limit: c.Query("limit"), Cursor: c.Query("cursor")}
}

// ListForHost handles GET /projects/:pid/hosts/:hid/sessions. Returns
// every session (live + historical) for the given host, newest first.
// The host must belong to :pid (else 404 "host not found").
func (h *SessionsV2Handler) ListForHost(c *gin.Context) {
	res, err := h.ops.ListHostSessions.Do(c.Request.Context(), restCaller(c), &operations.ListHostSessionsRequest{
		HostTarget:  operations.HostTarget{Project: c.Param("pid"), HostID: c.Param("hid")},
		SessionPage: sessionPage(c),
	})
	if err != nil {
		writeSessionsOpError(c, err)
		return
	}
	sessionsResponse(c, res)
}

type dispatchV2Request struct {
	Command string `json:"command" binding:"required"`
	Timeout int    `json:"timeout"` // seconds; defaults to 3
}

// dispatchV2Result is one session's outcome on the wire.
type dispatchV2Result = operations.DispatchReply

// Dispatch handles POST /projects/:pid/dispatch. Runs the command against
// every live session in the project whose group_dispatch flag is on,
// returning per-session output (or a timeout error) without giving up
// on the whole batch if one session hangs. A body that does not decode
// or names no command is answered "command is required", unless the
// caller would be refused.
func (h *SessionsV2Handler) Dispatch(c *gin.Context) {
	op := &operations.DispatchRequest{Project: c.Param("pid")}
	var req dispatchV2Request
	if err := c.ShouldBindJSON(&req); err != nil {
		writeUnparsed(c, h.ops.Dispatch.Check(c.Request.Context(), restCaller(c), op),
			http.StatusBadRequest, gin.H{"error": "command is required"})
		return
	}
	op.Command, op.Timeout = req.Command, req.Timeout
	res, err := h.ops.Dispatch.Do(c.Request.Context(), restCaller(c), op)
	if err != nil {
		writeSessionsOpError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"count": len(res.Results), "results": res.Results})
}

// ListForProject handles GET /projects/:pid/sessions. Returns sessions
// across the whole project, newest first, with optional filters:
//
//	?live=true    only currently-connected sessions
//	?live=false   only closed sessions
//	?since=ISO    only sessions whose connected_at is >= the timestamp
//	?limit=N      page size (default 50, max 200)
//	?cursor=…     opaque keyset cursor from a prior page's next_cursor
//
// The response carries next_cursor ("" when the last page was
// returned). Backs SessionsPage and the dashboard time-series chart.
// A live listing keeps only sessions whose agent link is registered
// right now (the operation checks it).
func (h *SessionsV2Handler) ListForProject(c *gin.Context) {
	res, err := h.ops.ListSessions.Do(c.Request.Context(), restCaller(c), &operations.ListSessionsRequest{
		Project: c.Param("pid"), SessionPage: sessionPage(c),
		Live: c.Query("live"), Since: c.Query("since"),
	})
	if err != nil {
		writeSessionsOpError(c, err)
		return
	}
	sessionsResponse(c, res)
}

// RegisterV1ProjectSessionsRoutes mounts the per-project session routes.
// They carry authentication only: listing needs hosts:read in :pid,
// dispatch hosts:exec, which the operations check (#441).
func RegisterV1ProjectSessionsRoutes(engine *gin.Engine, h *SessionsV2Handler, rbac *RBAC) {
	h.ops = newRESTOperations(rbac, h.links, nil)
	engine.GET("/api/v1/projects/:pid/sessions", rbac.RequireAuth(), h.ListForProject)
	engine.GET("/api/v1/projects/:pid/hosts/:hid/sessions", rbac.RequireAuth(), h.ListForHost)
	engine.POST("/api/v1/projects/:pid/dispatch", rbac.RequireAuth(), h.Dispatch)
}
