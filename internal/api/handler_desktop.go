package api

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strconv"
	"sync/atomic"

	"github.com/coder/websocket"
	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/operations"
)

// PROTOTYPE of docs/design/remote-desktop.md (#645), not to be merged.
//
// desktopHandler carries the VNC or RDP of a host's own desktop between the
// browser, which has the client, and the agent, which connects to loopback.
type desktopHandler struct{ ops *operations.Service }

func (h *desktopHandler) connect(c *gin.Context) {
	port, err := strconv.ParseUint(c.DefaultQuery("port", "0"), 10, 16)
	if err != nil {
		badRequest(c, "port is not a port")
		return
	}
	req := &operations.DesktopRequest{HostTarget: restAgentTarget(c), Protocol: c.Query("protocol"), Port: uint16(port)}
	d, err := h.ops.OpenDesktop.Do(c.Request.Context(), restCaller(c), req)
	if err != nil {
		writeError(c, err)
		return
	}
	var sent, received atomic.Int64
	ctx, stop := d.WatchAccess(c.Request.Context())
	defer stop()
	desktop, address, err := d.Dial(ctx)
	if err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": err.Error()})
		d.Closed(ctx, 0, 0, err)
		return
	}
	defer func() { _ = desktop.Close() }()
	ws, err := websocket.Accept(c.Writer, c.Request, wsAcceptOptions("desktop"))
	if err != nil {
		log.Warn("desktop: ws upgrade: %v", err)
		d.Closed(ctx, 0, 0, err)
		return
	}
	defer func() { _ = ws.CloseNow() }()
	ws.SetReadLimit(4 << 20) // a file or picture in the clipboard
	defer context.AfterFunc(ctx, func() {
		if operations.AccessEnded(ctx) {
			closeAccessEnded(ws, operations.AccessEndReason(ctx))
		}
	})()

	browser := websocket.NetConn(context.Background(), ws, websocket.MessageBinary)
	var inner io.ReadWriteCloser = desktop
	if req.Protocol == "rdp" {
		if inner, err = startRDP(ctx, browser, streamConn{desktop}, address); err != nil {
			_ = ws.Close(websocket.StatusCode(4001), truncateCloseReason(err.Error()))
			d.Closed(ctx, 0, 0, err)
			return
		}
	}
	done := make(chan error, 2)
	carry := func(dst io.Writer, src io.Reader, n *atomic.Int64) {
		_, err := io.CopyBuffer(struct{ io.Writer }{dst}, struct{ io.Reader }{countReader{src, n}}, make([]byte, 32<<10))
		done <- err
	}
	go carry(inner, browser, &sent)
	go carry(browser, inner, &received)
	err = <-done
	if errors.Is(err, io.EOF) || operations.AccessEnded(ctx) || websocket.CloseStatus(err) != -1 {
		err = nil
	}
	d.Closed(ctx, sent.Load(), received.Load(), err)
	_ = ws.Close(websocket.StatusNormalClosure, "")
}

type countReader struct {
	io.Reader
	n *atomic.Int64
}

func (r countReader) Read(p []byte) (int, error) {
	n, err := r.Reader.Read(p)
	r.n.Add(int64(n))
	return n, err
}

// RegisterDesktopRoute mounts the prototype beside the terminal.
func RegisterDesktopRoute(engine *gin.Engine, svc *core.AgentLinkService, rbac *RBAC) {
	h := &desktopHandler{ops: newRESTOperations(rbac, svc, nil)}
	engine.GET("/api/v1/projects/:pid/agents/:agent_id/desktop/ws", rbac.RequireAuthWS(), h.connect)
}
