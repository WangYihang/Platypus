package api

import (
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/optoken"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
)

// RBAC owns the authentication middleware of the v1 REST surface and
// the handles its routes' operations are built from (storage and the
// RPC budget). It authenticates only: what a caller may do is the
// operations' decision (internal/operations, internal/authz; #441).
type RBAC struct {
	storage  *storage.DB
	verifier *TokenVerifier
	// rpcThrottle is the per-principal token-bucket rate limiter for
	// the high-impact agent RPC surface. Lazily allocated by
	// RPCThrottle() so RBAC zero-value still works in tests that
	// don't exercise rate-limited routes.
	rpcThrottle *rpcThrottle
	// accessRecheck is operations.Deps.AccessRecheck.
	accessRecheck time.Duration
}

// NewRBAC wires the middleware: the opaque-token verifier for
// session (pst_) and personal access token bearers, and storage for
// the operations. There is no longer a JWT path — RequireAuth rejects any
// bearer whose prefix doesn't match a registered optoken kind.
func NewRBAC(db *storage.DB, verifier *TokenVerifier) *RBAC {
	return &RBAC{storage: db, verifier: verifier}
}

// AccessClaims is the legacy claim shape kept on gin.Context for
// backward compat with handlers that haven't migrated to
// PrincipalFromContext. It's not a JWT claim set anymore; the auth
// middleware populates it directly from the verified Principal so
// existing `claims.UserID` / `claims.Role` reads keep working without
// each handler being rewritten.
type AccessClaims struct {
	UserID   string
	Username string
	Role     user.Role
}

// claimsCtxKey is the gin context slot for the legacy AccessClaims.
const claimsCtxKey = "platypus.auth.claims"

// ClaimsFromContext returns the AccessClaims stamped by RequireAuth on
// success. Prefer PrincipalFromContext in new code — that carries
// kind, scopes, and project binding too.
func ClaimsFromContext(c *gin.Context) (*AccessClaims, bool) {
	v, ok := c.Get(claimsCtxKey)
	if !ok {
		return nil, false
	}
	claims, ok := v.(*AccessClaims)
	return claims, ok
}

// RequireAuth validates the Authorization: Bearer <token> header and
// stores both the unified *Principal and a legacy AccessClaims on the
// gin context. Bearer must carry a registered optoken prefix (pst_
// for human sessions today; future scoped-token prefixes mount the
// same path); anything else is 401.
func (r *RBAC) RequireAuth() gin.HandlerFunc {
	return func(c *gin.Context) {
		if r.bearerCheck(c) {
			c.Next()
		}
	}
}

// bearerCheck is the inline form of RequireAuth: returns true when the
// principal is set and false when 401 has already been written. Used
// by middlewares that need to compose Bearer auth with an alternative
// (RequireFsReadAuth's preview-token branch) without re-entering the
// middleware chain via c.Next.
func (r *RBAC) bearerCheck(c *gin.Context) bool {
	raw := c.GetHeader("Authorization")
	if raw == "" {
		abortUnauthorized(c, "missing authorization header")
		return false
	}
	parts := strings.SplitN(raw, " ", 2)
	if len(parts) != 2 || !strings.EqualFold(parts[0], "bearer") {
		abortUnauthorized(c, "authorization header must be Bearer <token>")
		return false
	}
	if r.verifier == nil {
		writeCode(c, apierror.CodeInternal, "auth verifier not wired")
		return false
	}
	if _, _, isOpaque := optoken.DetectKind(parts[1]); !isOpaque {
		abortUnauthorized(c, "unrecognized token format")
		return false
	}
	p, reason, err := r.verifier.Verify(c.Request.Context(), parts[1])
	if err != nil {
		writeError(c, &operations.Error{Kind: apierror.CodeInternal, Msg: "auth lookup", Err: err})
		return false
	}
	if reason != "success" || p == nil {
		abortUnauthorized(c, "invalid token")
		return false
	}
	SetPrincipal(c, p)
	c.Set(claimsCtxKey, claimsForPrincipal(p))
	return true
}

// claimsForPrincipal projects a Principal into the legacy AccessClaims
// shape so handlers that haven't migrated off the JWT-era helpers
// still see consistent UserID / Username / Role values.
func claimsForPrincipal(p *Principal) *AccessClaims {
	return &AccessClaims{
		UserID:   p.UserID,
		Username: p.Username,
		Role:     p.Role,
	}
}

// RequireAuthWS is RequireAuth's WebSocket-friendly cousin. Browsers
// can't set Authorization: Bearer on the WebSocket upgrade, so this
// middleware accepts two credential carriers:
//
//  1. Authorization: Bearer <token>          — native clients.
//  2. Sec-WebSocket-Protocol: ..., Bearer.<token>
//     The browser passes the token as a sentinel subprotocol entry
//     alongside the real one (e.g. ["tty", "Bearer.<token>"]). The
//     handler negotiates only its real subprotocol via
//     websocket.Accept's Subprotocols list, so the auth sentinel is
//     dropped and never reaches the live connection.
//
// A third option (?access_token=<token>) used to exist as a fallback
// for tools that couldn't set custom subprotocols, but security
// audit M3 retired it: query strings end up in nginx / cloudflare
// access logs and HTTP referer headers, and a 30-day session token
// in either is a long-lived credential leak. Tools that can't set
// subprotocols must add Authorization headers instead.
func (r *RBAC) RequireAuthWS() gin.HandlerFunc {
	return func(c *gin.Context) {
		if h := c.GetHeader("Authorization"); h != "" {
			parts := strings.SplitN(h, " ", 2)
			if len(parts) == 2 && strings.EqualFold(parts[0], "bearer") {
				if r.tryAuthenticateWS(c, parts[1]) {
					return
				}
			}
		}
		if h := c.GetHeader("Sec-WebSocket-Protocol"); h != "" {
			for _, p := range strings.Split(h, ",") {
				p = strings.TrimSpace(p)
				if !strings.HasPrefix(p, "Bearer.") {
					continue
				}
				if r.tryAuthenticateWS(c, strings.TrimPrefix(p, "Bearer.")) {
					return
				}
			}
		}
		abortUnauthorized(c, "missing or invalid websocket auth (Bearer header or Sec-WebSocket-Protocol)")
	}
}

func (r *RBAC) tryAuthenticateWS(c *gin.Context, bearer string) bool {
	if r.verifier == nil {
		return false
	}
	if _, _, isOpaque := optoken.DetectKind(bearer); !isOpaque {
		return false
	}
	p, reason, err := r.verifier.Verify(c.Request.Context(), bearer)
	if err != nil || reason != "success" || p == nil {
		return false
	}
	SetPrincipal(c, p)
	c.Set(claimsCtxKey, claimsForPrincipal(p))
	c.Next()
	return true
}

func abortUnauthorized(c *gin.Context, reason string) {
	writeCode(c, apierror.CodeUnauthenticated, "%s", reason)
}

// RequireFsReadAuth authenticates GET /fs/read with a dual-path
// scheme:
//
//  1. Standard Authorization: Bearer ... (everything else uses this).
//  2. Short-lived signed-URL preview token (?preview_token=, ?exp=).
//     Used by browser-native <video>/<audio>/pdf.js elements that
//     can't add a custom Authorization header. The signer is
//     process-local and rotates on every restart, so leaked URLs
//     can't outlive their 5-minute TTL or a server bounce. A valid
//     token becomes an authz.Grant for exactly (project, agent, path)
//     on the context (restGrantCaller).
//
// It only authenticates: whether the bearer or the grant may read the
// file is the fs_download operation's decision (#441).
//
// signer may be nil — that disables branch (2) entirely, which keeps
// the route bearer-only for tests / deployments that don't want to
// expose the signed-URL surface.
func (r *RBAC) RequireFsReadAuth(signer *PreviewSigner) gin.HandlerFunc {
	return func(c *gin.Context) {
		if signer != nil && c.Query("preview_token") != "" {
			pid := c.Param("pid")
			aid := c.Param("agent_id")
			path := c.Query("path")
			exp, err := strconv.ParseInt(c.Query("exp"), 10, 64)
			if err != nil {
				abortUnauthorized(c, "invalid preview-token exp")
				return
			}
			if !signer.Verify(pid, aid, path, exp, c.Query("preview_token")) {
				abortUnauthorized(c, "invalid preview token")
				return
			}
			c.Set(previewGrantKey, &authz.Grant{Action: authz.FilesRead, ProjectID: pid, AgentID: aid, Path: path})
			c.Next()
			return
		}
		if r.bearerCheck(c) {
			c.Next()
		}
	}
}
