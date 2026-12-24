package api

import (
	"context"
	"strings"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authn"
	"github.com/WangYihang/Platypus/internal/optoken"
)

// RegisterWebSocketRoutes mounts GET /notify, the events for the browsers, on
// hub. Each connection keeps its principal, and hub.Publish sends an event
// only to those who may see it (see NotifyHub).
func RegisterWebSocketRoutes(engine *gin.Engine, auth *Auth, hub *NotifyHub) {
	engine.GET("/notify", wsAuthMiddleware(auth), hub.handle)
}

// wsAuthMiddleware lets a WebSocket in with a bearer header or a one-time
// ?ticket=, and answers 401 before the upgrade otherwise. The token of the
// bootstrap secret names no user, so NotifyHub sends such a connection no data
// of projects.
func wsAuthMiddleware(auth *Auth) gin.HandlerFunc {
	return func(c *gin.Context) {
		p, reason := auth.socketPrincipal(c)
		switch reason {
		case "success":
			wsAuthenticated(c, p)
		case authn.WrongAddress:
			refuseToken(c, reason)
		default:
			writeCode(c, apierror.CodeUnauthenticated, "websocket auth required (Bearer header or ?ticket=)")
		}
	}
}

// socketPrincipal is bearerPrincipal for a WebSocket: native clients send the
// header, browsers a ticket, which stands for the token it was made with.
func (a *Auth) socketPrincipal(c *gin.Context) (p *Principal, reason string) {
	if parts := strings.SplitN(c.GetHeader("Authorization"), " ", 2); len(parts) == 2 && strings.EqualFold(parts[0], "bearer") {
		if p, reason = a.bearerPrincipal(c, parts[1]); reason == "success" || reason == authn.WrongAddress {
			return p, reason
		}
	}
	p, ok := a.ConsumeWSTicketPrincipal(c.Query("ticket"))
	switch {
	case !ok:
		return nil, "unknown"
	case p != nil && !optoken.AllowsFrom(p.Addresses, c.ClientIP()):
		a.opaqueVerifier.NoteWrongAddress(c.Request.Context(), p.TokenID, p.UserID, c.ClientIP())
		return nil, authn.WrongAddress
	}
	return p, "success"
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
