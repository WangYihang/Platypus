package api

import (
	"context"
	"strings"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/apierror"
)

// RegisterWebSocketRoutes mounts GET /notify, the one-way event push
// from server to browsers, on hub. Each connection keeps the principal
// it authenticated as, and hub.Publish delivers an event only to the
// connections allowed to see it (see NotifyHub).
//
// The v1 terminal WebSocket (/ws/:hash) was removed as part of the
// v2 migration; interactive terminals now flow through
// /api/v1/terminal/:agent_id/ws (see handler_terminal_v2.go) which
// bridges xterm.js to STREAM_TYPE_PROCESS_OPEN on the agent's v2
// yamux session.
func RegisterWebSocketRoutes(engine *gin.Engine, auth *Auth, hub *NotifyHub) {
	engine.GET("/notify", wsAuthMiddleware(auth), hub.handle)
}

// wsAuthMiddleware gates a WebSocket route on either a Bearer header
// OR a valid one-shot ticket in the ?ticket= query. Both paths 401 on
// failure so a WS upgrade is never attempted for unauthenticated
// clients. A user's session token (or a ticket minted with one) puts
// that principal on the context; the legacy single-secret token
// names no user, and NotifyHub sends such a connection only events
// that carry no project data.
func wsAuthMiddleware(auth *Auth) gin.HandlerFunc {
	return func(c *gin.Context) {
		// Bearer header path (native clients that can set headers).
		if h := c.GetHeader("Authorization"); h != "" {
			if parts := strings.SplitN(h, " ", 2); len(parts) == 2 &&
				strings.EqualFold(parts[0], "bearer") {
				if p, ok := auth.bearerPrincipal(c.Request.Context(), parts[1]); ok {
					wsAuthenticated(c, p)
					return
				}
			}
		}
		// Ticket path (browsers).
		if tk := c.Query("ticket"); tk != "" {
			if p, ok := auth.ConsumeWSTicketPrincipal(tk); ok {
				wsAuthenticated(c, p)
				return
			}
		}
		writeCode(c, apierror.CodeUnauthenticated, "websocket auth required (Bearer header or ?ticket=)")
	}
}

func wsAuthenticated(c *gin.Context, p *Principal) {
	if p != nil {
		SetPrincipal(c, p)
	}
	c.Next()
}

const (
	// socketPing is how often a quiet WebSocket is pinged: well within the
	// minute after which many proxies close it. /notify has the pings of melody.
	socketPing = 30 * time.Second
	// socketGone is how long a browser may be silent: a laptop that is closed
	// for a few minutes keeps its shell.
	socketGone = 5 * time.Minute
)

// keepSocketAlive pings ws until ctx ends, and drops a peer that answered
// nothing for as long as gone. The answers arrive only while somebody reads
// ws, so a peer is not judged while reading is false.
func keepSocketAlive(ctx context.Context, ws *websocket.Conn, every, gone time.Duration, reading *atomic.Bool) {
	for heard := time.Now(); time.Since(heard) < gone; {
		interval, cancel := context.WithTimeout(ctx, every)
		if ws.Ping(interval) == nil || !reading.Load() {
			heard = time.Now()
		}
		<-interval.Done()
		cancel()
		if ctx.Err() != nil {
			return
		}
	}
	_ = ws.CloseNow()
}
