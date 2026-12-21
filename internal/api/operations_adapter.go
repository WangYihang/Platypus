package api

import (
	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/core"
	corepkg "github.com/WangYihang/Platypus/internal/core/plugin"
	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/storage"
)

// This file is the HTTP side of the operation layer
// (internal/operations): handlers that have moved behind it only
// authenticate, parse, call the operation and map its error.

// authzPrincipal is the authz view of an authenticated principal.
func authzPrincipal(p *Principal) authz.Principal {
	return authz.Principal{
		UserID:    p.UserID,
		Username:  p.Username,
		Role:      p.Role,
		TokenID:   p.TokenID,
		Token:     p.Kind == PrincipalPATKind,
		Scopes:    append([]string(nil), p.Scopes...),
		ScopeMode: scopeMode(p),
	}
}

// scopeMode says where a personal access token's scopes bind (#441).
// Tokens issued since scopes bind on REST too carry ScopesEnforced;
// older ones keep the behaviour they were issued with: scopes on MCP
// only, the owner's access on REST. A token with no scopes recorded
// keeps its owner's access everywhere.
func scopeMode(p *Principal) authz.ScopeMode {
	switch {
	case p.Kind != PrincipalPATKind:
		return authz.ScopesEverywhere
	case len(p.Scopes) == 0:
		return authz.ScopesNone
	case !p.ScopesEnforced:
		return authz.ScopesMCPOnly
	}
	return authz.ScopesEverywhere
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

// listPage reads the shared keyset-pagination query parameters
// (?limit=N, ?cursor=…) of a list route; the operation validates them.
func listPage(c *gin.Context) operations.ListPage {
	return operations.ListPage{Limit: c.Query("limit"), Cursor: c.Query("cursor")}
}

// paged adds a page's next_cursor to a list body; the last page has
// none.
func paged(body gin.H, next string) gin.H {
	if next != "" {
		body["next_cursor"] = next
	}
	return body
}

// previewGrantKey is the gin context slot for the grant of a verified
// preview URL (RequireFsReadAuth).
const previewGrantKey = "platypus.auth.preview_grant"

// restGrantCaller is restCaller for routes that also accept a signed
// preview URL: the authenticated principal when there is one, else
// the URL's grant.
func restGrantCaller(c *gin.Context) *operations.Caller {
	if caller := restCaller(c); caller != nil {
		return caller
	}
	g, ok := c.Get(previewGrantKey)
	grant, _ := g.(*authz.Grant)
	if !ok || grant == nil {
		return nil
	}
	return &operations.Caller{
		Principal: authz.Principal{Grant: grant},
		Origin:    operations.OriginREST,
		IP:        c.ClientIP(),
		UserAgent: c.Request.UserAgent(),
		RequestID: c.GetString("request_id"),
	}
}

// newRESTOperations builds the operation layer for a group of REST
// routes.
func newRESTOperations(rbac *RBAC, links *core.AgentLinkService, cancels operations.TransferCanceler) *operations.Service {
	return operations.New(operations.Deps{
		DB: rbac.storage, Links: links, Limiter: rbac.RPCThrottle(), Cancels: cancels, Marketplace: marketplaceCache(rbac.storage),
	})
}

// marketplaceCache reads the marketplace index the server last fetched
// (its database cache), for the operations that compare installed
// plugins with it: publisher status and available updates (#475).
// Refreshing the cache is the marketplace routes' job.
func marketplaceCache(db *storage.DB) operations.MarketplaceIndex {
	if db == nil {
		return nil
	}
	return corepkg.New(db.DB, "")
}

// writeOpRefusal writes an operation refused before it ran the way
// the route middleware it replaced did (RequireAuth and the removed
// RequireProjectRole, RequireAgentInProject and RequireGlobalRole): a
// JSON {"error": ...} body with the mapped status. It reports whether
// err was such a refusal.
func writeOpRefusal(c *gin.Context, err error) bool {
	if !operations.Refused(err) {
		return false
	}
	c.AbortWithStatusJSON(operations.HTTPStatus(err), gin.H{"error": err.Error()})
	return true
}

// writeOpTextError writes an operation error as text/plain, the body
// the agent RPC and file routes use, after writeOpRefusal.
func writeOpTextError(c *gin.Context, err error) {
	if writeOpRefusal(c, err) {
		return
	}
	c.String(operations.HTTPStatus(err), "%s", err.Error())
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

// writeUnparsed answers a request whose body could not be parsed:
// check is the operation's Check for the request's path parameters.
// A caller the operation would refuse gets that refusal, as from the
// route middleware the operation replaced; anyone else gets status
// and body.
func writeUnparsed(c *gin.Context, check error, status int, body gin.H) {
	if writeOpRefusal(c, check) {
		return
	}
	if check != nil {
		writeOpJSONError(c, check)
		return
	}
	c.JSON(status, body)
}
