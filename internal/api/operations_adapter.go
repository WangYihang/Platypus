package api

import (
	"context"
	"errors"
	"slices"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/authn"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/core"
	corepkg "github.com/WangYihang/Platypus/internal/core/plugin"
	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/optoken"
	"github.com/WangYihang/Platypus/internal/storage"
)

// This file is the HTTP side of the operation layer
// (internal/operations): handlers that have moved behind it only
// authenticate, parse, call the operation and map its error.

// authzPrincipal is the authz view of an authenticated principal.
func authzPrincipal(p *Principal) authz.Principal {
	out := authz.Principal{
		UserID: p.UserID, Username: p.Username, Role: p.Role, TokenID: p.TokenID, MustSetUp: p.MustSetUp,
	}
	if p.Kind == PrincipalPATKind {
		out.SetToken(p.TokenID, p.Scopes, p.ScopesEnforced, p.Projects)
		out.Secret = p.Secret
		return out
	}
	out.Scopes = slices.Clone(p.Scopes)
	return out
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

// sortBy reads ?sort= and ?desc=true.
func sortBy(c *gin.Context) operations.SortBy {
	return operations.SortBy{Sort: c.Query("sort"), Desc: c.Query("desc") == "true"}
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
		Grant:     grant,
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
		Refresh: refreshPrincipal(rbac.verifier), KeepSignedIn: keepSignedIn(rbac.verifier), AccessRecheck: rbac.accessRecheck,
	})
}

// keepSignedIn is operations.Deps.KeepSignedIn over v.
func keepSignedIn(v *TokenVerifier) func(context.Context, *authz.Principal) error {
	if v == nil {
		return nil
	}
	return func(ctx context.Context, p *authz.Principal) error {
		if p.Token {
			return nil
		}
		return v.KeepSignedIn(ctx, &Principal{Kind: PrincipalUser, UserID: p.UserID, TokenID: p.TokenID})
	}
}

// refreshPrincipal is operations.Deps.Refresh over v.
func refreshPrincipal(v *TokenVerifier) func(context.Context, *authz.Principal, string) (*authz.Principal, error) {
	if v == nil {
		return nil
	}
	return func(ctx context.Context, p *authz.Principal, ip string) (*authz.Principal, error) {
		was := &Principal{Kind: PrincipalUser, UserID: p.UserID, TokenID: p.TokenID, Secret: p.Secret}
		if p.Token {
			was.Kind = PrincipalPATKind
		}
		now, err := v.Recheck(ctx, was)
		if errors.Is(err, authn.ErrSignedOut) {
			return nil, &authz.Denied{Kind: authz.ErrUnauthenticated, Msg: err.Error()}
		}
		if err != nil {
			return nil, err
		}
		if !optoken.AllowsFrom(now.Addresses, ip) {
			return nil, &authz.Denied{Kind: authz.ErrForbidden, Msg: "the token may no longer be used from " + ip}
		}
		cur := authzPrincipal(now)
		return &cur, nil
	}
}

// marketplaceCache reads the marketplace index the server last fetched
// (its database cache), for the operations that compare installed
// plugins with it: publisher status and available updates.
// Refreshing the cache is the marketplace routes' job.
func marketplaceCache(db *storage.DB) operations.MarketplaceIndex {
	if db == nil {
		return nil
	}
	return corepkg.New(db.DB, "")
}

// restAgentTarget names the host of a /projects/:pid/agents/:agent_id
// route.
func restAgentTarget(c *gin.Context) operations.HostTarget {
	return operations.HostTarget{Project: c.Param("pid"), AgentID: c.Param("agent_id")}
}
