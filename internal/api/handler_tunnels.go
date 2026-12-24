package api

import (
	"context"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/drain"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/settings"
	"github.com/WangYihang/Platypus/internal/storage"
)

// Port forwarding: the operations decide, and serve the WebSocket.

type openTunnelRequest struct {
	Host string `json:"host" binding:"required" example:"web-1"` // its id, or its name if no other host has it
	Mode string `json:"mode" binding:"required" enums:"ports,socks"`
}

type openTunnelResponse struct {
	ID        string    `json:"id"`
	Code      string    `json:"code"`
	ExpiresAt time.Time `json:"expires_at"`
}

type tunnelResponse struct {
	ID        string    `json:"id"`
	HostID    string    `json:"host_id"`
	Hostname  string    `json:"hostname"`
	UserID    string    `json:"user_id"`
	Username  string    `json:"username"`
	Mode      string    `json:"mode" enums:"ports,socks"`
	StartedAt time.Time `json:"started_at"`
}

type tunnelPolicyRequest struct {
	Enabled *bool     `json:"enabled" binding:"required"`
	Targets *[]string `json:"targets" binding:"required" example:"host:80,db.internal:5432"`
}

type tunnelPolicyResponse struct {
	// ServerEnabled is the switch of the server; both must be on.
	ServerEnabled bool                      `json:"server_enabled"`
	Enabled       bool                      `json:"enabled"`
	Targets       []operations.TunnelTarget `json:"targets"`
}

type tunnelsHandler struct {
	ops *operations.Service
	// connects limits connect, which asks for no sign-in, by address.
	connects *rpcThrottle
}

// open handles POST /projects/:pid/tunnels.
//
// @Summary     Open a tunnel
// @Description Forwards ports through a host. The answer has a code that connects the
// @Description tunnel once, within a minute, at /api/v1/tunnels/{id}/ws. Needs tunnels:open.
// @ID          open_tunnel
// @Tags        tunnels
// @Accept      json
// @Produce     json
// @Param       pid  path string            true "Project id"
// @Param       body body openTunnelRequest true "Host and mode"
// @Success     201 {object} openTunnelResponse
// @Failure     400 {object} errorJSON "no host, or an unknown mode"
// @Failure     403 {object} deniedJSON "missing tunnels:open"
// @Failure     404 {object} errorJSON "no such project or host, or the host is offline"
// @Failure     409 {object} errorJSON "port forwarding is off, or a limit is reached"
// @Failure     501 {object} errorJSON "the agent is too old, or was started with --no-forwarding"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/tunnels [post]
func (h *tunnelsHandler) open(c *gin.Context) {
	var req openTunnelRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeUnparsed(c, h.ops.OpenTunnel.Check(c.Request.Context(), restCaller(c), &operations.OpenTunnelRequest{
			Project: c.Param("pid"), Host: req.Host,
		}), "%s", err)
		return
	}
	res, err := h.ops.OpenTunnel.Do(c.Request.Context(), restCaller(c), &operations.OpenTunnelRequest{
		Project: c.Param("pid"), Host: req.Host, Mode: req.Mode,
	})
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusCreated, openTunnelResponse{ID: res.ID, Code: res.Code, ExpiresAt: res.ExpiresAt})
}

// list handles GET /projects/:pid/tunnels.
//
// @Summary     List open tunnels
// @Description The caller's own; with projects:settings those of everyone in the project.
// @ID          list_tunnels
// @Tags        tunnels
// @Produce     json
// @Param       pid path string true "Project id"
// @Success     200 {object} object{tunnels=[]tunnelResponse}
// @Failure     404 {object} errorJSON "no such project"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/tunnels [get]
func (h *tunnelsHandler) list(c *gin.Context) {
	res, err := h.ops.ListTunnels.Do(c.Request.Context(), restCaller(c), &operations.ProjectRequest{Project: c.Param("pid")})
	if err != nil {
		writeError(c, err)
		return
	}
	out := make([]tunnelResponse, 0, len(res.Tunnels))
	for _, t := range res.Tunnels {
		out = append(out, toTunnelResponse(t))
	}
	c.JSON(http.StatusOK, gin.H{"tunnels": out})
}

func toTunnelResponse(t *storage.Tunnel) tunnelResponse {
	return tunnelResponse{
		ID: t.ID, HostID: t.HostID, Hostname: t.Hostname, UserID: t.UserID, Username: t.Username, Mode: t.Mode,
		StartedAt: time.UnixMilli(t.ConnectedAtMs).UTC(),
	}
}

// end handles DELETE /projects/:pid/tunnels/:id.
//
// @Summary     End a tunnel
// @Description Cuts it and every connection in it. Somebody else's needs projects:settings; a
// @Description token needs tunnels:open or projects:settings.
// @ID          end_tunnel
// @Tags        tunnels
// @Param       pid path string true "Project id"
// @Param       id  path string true "Tunnel id"
// @Success     204
// @Failure     403 {object} deniedJSON "somebody else's, or a token without tunnels:open"
// @Failure     404 {object} errorJSON "no such tunnel, or it ended before"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/tunnels/{id} [delete]
func (h *tunnelsHandler) end(c *gin.Context) {
	if _, err := h.ops.EndTunnel.Do(c.Request.Context(), restCaller(c), &operations.TunnelRequest{Project: c.Param("pid"), ID: c.Param("id")}); err != nil {
		writeError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

// policy handles GET /projects/:pid/tunnel_policy.
//
// @Summary     Read the port forwarding settings of a project
// @Description The switch and the targets that tunnels may reach. A target marked metadata
// @Description opens a cloud metadata service, and with it the machine's cloud credentials.
// @ID          get_tunnel_policy
// @Tags        tunnels
// @Produce     json
// @Param       pid path string true "Project id"
// @Success     200 {object} tunnelPolicyResponse
// @Failure     404 {object} errorJSON "no such project"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/tunnel_policy [get]
func (h *tunnelsHandler) policy(c *gin.Context) {
	res, err := h.ops.GetTunnelPolicy.Do(c.Request.Context(), restCaller(c), &operations.ProjectRequest{Project: c.Param("pid")})
	writeTunnelPolicy(c, res, err)
}

func writeTunnelPolicy(c *gin.Context, p *operations.TunnelPolicyView, err error) {
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, tunnelPolicyResponse{ServerEnabled: p.ServerEnabled, Enabled: p.Enabled, Targets: p.Targets})
}

// setPolicy handles PUT /projects/:pid/tunnel_policy.
//
// @Summary     Change the port forwarding settings of a project
// @Description Replaces the switch and the targets, also for open tunnels. A target is
// @Description ports with an address range (10.0.3.0/24:443,8000-8100), a name
// @Description (db.internal:5432, *.internal:443) or host for the host itself (host:80).
// @Description Needs projects:settings.
// @ID          set_tunnel_policy
// @Tags        tunnels
// @Accept      json
// @Produce     json
// @Param       pid  path string              true "Project id"
// @Param       body body tunnelPolicyRequest true "Switch and targets"
// @Success     200 {object} tunnelPolicyResponse
// @Failure     400 {object} errorJSON "a target cannot be read"
// @Failure     403 {object} deniedJSON "missing projects:settings"
// @Failure     404 {object} errorJSON "no such project"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/tunnel_policy [put]
func (h *tunnelsHandler) setPolicy(c *gin.Context) {
	req := tunnelPolicyRequest{}
	op := &operations.SetTunnelPolicyRequest{Project: c.Param("pid")}
	if err := c.ShouldBindJSON(&req); err != nil {
		writeUnparsed(c, h.ops.SetTunnelPolicy.Check(c.Request.Context(), restCaller(c), op), "%s", err)
		return
	}
	op.Enabled, op.Targets = req.Enabled, req.Targets
	res, err := h.ops.SetTunnelPolicy.Do(c.Request.Context(), restCaller(c), op)
	writeTunnelPolicy(c, res, err)
}

// connect handles GET /tunnels/:id/ws. The code of open_tunnel is the
// credential, so it is no route for a browser.
//
// @Summary     Connect a tunnel
// @Description A WebSocket that carries the connections of a tunnel. Send the code of
// @Description open_tunnel as bearer token, and with bind the address that is listened on.
// @ID          connect_tunnel
// @Tags        tunnels
// @Param       id   path  string true  "Tunnel id"
// @Param       bind query string false "Where the client listens, for the activity log"
// @Success     200 "never: it answers 101 and becomes the WebSocket"
// @Failure     400 {object} errorJSON "no code"
// @Failure     401 {object} errorJSON "the code is wrong, too old or was used before"
// @Failure     403 {object} deniedJSON "whoever opened it may no longer"
// @Failure     404 {object} errorJSON "the host is offline"
// @Failure     409 {object} errorJSON "port forwarding was turned off meanwhile"
// @Failure     429 {object} errorJSON "too many connected from this address, after Retry-After"
// @Router      /api/v1/tunnels/{id}/ws [get]
func (h *tunnelsHandler) connect(c *gin.Context) {
	if from := addressBlock(c.ClientIP()); !h.connects.Allow(from) {
		err := operations.Errorf(apierror.CodeRateLimited, "too many tunnels were connected from this address: try again in a moment")
		err.RetryAfter = h.connects.RetryAfter(from)
		writeError(c, err)
		return
	}
	code, _ := strings.CutPrefix(c.GetHeader("Authorization"), "Bearer ")
	t, err := h.ops.ConnectTunnel.Do(c.Request.Context(), publicCaller(c), &operations.ConnectTunnelRequest{
		ID: c.Param("id"), Code: code, Bind: c.Query("bind"),
	})
	if err != nil {
		writeError(c, err)
		return
	}
	ws, err := websocket.Accept(c.Writer, c.Request, wsAcceptOptions())
	if err != nil {
		log.Warn("tunnel: ws upgrade: %v", err)
		t.Abandon(c.Request.Context())
		return
	}
	defer func() { _ = ws.CloseNow() }()
	defer drain.FromContext(c.Request.Context()).Track()()
	// Not the request's context: ending a read drops the connection without
	// a close frame.
	conn := &tunnelConn{Conn: websocket.NetConn(context.Background(), ws, websocket.MessageBinary)}
	t.Serve(c.Request.Context(), conn, func(reason string) {
		conn.ending.Lock()
		defer conn.ending.Unlock()
		_ = ws.Close(tunnelCloseCode(reason), reason)
	})
}

// tunnelConn is not closed while the CLI is being told why the tunnel ends.
// The session closes it as soon as a write fails, which drops the
// connection and the reason with it.
type tunnelConn struct {
	net.Conn
	ending sync.Mutex
}

func (c *tunnelConn) Close() error {
	c.ending.Lock()
	defer c.ending.Unlock()
	return c.Conn.Close()
}

// tunnelCloseCode is the code of a terminal that ends for the same reason;
// the reason says more than that the access is over.
func tunnelCloseCode(reason string) websocket.StatusCode {
	switch reason {
	case drain.CloseReason:
		return drain.CloseCode
	case operations.TunnelAgentReconnected:
		return agentReconnectedCloseCode
	case operations.TunnelLinkLost:
		return linkLostCloseCode
	}
	return accessEndedCloseCode
}

// RegisterV1TunnelRoutes mounts port forwarding. Every open tunnel of this
// server is in ts.
func RegisterV1TunnelRoutes(engine *gin.Engine, rbac *RBAC, ts *operations.Tunnels) {
	h := &tunnelsHandler{connects: newThrottle(tunnelConnectRateConfig), ops: operations.New(operations.Deps{
		DB: rbac.storage, Limiter: rbac.RPCThrottle(), Tunnels: ts,
		Refresh: refreshPrincipal(rbac.verifier), AccessRecheck: rbac.accessRecheck,
	})}
	grp := engine.Group("/api/v1/projects/:pid", rbac.RequireAuth())
	grp.POST("/tunnels", h.open)
	grp.GET("/tunnels", h.list)
	grp.DELETE("/tunnels/:id", h.end)
	grp.GET("/tunnel_policy", h.policy)
	grp.PUT("/tunnel_policy", h.setPolicy)
	engine.GET("/api/v1/tunnels/:id/ws", h.connect)
}

// RecheckTunnels has the open tunnels and desktops checked at once when
// somebody's sign-in or role ends, or one of their settings changes.
func RecheckTunnels(ts *operations.Tunnels, v *TokenVerifier, reg *settings.Registry) {
	recheck := func(string) { ts.Recheck() }
	v.OnInvalidate(recheck)
	v.OnInvalidateUser(recheck)
	v.OnInvalidateRole(recheck)
	reg.OnChange(func(key string) {
		if settings.IsTunnelKey(key) || settings.IsDesktopKey(key) || key == settings.KeyAuthRequireSecondFactor {
			ts.Recheck()
		}
	})
}
