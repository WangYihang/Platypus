package api

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/drain"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/share"
)

// desktopEndedCloseCode closes a desktop that ended by itself or never showed. The
// reason is one of operations.Desktop…, and often a text after it.
const desktopEndedCloseCode = 4001

type desktopPolicyRequest struct {
	Enabled   *bool     `json:"enabled" binding:"required"`
	Clipboard *bool     `json:"clipboard" binding:"required"`
	Ports     *[]string `json:"ports" binding:"required" example:"vnc:5900"`
}

type desktopPolicyResponse struct {
	// ServerEnabled is the switch of the server; both must be on.
	ServerEnabled bool `json:"server_enabled"`
	Enabled       bool `json:"enabled"`
	Clipboard     bool `json:"clipboard"`
	// Recorded: a desktop that is opened now is recorded with all input. It is not
	// if a server admin has turned recording off.
	Recorded bool     `json:"recorded"`
	Ports    []string `json:"ports"`
}

type desktopsHandler struct {
	ops *operations.Service
	hub *share.Hub
}

// open handles GET /projects/:pid/agents/:agent_id/desktop/ws.
//
// @Summary     Open the desktop of a host
// @Description A WebSocket that speaks RFB, the protocol of VNC, or RDP beginning with
// @Description RDCleanPath, with a desktop on a port of the host itself. A program sends its token in the Authorization header; a browser
// @Description cannot, and sends it as the subprotocol "Bearer.<token>" next to "desktop".
// @Description Both switches must be on, and the project must list the port. Whoever opens it
// @Description signs in at the desktop as with any VNC viewer; the server never learns the password.
// @Description Close codes: 1012 the server restarts, 4001 the desktop ended or did not answer,
// @Description 4002 the agent connected again, 4003 the connection to the host was lost, 4004
// @Description the access ended. The reason says more.
// @Description Desktops are in the activity log. Needs desktops:open.
// @ID          open_desktop
// @Tags        desktops
// @Param       pid path string true "Project ID"
// @Param       agent_id path string true "Agent ID"
// @Param       protocol query string true "The protocol" Enums(vnc, rdp)
// @Param       port query int true "The port on the host" example(5900)
// @Param       recorded query bool false "What the user was told about the recording: another value than it is ends the desktop"
// @Param       alive query bool false "With true, a text message {type: alive} comes every 5 seconds as long as the agent answers; those of the desktop are binary"
// @Param       tell_id query bool false "Also send one text message, {id}, with the ID by which the desktop can be shared: see share_terminal"
// @Param       certificate query string false "For RDP: the SHA-256 in hex of the certificate that the user accepts. One that nobody accepted ends the desktop with desktop_certificate: new:<SHA-256>, or changed:<SHA-256>"
// @Success     200 "never: it answers 101 and becomes the WebSocket"
// @Failure     400 {object} errorJSON "not a WebSocket, or no such protocol"
// @Failure     403 {object} deniedJSON "missing desktops:open"
// @Failure     404 {object} errorJSON "no such agent in the project, or it is offline"
// @Failure     409 {object} errorJSON "remote desktop is off, the port is not allowed, or too many are open"
// @Failure     501 {object} errorJSON "the agent is too old, or was started with --no-forwarding"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/agents/{agent_id}/desktop/ws [get]
func (h *desktopsHandler) open(c *gin.Context) {
	d, err := h.ops.OpenDesktop.Do(c.Request.Context(), restCaller(c), &operations.DesktopRequest{
		HostTarget: restAgentTarget(c), Protocol: c.Query("protocol"), Port: c.Query("port"), Recorded: c.Query("recorded"), Certificate: c.Query("certificate"),
	})
	if err != nil {
		writeError(c, err)
		return
	}
	if !strings.EqualFold(c.GetHeader("Upgrade"), "websocket") {
		badRequest(c, "this is a WebSocket")
		d.Closed(errNoWebSocket.Error(), true)
		return
	}
	ws, err := websocket.Accept(c.Writer, c.Request, wsAcceptOptions("desktop"))
	if err != nil {
		log.Warn("desktop: ws upgrade: %v", err)
		d.Closed(err.Error(), true)
		return
	}
	defer func() { _ = ws.CloseNow() }()
	d.Closed(serveDesktop(c.Request.Context(), ws, d, h.hub, pageWants{id: c.Query("tell_id") == "true", alive: c.Query("alive") == "true"}))
}

// pageWants are the text messages that a page asked for, beside the desktop.
type pageWants struct{ id, alive bool }

// aliveEvery is how often a page hears that the way to the agent works.
const aliveEvery = 5 * time.Second

// tellAlive sends a text message as long as the agent answers: a page cannot see
// pings, and a desktop where nothing moves is as silent as a line that is cut.
func tellAlive(ctx context.Context, ws *websocket.Conn, answers func() bool) {
	for tick := time.NewTicker(aliveEvery); ; {
		select {
		case <-ctx.Done():
			tick.Stop()
			return
		case <-tick.C:
		}
		if answers() && writePage(ctx, ws, share.Message{Text: true, Data: []byte(`{"type":"alive"}`)}) != nil {
			return
		}
	}
}

// serveDesktop shows d on ws, closes it with the reason, and returns that.
func serveDesktop(ctx context.Context, ws *websocket.Conn, d *operations.Desktop, hub *share.Hub, wants pageWants) (reason string, failed bool) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	dr := drain.FromContext(ctx)
	defer dr.Track()()
	go closeOnDrainExpiry(ctx, ws, dr)
	// As for a terminal, only the connection to the host ends with the access:
	// ending a read of ws drops the connection without a close frame.
	endable, end := context.WithCancelCause(ctx)
	defer end(nil)
	watched, stop := d.WatchAccess(endable)
	defer stop()
	browser := &desktopSocket{Conn: websocket.NetConn(context.Background(), ws, websocket.MessageBinary)}
	go keepSocketAlive(ctx, ws, socketPing, socketGone, &browser.reading)
	if wants.alive {
		go tellAlive(ctx, ws, d.Answers)
	}
	defer context.AfterFunc(watched, func() {
		if operations.AccessEnded(watched) {
			closeAccessEnded(ws, operations.AccessEndReason(watched))
		}
	})()

	err := d.Serve(watched, browser, operations.Guests{
		Hub: hub,
		End: func(by string) { end(operations.EndedBy(by)) },
		Tell: func(id string) {
			if wants.id {
				_ = writePage(ctx, ws, share.Message{Text: true, Data: fmt.Appendf(nil, `{"id":%q}`, id)}) // what follows fails too
			}
		},
	})
	if operations.AccessEnded(watched) {
		reason = operations.AccessEndReason(watched)
		closeAccessEnded(ws, reason)
		return reason, false
	}
	closeIfMoved(ws, dr, d)
	var over *operations.DesktopEnd
	switch {
	case !errors.As(err, &over):
		_ = ws.Close(websocket.StatusNormalClosure, "")
		return operations.TunnelClosed, false
	case over.Reason == operations.TunnelLinkLost:
		closeLinkLost(ctx, ws, d)
	default:
		_ = ws.Close(desktopEndedCloseCode, truncateCloseReason(over.Error()))
	}
	return over.Error(), over.Reason != operations.DesktopClosed
}

// desktopSocket notes when the browser is read, for keepSocketAlive.
type desktopSocket struct {
	net.Conn
	reading atomic.Bool
}

func (s *desktopSocket) Read(p []byte) (int, error) {
	s.reading.Store(true)
	defer s.reading.Store(false)
	return s.Conn.Read(p)
}

// policy handles GET /projects/:pid/desktop_policy.
//
// @Summary     Read the remote desktop settings of a project
// @Description The switch, whether the clipboard is carried, and the desktops of the hosts that
// @Description may be opened, as protocol and port.
// @ID          get_desktop_policy
// @Tags        desktops
// @Produce     json
// @Param       pid path string true "Project id"
// @Success     200 {object} desktopPolicyResponse
// @Failure     404 {object} errorJSON "no such project"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/desktop_policy [get]
func (h *desktopsHandler) policy(c *gin.Context) {
	res, err := h.ops.GetDesktopPolicy.Do(c.Request.Context(), restCaller(c), &operations.ProjectRequest{Project: c.Param("pid")})
	writeDesktopPolicy(c, res, err)
}

func writeDesktopPolicy(c *gin.Context, p *operations.DesktopPolicyView, err error) {
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, desktopPolicyResponse{ServerEnabled: p.ServerEnabled, Enabled: p.Enabled, Clipboard: p.Clipboard, Recorded: p.Recorded, Ports: p.Ports})
}

// setPolicy handles PUT /projects/:pid/desktop_policy.
//
// @Summary     Change the remote desktop settings of a project
// @Description Replaces all of them, also for open desktops: one that is not allowed any more
// @Description ends. A desktop is named by protocol and port, such as vnc:5900 or rdp:3389. Needs
// @Description projects:settings.
// @ID          set_desktop_policy
// @Tags        desktops
// @Accept      json
// @Produce     json
// @Param       pid  path string               true "Project id"
// @Param       body body desktopPolicyRequest true "Switch, clipboard and desktops"
// @Success     200 {object} desktopPolicyResponse
// @Failure     400 {object} errorJSON "a desktop cannot be read"
// @Failure     403 {object} deniedJSON "missing projects:settings"
// @Failure     404 {object} errorJSON "no such project"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/desktop_policy [put]
func (h *desktopsHandler) setPolicy(c *gin.Context) {
	req := desktopPolicyRequest{}
	op := &operations.SetDesktopPolicyRequest{Project: c.Param("pid")}
	if err := c.ShouldBindJSON(&req); err != nil {
		writeUnparsed(c, h.ops.SetDesktopPolicy.Check(c.Request.Context(), restCaller(c), op), "%s", err)
		return
	}
	op.Enabled, op.Clipboard, op.Ports = req.Enabled, req.Clipboard, req.Ports
	res, err := h.ops.SetDesktopPolicy.Do(c.Request.Context(), restCaller(c), op)
	writeDesktopPolicy(c, res, err)
}

// RegisterV1DesktopRoutes mounts remote desktops. Every open desktop of this
// server is in ds, and in hub for guests.
func RegisterV1DesktopRoutes(engine *gin.Engine, rbac *RBAC, ds *operations.Desktops, hub *share.Hub) {
	deps := rbac.deps(nil)
	deps.Desktops = ds
	h := &desktopsHandler{ops: operations.New(deps), hub: hub}
	grp := engine.Group("/api/v1/projects/:pid", rbac.RequireAuth())
	grp.GET("/desktop_policy", h.policy)
	grp.PUT("/desktop_policy", h.setPolicy)
	engine.GET("/api/v1/projects/:pid/agents/:agent_id/desktop/ws", rbac.RequireAuthWS(), h.open)
}
