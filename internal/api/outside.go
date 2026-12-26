package api

import (
	"time"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/operations"
)

// This file is for the routes of an edition, whose code is in another module
// (server.Edition).

// Operations is a service with what the operations of an edition need, for
// operations.Define: that of the other routes, and what a sign-in needs. It has
// no way to the hosts.
func (h *AuthHandler) Operations(r *RBAC) *operations.Service {
	d, auth := r.deps(nil), h.deps
	d.LoginThrottle, d.PasswordThrottle, d.FirstRefusal = auth.LoginThrottle, auth.PasswordThrottle, auth.FirstRefusal
	d.Later = auth.Later
	d.Hooks, d.SecondFactorRequired = auth.Hooks, auth.SecondFactorRequired
	return operations.New(d)
}

// CallerOf is who made the request, for operations.Op.Do.
func CallerOf(c *gin.Context) *operations.Caller { return restCaller(c) }

// WriteError answers with the error of an operation.
func WriteError(c *gin.Context, err error) { writeError(c, err) }

// PublicCallerOf is who made a request that needs no sign-in.
func PublicCallerOf(c *gin.Context) *operations.Caller { return publicCaller(c) }

// SessionAnswer is what a route that signs in answers, as JSON. The web UI
// takes it over with adoptSession.
func SessionAnswer(s *operations.NewSession) any { return newLoginResponse(s) }

// LimitAddresses lets an address, which many people may share, make this many
// requests at once and then one a second. For routes that need no sign-in.
func LimitAddresses(atOnce int) gin.HandlerFunc {
	limit := newThrottle(rpcRateConfig{burst: atOnce, rate: time.Second, maxKey: 4096})
	return func(c *gin.Context) {
		if ip := c.ClientIP(); !limit.Allow(ip) {
			writeError(c, &operations.Error{Kind: apierror.CodeRateLimited, Msg: "too many requests — wait a moment and try again", RetryAfter: limit.RetryAfter(ip)})
			c.Abort()
		}
	}
}
