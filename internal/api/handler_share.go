package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/cluster"
	"github.com/WangYihang/Platypus/internal/drain"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/rfb"
	"github.com/WangYihang/Platypus/internal/share"
)

const (
	// shareEndedCloseCode closes the page of a guest or an owner; the reason is
	// one of the package share.
	shareEndedCloseCode = 4010
	// guestReads is how long one message may take. Who is slower is cut, and
	// their page comes back.
	guestReads = 30 * time.Second
	// slowestGuest is in bytes a second: a large picture may take longer.
	slowestGuest = 64 << 10
)

// ReplicaForwarder sends a request to another replica. *cluster.Node.
type ReplicaForwarder interface {
	// AddrOf is the address of another live replica.
	AddrOf(ctx context.Context, replicaID string) (addr string, ok bool)
	ForwardHTTP(w http.ResponseWriter, r *http.Request, addr string)
}

// guestReadLimit lets a guest paste as much into a desktop as its owner may.
const guestReadLimit = 8 + rfb.MaxClipboard

type shareHandler struct {
	ops  *operations.Service
	hub  *share.Hub
	node ReplicaForwarder // nil without --cluster
	// signer signs the tickets of dropPlace.
	signer *PreviewSigner
}

// RegisterV1ShareRoutes mounts the terminals of hub for others than who opened
// them, and what drop_ticket of the uploads in files is from. node is nil
// without --cluster.
func RegisterV1ShareRoutes(engine *gin.Engine, rbac *RBAC, hub *share.Hub, node ReplicaForwarder, files FileArchiveDeps) {
	h := &shareHandler{ops: operations.New(rbac.deps(files.Service)), hub: hub, node: node, signer: files.PreviewSigner}
	g := engine.Group("/api/v1/projects/:pid/shared/:id")
	g.GET("/ws", rbac.RequireAuthWS(), h.elsewhere, h.lookOn)
	g.DELETE("", rbac.RequireAuth(), h.elsewhere, h.end)
	if h.signer != nil {
		g.POST("/drop", rbac.RequireAuth(), h.elsewhere, h.dropPlace)
	}
	own := engine.Group("/api/v1/projects/:pid/terminals/:id")
	own.GET("/ws", ForTerminals, rbac.RequireAuthWS(), h.elsewhere, h.attach)
	own.DELETE("", ForTerminals, rbac.RequireAuth(), h.elsewhere, h.closeKept)
	engine.GET("/api/v1/terminals", ForTerminals, rbac.RequireAuth(), h.listKept)
	engine.GET("/api/v1/shared/:id/owner/ws", rbac.RequireAuthWS(), h.elsewhere, h.own)
}

// elsewhere passes the request on to the replica that has the terminal, which
// asks again who it is from.
func (h *shareHandler) elsewhere(c *gin.Context) {
	ctx := c.Request.Context()
	if h.node == nil || h.hub.Get(c.Param("id")) != nil || cluster.IsForwarded(ctx) {
		return
	}
	if addr, ok := h.node.AddrOf(ctx, h.ops.ReplicaOfTerminal(ctx, c.Param("id"))); ok {
		h.node.ForwardHTTP(c.Writer, c.Request, addr)
		c.Abort()
	}
}

func sharedRequest(c *gin.Context) *operations.SharedRequest {
	return &operations.SharedRequest{Project: c.Param("pid"), ID: c.Param("id"), Uninvited: c.Query("uninvited") == "true"}
}

// lookOn is the WebSocket of a guest.
//
// @Summary     Look on at a terminal or desktop that somebody shares
// @Description A WebSocket for the web UI, with the token as for open_terminal. A binary message
// @Description from the server is output, first the screen as it is; one to the server is what
// @Description the guest types, which is dropped unless the owner allowed it. A text message is
// @Description JSON: the server sends "about" (whose terminal it is), "size" and "state" (who
// @Description types, and what you may do); the guest sends {"type": "ask"} to ask to type and
// @Description {"type": "stop"} to give that back, and {"type": "redraw"} for the whole screen
// @Description again. It closes with code 4010 and the reason
// @Description "ended", "unshared", "behind" (you read too slowly) or "unseen" (you were not
// @Description invited, and the page of the owner is gone), and with 4004 when your access ends.
// @Description Without a WebSocket it says why you may not look on.
// @Description Of a desktop, a binary message is one update of the picture: messages of RFB,
// @Description each after its length in 32 bits (little-endian), as one frame of zstd. What the
// @Description guest sends is input in RFB or in the fast path of RDP, whichever "about" names;
// @Description {"type": "pointer"} is where the owner's pointer is, or that of the guest "name", and
// @Description {"type": "alive"} comes every 5 seconds as long as the agent answers.
// @Description Needs hosts:read and recordings:read, and with uninvited=true projects:settings.
// @Description To type needs hosts:exec too, and at a desktop desktops:open instead.
// @ID          look_on_terminal
// @Tags        agents
// @Param       pid       path  string true  "Project ID"
// @Param       id        path  string true  "ID of the terminal or desktop, from list_host_work"
// @Param       uninvited query bool   false "Also if it is not shared; the owner sees your name"
// @Success     200 "never: it answers 101 and becomes the WebSocket"
// @Failure     400 {object} errorJSON "not a WebSocket"
// @Failure     403 {object} deniedJSON "missing hosts:read or recordings:read, or with uninvited projects:settings"
// @Failure     404 {object} errorJSON "it is not open, or not shared"
// @Failure     409 {object} errorJSON "10 people look on already, or the owner's page cannot show who looks on, as in the CLI"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/shared/{id}/ws [get]
func (h *shareHandler) lookOn(c *gin.Context) {
	req := sharedRequest(c)
	viewer, err := h.ops.LookOn.Do(c.Request.Context(), restCaller(c), req)
	if err != nil {
		writeError(c, err)
		return
	}
	sh := h.hub.Get(req.ID)
	if sh == nil {
		notShared(c)
		return
	}
	if err := sh.MayJoin(req.Uninvited); err != nil {
		if errors.Is(err, share.ErrNotShared) {
			notShared(c)
			return
		}
		writeCode(c, apierror.CodeConflict, "%s", err.Error())
		return
	}
	ws, ctx, end := h.accept(c)
	if ws == nil {
		return
	}
	defer end()
	ws.SetReadLimit(guestReadLimit)
	g, err := sh.Join(viewer, req.Uninvited)
	if err != nil {
		_ = ws.Close(shareEndedCloseCode, share.Unshared) // since the question above
		return
	}
	viewer.Joined(g.Uninvited())
	defer viewer.Left()
	defer g.Leave()
	watched, stop := viewer.WatchAccess(ctx)
	defer stop()
	defer context.AfterFunc(watched, func() {
		if operations.AccessEnded(watched) {
			closeAccessEnded(ws, operations.AccessEndReason(watched))
		}
	})()
	if sh.Answers != nil {
		go tellAlive(ctx, ws, sh.Answers)
	}
	servePage(ctx, ws, g.Next, func(typ websocket.MessageType, data []byte) error {
		if typ == websocket.MessageBinary {
			return g.Input(data)
		}
		switch pageMessage(data).Type {
		case "ask":
			g.Ask()
		case "stop":
			g.Stop()
		case "redraw":
			g.Redraw()
		}
		return nil
	})
}

// own is the second WebSocket of the page that opened a terminal.
//
// @Summary     Share your terminal or desktop
// @Description A WebSocket for the page of the web UI that opened the terminal or desktop, with the same
// @Description sign-in. All messages are JSON. The server sends "state": whether it is shared,
// @Description who looks on, asks to type and may type. The page sends {"type": "share"},
// @Description "unshare", "take_back", and "allow" or "refuse" with the "guest". While it is
// @Description not open, nobody else can type.
// @ID          share_terminal
// @Tags        agents
// @Param       id path string true "ID of the terminal or desktop"
// @Success     200 "never: it answers 101 and becomes the WebSocket"
// @Failure     400 {object} errorJSON "not a WebSocket"
// @Failure     404 {object} errorJSON "you have not opened it"
// @Security    BearerAuth
// @Router      /api/v1/shared/{id}/owner/ws [get]
func (h *shareHandler) own(c *gin.Context) {
	sh := h.owned(c, restCaller(c))
	if sh == nil {
		return
	}
	ws, ctx, end := h.accept(c)
	if ws == nil {
		return
	}
	defer end()
	o := sh.Attach()
	if o == nil {
		_ = ws.Close(shareEndedCloseCode, share.Ended)
		return
	}
	defer o.Leave()
	servePage(ctx, ws, o.Next, func(_ websocket.MessageType, data []byte) error {
		switch m := pageMessage(data); m.Type {
		case "share", "unshare":
			o.Share(m.Type == "share")
		case "allow":
			go o.Allow(m.Guest) // it asks the database, and take_back must not wait
		case "refuse":
			o.Refuse(m.Guest)
		case "take_back":
			o.TakeBack()
		}
		return nil
	})
}

// end ends the terminal of somebody else.
//
// @Summary     End the terminal or desktop of somebody else
// @Description Who has it open reads your user name. Needs projects:settings.
// @ID          end_terminal
// @Tags        agents
// @Param       pid path string true "Project ID"
// @Param       id  path string true "ID of the terminal or desktop, from list_host_work"
// @Success     204
// @Failure     403 {object} deniedJSON "missing projects:settings"
// @Failure     404 {object} errorJSON "it is not open"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/shared/{id} [delete]
func (h *shareHandler) end(c *gin.Context) {
	caller, req := restCaller(c), sharedRequest(c)
	if _, err := h.ops.EndTerminal.Do(c.Request.Context(), caller, req); err != nil {
		writeError(c, err)
		return
	}
	if sh := h.hub.Get(req.ID); sh != nil {
		sh.End(caller.Username)
	}
	c.Status(http.StatusNoContent)
}

func notShared(c *gin.Context) {
	writeCode(c, apierror.CodeNotFound, "it is not shared")
}

// accept turns the request into a WebSocket that ends with the server's grace
// period. It is nil when the request is none.
func (h *shareHandler) accept(c *gin.Context) (*websocket.Conn, context.Context, func()) {
	if !strings.EqualFold(c.GetHeader("Upgrade"), "websocket") {
		badRequest(c, "this is a WebSocket")
		return nil, nil, nil
	}
	ws, err := websocket.Accept(c.Writer, c.Request, wsAcceptOptions("tty"))
	if err != nil {
		log.Warn("share: ws upgrade: %v", err)
		return nil, nil, nil
	}
	ws.SetReadLimit(termReadLimit)
	ctx, cancel := context.WithCancel(c.Request.Context())
	dr := drain.FromContext(ctx)
	untrack := dr.Track()
	go closeOnDrain(ctx, ws, dr)
	return ws, ctx, func() {
		cancel()
		untrack()
		_ = ws.CloseNow()
	}
}

// servePage writes what next returns and reads until either ends.
func servePage(ctx context.Context, ws *websocket.Conn, next func(context.Context) (share.Message, string, bool), read func(websocket.MessageType, []byte) error) {
	gone, cancel := context.WithCancel(ctx)
	defer cancel()
	var reading atomic.Bool
	go func() {
		defer cancel()
		for {
			reading.Store(true)
			typ, data, err := ws.Read(ctx)
			reading.Store(false)
			if err != nil || read(typ, data) != nil {
				return
			}
		}
	}()
	go keepSocketAlive(gone, ws, socketPing, socketGone, &reading)
	for {
		m, ended, ok := next(gone)
		if !ok {
			if ended != "" {
				_ = ws.Close(shareEndedCloseCode, ended)
			}
			return
		}
		if writePage(ctx, ws, m) != nil {
			return
		}
	}
}

func writePage(ctx context.Context, ws *websocket.Conn, m share.Message) error {
	ctx, cancel := context.WithTimeout(ctx, guestReads+time.Duration(len(m.Data)/slowestGuest)*time.Second)
	defer cancel()
	typ := websocket.MessageBinary
	if m.Text {
		typ = websocket.MessageText
	}
	return ws.Write(ctx, typ, m.Data)
}

type fromPage struct {
	Type  string `json:"type"`
	Guest int    `json:"guest"`
}

func pageMessage(data []byte) (m fromPage) {
	_ = json.Unmarshal(data, &m) // then it has no type
	return m
}
