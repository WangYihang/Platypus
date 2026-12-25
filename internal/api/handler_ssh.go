package api

import (
	"context"
	"net/http"
	"strings"

	"github.com/coder/websocket"
	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/drain"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/operations"
)

type sshPolicyRequest struct {
	Enabled *bool `json:"enabled" binding:"required"`
}

type sshPolicyResponse struct {
	Enabled bool `json:"enabled"`
	// Recorded: a terminal of ssh that is opened now is recorded, as the terminals
	// of the web UI are.
	Recorded bool `json:"recorded"`
}

type sshHandler struct{ ops *operations.Service }

// open handles GET /projects/:pid/agents/:agent_id/ssh/ws.
//
// @Summary     Open an SSH connection to a host
// @Description A WebSocket that speaks SSH in binary messages, with the agent as the SSH server.
// @Description It is what "platypus-cli ssh proxy" gives to ssh, scp, rsync and editors. SSH asks
// @Description for no key and no password. Shells, commands and files are those of the user that
// @Description the role of the caller names on the host. Ports can be forwarded to localhost of
// @Description the host only.
// @Description Close codes: 1000 it ended, 1012 the server restarts, 4002 the agent connected
// @Description again, 4003 the connection to the host was lost, 4004 the access ended, with the
// @Description reason "turned_off" if a project admin turned ssh off.
// @Description The activity log has the connection, each command, and that a shell, files or a port
// @Description were opened. What has a terminal is recorded if the server records terminals; if
// @Description the recording cannot begin, it does not start. Needs hosts:exec.
// @ID          open_ssh
// @Tags        ssh
// @Param       pid path string true "Project ID"
// @Param       agent_id path string true "Agent ID"
// @Param       user query string false "The user that was given to ssh. Another one than the role decides is refused"
// @Success     200 "never: it answers 101 and becomes the WebSocket"
// @Failure     400 {object} errorJSON "not a WebSocket, or another user"
// @Failure     403 {object} deniedJSON "missing hosts:exec"
// @Failure     404 {object} errorJSON "no such agent in the project, or it is offline"
// @Failure     409 {object} errorJSON "ssh is off in the project, or the agent is too old or cannot become the user"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/agents/{agent_id}/ssh/ws [get]
func (h *sshHandler) open(c *gin.Context) {
	conn, err := h.ops.OpenSSH.Do(c.Request.Context(), restCaller(c), &operations.SSHRequest{HostTarget: restAgentTarget(c)})
	if err != nil {
		writeError(c, err)
		return
	}
	if !strings.EqualFold(c.GetHeader("Upgrade"), "websocket") {
		badRequest(c, "this is a WebSocket")
		conn.Closed("", errNoWebSocket)
		return
	}
	// Only the stream of the agent ends with the access: ending a read of the
	// WebSocket drops the connection without a close frame.
	ctx, cancel := context.WithCancel(c.Request.Context())
	defer cancel()
	watched, stop := conn.WatchAccess(ctx)
	defer stop()
	// Before the WebSocket, so that ssh can show why it does not work.
	if err := conn.Connect(watched, c.Query("user")); err != nil {
		conn.Closed("", err)
		writeError(c, err)
		return
	}
	ws, err := websocket.Accept(c.Writer, c.Request, wsAcceptOptions("ssh"))
	if err != nil {
		log.Warn("ssh: ws upgrade: %v", err)
		conn.Drop()
		conn.Closed("", err)
		return
	}
	defer func() { _ = ws.CloseNow() }()
	conn.Closed(serveSSH(ctx, watched, ws, conn))
}

// serveSSH carries conn on ws, closes that with the reason, and returns how it
// ended.
func serveSSH(ctx, watched context.Context, ws *websocket.Conn, conn *operations.SSH) (reason string, err error) {
	dr := drain.FromContext(ctx)
	defer dr.Track()()
	go closeOnDrainExpiry(ctx, ws, dr)
	client := &desktopSocket{Conn: websocket.NetConn(context.Background(), ws, websocket.MessageBinary)}
	go keepSocketAlive(ctx, ws, socketPing, socketGone, &client.reading)
	defer context.AfterFunc(watched, func() {
		if operations.AccessEnded(watched) {
			closeAccessEnded(ws, operations.AccessEndReason(watched))
		}
	})()
	err = conn.Serve(watched, client)
	if operations.AccessEnded(watched) {
		reason = operations.AccessEndReason(watched)
		closeAccessEnded(ws, reason)
		return reason, nil
	}
	closeIfMoved(ws, dr, conn)
	if err != nil {
		closeLinkLost(ctx, ws, conn)
		return "", err
	}
	_ = ws.Close(websocket.StatusNormalClosure, "")
	return operations.TunnelClosed, nil
}

// policy handles GET /projects/:pid/ssh_policy.
//
// @Summary     Read whether ssh is on in a project
// @ID          get_ssh_policy
// @Tags        ssh
// @Produce     json
// @Param       pid path string true "Project id"
// @Success     200 {object} sshPolicyResponse
// @Failure     404 {object} errorJSON "no such project"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/ssh_policy [get]
func (h *sshHandler) policy(c *gin.Context) {
	res, err := h.ops.GetSSHPolicy.Do(c.Request.Context(), restCaller(c), &operations.ProjectRequest{Project: c.Param("pid")})
	writeSSHPolicy(c, res, err)
}

func writeSSHPolicy(c *gin.Context, p *operations.SSHPolicyView, err error) {
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, sshPolicyResponse{Enabled: p.Enabled, Recorded: p.Recorded})
}

// setPolicy handles PUT /projects/:pid/ssh_policy.
//
// @Summary     Turn ssh on or off in a project
// @Description Off ends the open connections. It is on by default. Needs projects:settings.
// @ID          set_ssh_policy
// @Tags        ssh
// @Accept      json
// @Produce     json
// @Param       pid  path string           true "Project id"
// @Param       body body sshPolicyRequest true "The switch"
// @Success     200 {object} sshPolicyResponse
// @Failure     403 {object} deniedJSON "missing projects:settings"
// @Failure     404 {object} errorJSON "no such project"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/ssh_policy [put]
func (h *sshHandler) setPolicy(c *gin.Context) {
	req := sshPolicyRequest{}
	op := &operations.SetSSHPolicyRequest{Project: c.Param("pid")}
	if err := c.ShouldBindJSON(&req); err != nil {
		writeUnparsed(c, h.ops.SetSSHPolicy.Check(c.Request.Context(), restCaller(c), op), "%s", err)
		return
	}
	op.Enabled = req.Enabled
	res, err := h.ops.SetSSHPolicy.Do(c.Request.Context(), restCaller(c), op)
	writeSSHPolicy(c, res, err)
}

// RegisterV1SSHRoutes mounts people's own ssh.
func RegisterV1SSHRoutes(engine *gin.Engine, rbac *RBAC, hosts *operations.SSHHosts) {
	deps := rbac.deps(nil)
	deps.SSH = hosts
	h := &sshHandler{ops: operations.New(deps)}
	grp := engine.Group("/api/v1/projects/:pid", rbac.RequireAuth())
	grp.GET("/ssh_policy", h.policy)
	grp.PUT("/ssh_policy", h.setPolicy)
	engine.GET("/api/v1/projects/:pid/agents/:agent_id/ssh/ws", rbac.RequireAuthWS(), h.open)
}
