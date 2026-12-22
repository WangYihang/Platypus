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
	HostName       string       `json:"host_name,omitempty"`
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

// sessionsResponse renders a page of sessions.
func sessionsResponse(c *gin.Context, res *operations.Sessions) {
	out := make([]sessionResponse, 0, len(res.Sessions))
	for _, s := range res.Sessions {
		row := toSessionResponse(s)
		row.HostName = res.HostNames[s.HostID]
		out = append(out, row)
	}
	c.JSON(http.StatusOK, gin.H{"sessions": out, "next_cursor": res.NextCursor})
}

// ListForHost handles GET /projects/:pid/hosts/:hid/sessions. Returns
// every session (live + historical) for the given host, newest first.
// The host must belong to :pid (else 404 "host not found").
//
// @Summary     List the connections of a host
// @Description Newest first. next_cursor is "" on the last page. Needs hosts:read.
// @ID          list_host_sessions
// @Tags        sessions
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       hid path string true "Host ID"
// @Param       limit query int false "Page size (default 50, max 200)"
// @Param       cursor query string false "next_cursor of the previous page"
// @Success     200 {object} object{sessions=[]sessionResponse,next_cursor=string}
// @Failure     400 {object} errorJSON "invalid cursor"
// @Failure     403 {object} deniedJSON "missing hosts:read"
// @Failure     404 {object} errorJSON "no such project or host"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/hosts/{hid}/sessions [get]
func (h *SessionsV2Handler) ListForHost(c *gin.Context) {
	res, err := h.ops.ListHostSessions.Do(c.Request.Context(), restCaller(c), &operations.ListHostSessionsRequest{
		HostTarget: operations.HostTarget{Project: c.Param("pid"), HostID: c.Param("hid")},
		ListPage:   listPage(c),
	})
	if err != nil {
		writeError(c, err)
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
//
// @Summary     Run a command on every connected host with group dispatch
// @Description Waits for all; a host that fails or takes too long has an error in its
// @Description result. To choose hosts and keep the results, use a bulk task. Needs
// @Description hosts:exec.
// @ID          dispatch
// @Tags        sessions
// @Accept      json
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       body body dispatchV2Request true "The command, and a timeout in seconds (default 3)"
// @Success     200 {object} object{count=int,results=[]operations.DispatchReply}
// @Failure     400 {object} errorJSON "no command"
// @Failure     403 {object} deniedJSON "missing hosts:exec"
// @Failure     404 {object} errorJSON "no such project"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/dispatch [post]
func (h *SessionsV2Handler) Dispatch(c *gin.Context) {
	op := &operations.DispatchRequest{Project: c.Param("pid")}
	var req dispatchV2Request
	if err := c.ShouldBindJSON(&req); err != nil {
		writeUnparsed(c, h.ops.Dispatch.Check(c.Request.Context(), restCaller(c), op), "command is required")
		return
	}
	op.Command, op.Timeout = req.Command, req.Timeout
	res, err := h.ops.Dispatch.Do(c.Request.Context(), restCaller(c), op)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"count": len(res.Results), "results": res.Results})
}

// ListForProject handles GET /projects/:pid/sessions. Returns sessions
// across the whole project with optional filters:
//
//	?live=true    only currently-connected sessions
//	?live=false   only closed sessions
//	?since=ISO    only sessions whose connected_at is >= the timestamp
//	?q=text       only sessions with text in their id, user, address or
//	              alias, or in their host's hostname or alias
//	?host_id=ID   only this host's sessions
//	?user=name    only sessions of this user name
//	?sort=connected_at&desc=true   the order; newest first without it
//	?limit=N      page size (default 50, max 200)
//	?cursor=…     opaque keyset cursor from a prior page's next_cursor
//
// The response carries next_cursor ("" when the last page was
// returned). Backs SessionsPage.
// A live listing keeps only sessions whose agent link is registered
// right now (the operation checks it).
//
// @Summary     List the connections of the hosts of a project
// @Description Newest first unless sort says otherwise. next_cursor is "" on the last
// @Description page. Needs hosts:read.
// @ID          list_sessions
// @Tags        sessions
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       live query bool false "Only open (true) or closed (false) ones"
// @Param       since query string false "Only those opened at or after this time (RFC3339)"
// @Param       q query string false "Text in the id, user, address, alias or host name"
// @Param       host_id query string false "Only this host"
// @Param       user query string false "Only this user on the host"
// @Param       sort query string false "Order by this column" Enums(connected_at)
// @Param       desc query bool false "Reverse the order"
// @Param       limit query int false "Page size (default 50, max 200)"
// @Param       cursor query string false "next_cursor of the previous page"
// @Success     200 {object} object{sessions=[]sessionResponse,next_cursor=string}
// @Failure     400 {object} errorJSON "invalid filter, sort or cursor"
// @Failure     403 {object} deniedJSON "missing hosts:read"
// @Failure     404 {object} errorJSON "no such project"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/sessions [get]
func (h *SessionsV2Handler) ListForProject(c *gin.Context) {
	res, err := h.ops.ListSessions.Do(c.Request.Context(), restCaller(c), &operations.ListSessionsRequest{
		Project: c.Param("pid"), ListPage: listPage(c),
		Live: c.Query("live"), Since: c.Query("since"), Query: c.Query("q"),
		HostID: c.Query("host_id"), User: c.Query("user"), SortBy: sortBy(c),
	})
	if err != nil {
		writeError(c, err)
		return
	}
	sessionsResponse(c, res)
}

// Stats handles GET /projects/:pid/sessions/stats: the sessions of the
// last 24 hours counted per hour, the hosts that opened the most, and
// how many sessions are live now. Backs the dashboard.
//
// @Summary     Get numbers about the connections of a project
// @Description How many were opened per hour, how many are open now, which hosts opened
// @Description the most, and the last ones. Needs hosts:read.
// @ID          session_stats
// @Tags        sessions
// @Produce     json
// @Param       pid path string true "Project ID"
// @Success     200 {object} operations.SessionStats
// @Failure     403 {object} deniedJSON "missing hosts:read"
// @Failure     404 {object} errorJSON "no such project"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/sessions/stats [get]
func (h *SessionsV2Handler) Stats(c *gin.Context) {
	res, err := h.ops.SessionStats.Do(c.Request.Context(), restCaller(c), &operations.SessionStatsRequest{Project: c.Param("pid")})
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, res)
}

// RegisterV1ProjectSessionsRoutes mounts the per-project session routes.
// They carry authentication only: listing needs hosts:read in :pid,
// dispatch hosts:exec, which the operations check (#441).
func RegisterV1ProjectSessionsRoutes(engine *gin.Engine, h *SessionsV2Handler, rbac *RBAC) {
	h.ops = newRESTOperations(rbac, h.links, nil)
	engine.GET("/api/v1/projects/:pid/sessions", rbac.RequireAuth(), h.ListForProject)
	engine.GET("/api/v1/projects/:pid/sessions/stats", rbac.RequireAuth(), h.Stats)
	engine.GET("/api/v1/projects/:pid/hosts/:hid/sessions", rbac.RequireAuth(), h.ListForHost)
	engine.POST("/api/v1/projects/:pid/dispatch", rbac.RequireAuth(), h.Dispatch)
}
