package api

import (
	"io/fs"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authn"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/optoken"
	"github.com/WangYihang/Platypus/internal/settings"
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
	// settings and included: see WithServer.
	settings *settings.Registry
	included func(pluginID string) string
	// hostActs is operations.Deps.HostActs. The server sets it before it
	// registers routes.
	hostActs func(operations.HostAct)
	// tunnels is operations.Deps.Tunnels.
	tunnels *operations.Tunnels
	// passkeys is operations.Deps.Passkeys.
	passkeys *operations.Passkeys
	// tasks is the runner that all share; RegisterV2BulkRPCRoutes sets it.
	tasks *operations.BulkTasks
}

// NewRBAC wires the middleware: the opaque-token verifier for
// session (pst_) and personal access token bearers, and storage for
// the operations. There is no longer a JWT path — RequireAuth rejects any
// bearer whose prefix doesn't match a registered optoken kind.
func NewRBAC(db *storage.DB, verifier *TokenVerifier) *RBAC {
	return &RBAC{storage: db, verifier: verifier}
}

// WithServer adds what the operations of all routes have to know of the server:
// its settings, and the plugins that come with it.
func (r *RBAC) WithServer(reg *settings.Registry, systemBundle fs.FS) *RBAC {
	r.settings, r.included = reg, includedVersion(systemBundle)
	return r
}

// WithTunnels has what is open on a host end at once with the access.
func (r *RBAC) WithTunnels(ts *operations.Tunnels) *RBAC {
	r.tunnels = ts
	return r
}

// WithPasskeys says where people can sign in with a passkey.
func (r *RBAC) WithPasskeys(p *operations.Passkeys) *RBAC {
	r.passkeys = p
	return r
}

// WithNotify is where others learn what somebody does to a host.
func (r *RBAC) WithNotify(hub NotifyPublisher) *RBAC {
	r.hostActs = HostActNotifier(hub)
	return r
}

// deps is what the operations of a group of routes start from. The one place
// that sets these fields, as an operation without one of them does less and
// says nothing.
func (r *RBAC) deps(links *core.AgentLinkService) operations.Deps {
	return operations.Deps{
		DB: r.storage, Links: links, Limiter: r.RPCThrottle(), Settings: r.settings,
		Marketplace: marketplaceCache(r.storage), Included: r.included, HostActs: r.hostActs, Tunnels: r.tunnels, BulkTasks: r.tasks,
		Refresh: refreshPrincipal(r.verifier), KeepSignedIn: keepSignedIn(r.verifier), AccessRecheck: r.accessRecheck, Passkeys: r.passkeys,
	}
}

// AccessClaims is the user and role of the request, for handlers that do not
// use PrincipalFromContext yet. The middleware fills it from the Principal; it
// has nothing to do with JWT.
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

// RequireAuthToSetUp is RequireAuth for the few routes that are left to
// somebody who must set up a second factor.
func (r *RBAC) RequireAuthToSetUp() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Set(toSetUpKey, true)
		if r.bearerCheck(c) {
			c.Next()
		}
	}
}

const toSetUpKey = "platypus.auth.to_set_up"

// ForTerminals goes before the authentication of the few routes that a command
// line may use which is signed in for terminals only (docs/design/terminal-cli.md).
// All others do not know that sign-in.
func ForTerminals(c *gin.Context) { c.Set(forTerminalsKey, true) }

const forTerminalsKey = "platypus.auth.for_terminals"

// known says whether raw looks like a token for this route.
func known(c *gin.Context, raw string) bool {
	_, _, ok := optoken.DetectKind(raw)
	return ok || c.GetBool(forTerminalsKey) && optoken.ForTerminals(raw)
}

func (r *RBAC) verify(c *gin.Context, raw string) (*Principal, string, error) {
	if c.GetBool(forTerminalsKey) {
		return r.verifier.VerifyForTerminals(c.Request.Context(), raw, c.ClientIP())
	}
	return r.verifier.Verify(c.Request.Context(), raw, c.ClientIP())
}

// admit is the last step of every authentication: it stores the principal, or
// refuses one that must set up a second factor first. Operations refuse it too;
// this also covers the routes without one.
func admit(c *gin.Context, p *Principal) bool {
	if p.MustSetUp && !c.GetBool(toSetUpKey) {
		writeCode(c, apierror.CodeSecondFactorSetup, "%s", authz.MustSetUpText)
		return false
	}
	SetPrincipal(c, p)
	return true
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
	if !known(c, parts[1]) {
		abortUnauthorized(c, "unrecognized token format")
		return false
	}
	p, reason, err := r.verify(c, parts[1])
	if err != nil {
		writeError(c, &operations.Error{Kind: apierror.CodeInternal, Msg: "auth lookup", Err: err})
		return false
	}
	if reason != "success" || p == nil {
		refuseToken(c, reason)
		return false
	}
	if !admit(c, p) {
		return false
	}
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

// RequireAuthWS is RequireAuth for WebSockets. A browser cannot set a header
// there, so it also takes the token as a subprotocol, "Bearer.<token>", next
// to the real one, which is the only one the handler accepts.
//
// Not from the query string: that ends up in the logs of proxies.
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
			for p := range strings.SplitSeq(h, ",") {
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

// tryAuthenticateWS reports false when bearer is no valid token; otherwise the
// request is served, or refused for its address.
func (r *RBAC) tryAuthenticateWS(c *gin.Context, bearer string) bool {
	if r.verifier == nil {
		return false
	}
	if !known(c, bearer) {
		return false
	}
	p, reason, err := r.verify(c, bearer)
	if reason == authn.WrongAddress {
		refuseToken(c, reason)
		return true
	}
	if err != nil || reason != "success" || p == nil {
		return false
	}
	if admit(c, p) {
		c.Set(claimsCtxKey, claimsForPrincipal(p))
		c.Next()
	}
	return true
}

// refuseToken answers a request whose token was not taken, for the reason of
// TokenVerifier.Verify. Only whoever has the token learns that its address is
// the problem.
func refuseToken(c *gin.Context, reason string) {
	if reason == authn.WrongAddress {
		writeCode(c, apierror.CodeForbidden, "this access token may not be used from %s", c.ClientIP())
		return
	}
	abortUnauthorized(c, "invalid token")
}

func abortUnauthorized(c *gin.Context, reason string) {
	writeCode(c, apierror.CodeUnauthenticated, "%s", reason)
}

// RequireFsReadAuth authenticates GET /fs/read by a bearer token or by a
// signed URL (?preview_token=, ?exp=, see PreviewSigner), which becomes an
// authz.Grant for exactly that project, agent and path. Whether the caller may
// read the file is decided by fs_download. A nil signer allows only bearer
// tokens.
func (r *RBAC) RequireFsReadAuth(signer *PreviewSigner) gin.HandlerFunc {
	return func(c *gin.Context) {
		if signer != nil && c.Query("preview_token") != "" {
			f := PreviewFile{ProjectID: c.Param("pid"), AgentID: c.Param("agent_id"), UserID: c.Query("user"), Path: c.Query("path"), As: c.Query("as")}
			exp, err := strconv.ParseInt(c.Query("exp"), 10, 64)
			if err != nil {
				abortUnauthorized(c, "invalid preview-token exp")
				return
			}
			if !signer.Verify(f, exp, c.Query("preview_token")) {
				abortUnauthorized(c, "invalid preview token")
				return
			}
			c.Set(previewGrantKey, &authz.Grant{Action: authz.FilesRead, ProjectID: f.ProjectID, AgentID: f.AgentID, Path: f.Path, MadeBy: f.UserID, As: authz.AsSigned(f.As)})
			c.Next()
			return
		}
		if r.bearerCheck(c) {
			c.Next()
		}
	}
}
