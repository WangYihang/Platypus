package api

import (
	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/operations"
)

// RegisterV1Routes mounts the version,
// the server's info and the WebSocket tickets.
func RegisterV1Routes(engine *gin.Engine, auth *Auth) {
	// Public: /version is the strict
	// subset of /info that's safe to leak to unauthenticated callers
	// (no uptime, no public_addr, no session count) so dashboards and
	// upgrade banners can read the running build without a token.
	engine.GET("/api/v1/version", GetVersionV1)

	v1 := engine.Group("/api/v1")
	v1.Use(auth.Middleware())
	{
		v1.GET("/info", GetServerInfoV1)

		// WebSocket ticket — browsers trade a Bearer token for a
		// short-lived ?ticket= URL param so they can upgrade
		// /notify without setting Authorization headers.
		v1.POST("/ws/ticket", IssueWSTicket(auth))
	}
}

// IssueWSTicket handles POST /api/v1/ws/ticket.
//
// @Summary     Issue WebSocket ticket
// @Description Mint a one-shot, short-lived ticket (60s TTL) for WebSocket auth. Browsers pass this as ?ticket= on the WS URL because they can't set Bearer headers.
// @ID          issue_ws_ticket
// @x-web-ui    true
// @Tags        auth
// @Produce     json
// @Security    BearerAuth
// @Success     200 {object} wsTicketResponse
// @Router      /api/v1/ws/ticket [post]
func IssueWSTicket(auth *Auth) gin.HandlerFunc {
	return func(c *gin.Context) {
		// The ticket carries the caller's identity so /notify can
		// scope per-project events to what this user may read.
		p, _ := PrincipalFromContext(c)
		ticket, err := auth.IssueWSTicketFor(p)
		if err != nil {
			writeError(c, &operations.Error{Kind: apierror.CodeInternal, Msg: "issue a ticket", Err: err})
			return
		}
		c.JSON(200, gin.H{"ticket": ticket})
	}
}
