package api

import (
	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/authn"
)

// Principal is the authenticated subject of a request (internal/authn).
// RBAC and audit downstream of RequireAuth read it from the gin context.
type Principal = authn.Principal

// PrincipalKind tags the credential the request was authenticated with.
type PrincipalKind = authn.PrincipalKind

// Principal kinds.
const (
	PrincipalUser    = authn.PrincipalUser
	PrincipalPATKind = authn.PrincipalPATKind
)

// PrincipalFromVerified builds a Principal from a successful optoken
// Verify result.
var PrincipalFromVerified = authn.PrincipalFromVerified

// principalCtxKey is the gin context slot for the authenticated
// principal. Distinct from claimsCtxKey so handlers that haven't been
// migrated off AccessClaims still see consistent values.
const principalCtxKey = "platypus.auth.principal"

// SetPrincipal stamps the principal on the gin context. Exported so
// alternate auth middlewares (tests, future SSO) can wire the same
// downstream consumers without going through RequireAuth.
func SetPrincipal(c *gin.Context, p *Principal) {
	c.Set(principalCtxKey, p)
}

// PrincipalFromContext returns the Principal set by RequireAuth (or
// SetPrincipal). Returns ok=false when middleware never ran or when
// the value type doesn't match — handlers that depend on auth must
// treat !ok as a programming error since RequireAuth would have
// aborted earlier on auth failure.
func PrincipalFromContext(c *gin.Context) (*Principal, bool) {
	v, ok := c.Get(principalCtxKey)
	if !ok {
		return nil, false
	}
	p, ok := v.(*Principal)
	return p, ok
}
