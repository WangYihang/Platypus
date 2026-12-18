package api

import (
	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/operations"
)

// This file is the HTTP side of the operation layer
// (internal/operations): handlers that have moved behind it only
// authenticate, parse, call the operation and map its error.

// authzPrincipal is the authz view of an authenticated principal.
func authzPrincipal(p *Principal) authz.Principal {
	return authz.Principal{
		UserID:   p.UserID,
		Username: p.Username,
		Role:     p.Role,
		TokenID:  p.TokenID,
		Token:    p.Kind == PrincipalPATKind,
		Scopes:   append([]string(nil), p.Scopes...),
	}
}

// restCaller is the operation caller of an authenticated HTTP request,
// nil when RequireAuth did not run (the operation then answers
// unauthenticated).
func restCaller(c *gin.Context) *operations.Caller {
	p, ok := PrincipalFromContext(c)
	if !ok {
		return nil
	}
	return &operations.Caller{
		Principal: authzPrincipal(p),
		Origin:    operations.OriginREST,
		IP:        c.ClientIP(),
		UserAgent: c.Request.UserAgent(),
		RequestID: c.GetString("request_id"),
	}
}

// restAgentTarget names the host of a /projects/:pid/agents/:agent_id
// route.
func restAgentTarget(c *gin.Context) operations.HostTarget {
	return operations.HostTarget{Project: c.Param("pid"), AgentID: c.Param("agent_id")}
}

// writeOpJSONError writes an operation error as {"error": msg}, the
// body most v1 handlers use.
func writeOpJSONError(c *gin.Context, err error) {
	c.JSON(operations.HTTPStatus(err), gin.H{"error": err.Error()})
}
