package api

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/authn"
	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/optoken"
	"github.com/WangYihang/Platypus/internal/storage"
)

// LegacyTokenTTL is how long a token from the legacy single-secret
// exchange (/api/v1/auth/token) stays valid.
const LegacyTokenTTL = time.Hour

// Auth manages Bearer Token authentication for the API.
//
// The legacy single-secret path (/api/v1/auth/token) exchanges the
// first-run bootstrap secret for a short-lived token. It only works
// while no user exists: once the first admin is created, the exchange
// is refused and the tokens it issued stop working.
type Auth struct {
	mu     sync.RWMutex
	tokens map[string]time.Time // legacy single-secret tokens and their expiry
	secret string               // server secret for obtaining tokens
	// usersExist reports whether any user exists; nil reads as none.
	// Once it answers true, bootstrapped caches that.
	usersExist   func(ctx context.Context) bool
	bootstrapped atomic.Bool
	now          func() time.Time
	wsTickets    authn.Tickets // short-lived one-shot tickets for WS auth
	// opaqueVerifier, if set, lets Middleware also accept opaque
	// session tokens alongside the legacy single-secret path.
	// Wired by main.go after the verifier is constructed so that
	// browser clients (which carry pst_ session tokens) can hit
	// endpoints still mounted under the legacy middleware —
	// notably /api/v1/ws/ticket.
	opaqueVerifier *TokenVerifier
}

// NewAuth creates an Auth instance with a random server secret.
func NewAuth() *Auth {
	secret := generateRandomHex(32)
	a := &Auth{
		tokens:    make(map[string]time.Time),
		secret:    secret,
		wsTickets: authn.NewMemoryTickets(),
		now:       time.Now,
	}
	return a
}

// RefuseLegacyAfterBootstrap ends the legacy single-secret path once
// db holds a user: the exchange is refused and its tokens stop
// working.
func (a *Auth) RefuseLegacyAfterBootstrap(db *storage.DB) {
	info := operations.New(operations.Deps{DB: db}).AuthInfo
	a.usersExist = func(ctx context.Context) bool {
		res, err := info.Do(ctx, &operations.Caller{Origin: operations.OriginREST}, &operations.AuthInfoRequest{})
		// A failed lookup refuses: the legacy path is never needed
		// badly enough to fail open.
		return err != nil || res.AdminBootstrapped
	}
}

// legacyClosed reports whether the legacy single-secret path has
// ended (a user exists).
func (a *Auth) legacyClosed(ctx context.Context) bool {
	if a.bootstrapped.Load() {
		return true
	}
	if a.usersExist == nil || !a.usersExist(ctx) {
		return false
	}
	a.bootstrapped.Store(true)
	a.mu.Lock()
	clear(a.tokens)
	a.mu.Unlock()
	return true
}

// IssueWSTicket mints a short-lived, one-shot ticket for WebSocket auth.
// Browsers can't set Bearer headers on a WS upgrade, so clients trade a
// Bearer token for a ticket and pass ?ticket=<value> on the WS URL.
func (a *Auth) IssueWSTicket() string {
	return a.wsTickets.Issue()
}

// IssueWSTicketFor mints a ticket bound to p, so the socket it opens
// knows its user (nil for the legacy single-secret token).
func (a *Auth) IssueWSTicketFor(p *Principal) string {
	return a.wsTickets.IssueFor(p)
}

// ConsumeWSTicket validates and consumes a ticket. Returns true on success.
func (a *Auth) ConsumeWSTicket(t string) bool {
	return a.wsTickets.Consume(t)
}

// ConsumeWSTicketPrincipal is ConsumeWSTicket that also returns the
// principal the ticket was issued to.
func (a *Auth) ConsumeWSTicketPrincipal(t string) (*Principal, bool) {
	return a.wsTickets.ConsumePrincipal(t)
}

// bearerPrincipal validates a Bearer token the way Middleware does.
// ok reports a valid token; p is its principal, nil for the legacy
// single-secret token.
func (a *Auth) bearerPrincipal(ctx context.Context, token string) (p *Principal, ok bool) {
	if a.validateLegacy(ctx, token) {
		return nil, true
	}
	if a.opaqueVerifier == nil {
		return nil, false
	}
	if _, _, isOpaque := optoken.DetectKind(token); !isOpaque {
		return nil, false
	}
	p, reason, err := a.opaqueVerifier.Verify(ctx, token)
	if err != nil || reason != "success" || p == nil {
		return nil, false
	}
	return p, true
}

// GetSecret returns the server secret (printed at startup for operator).
func (a *Auth) GetSecret() string {
	return a.secret
}

// UseSharedWSTickets keeps WebSocket tickets in the database, so a
// ticket minted on one replica opens a socket on another (#425). Call
// at startup, before SetOpaqueVerifier.
func (a *Auth) UseSharedWSTickets(db *storage.DB) {
	a.wsTickets = authn.NewDBTickets(db)
}

// SetOpaqueVerifier enables opaque-token (session) acceptance in
// Middleware(). Pass the same TokenVerifier used by RBAC. Optional —
// without it Middleware() only accepts legacy single-secret tokens.
// It also subscribes the WebSocket ticket store to v's revocations,
// so a ticket minted with a token dies with it.
func (a *Auth) SetOpaqueVerifier(v *TokenVerifier) {
	a.opaqueVerifier = v
	v.OnInvalidate(a.wsTickets.ForgetToken)
	v.OnInvalidateUser(a.wsTickets.ForgetUser)
}

// CreateToken generates a new bearer token, valid for LegacyTokenTTL,
// and registers it.
func (a *Auth) CreateToken() string {
	token := generateRandomHex(32)
	now := a.now()
	a.mu.Lock()
	for t, exp := range a.tokens {
		if !now.Before(exp) {
			delete(a.tokens, t)
		}
	}
	a.tokens[token] = now.Add(LegacyTokenTTL)
	a.mu.Unlock()
	return token
}

// ValidateToken checks if a token is a live legacy token. It does not
// know whether a user exists yet; requests go through validateLegacy.
func (a *Auth) ValidateToken(token string) bool {
	a.mu.RLock()
	exp, ok := a.tokens[token]
	a.mu.RUnlock()
	return ok && a.now().Before(exp)
}

// validateLegacy is ValidateToken that also refuses once a user
// exists. The user count is only read for a token that is in the map.
func (a *Auth) validateLegacy(ctx context.Context, token string) bool {
	return a.ValidateToken(token) && !a.legacyClosed(ctx)
}

// tokenRequest is the POST body for /api/v1/auth/token.
type tokenRequest struct {
	// Secret is the value printed at server startup ("API secret: …").
	Secret string `json:"secret" binding:"required"`
}

// tokenResponse is the successful response body.
type tokenResponse struct {
	Token string `json:"token"`
}

// tokenError is the error body when auth fails.
type tokenError struct {
	Error string `json:"error"`
}

// TokenEndpoint exchanges the server secret for a Bearer token, valid
// for an hour. It only answers while no user exists (first run); after
// that it is refused with 410 Gone: sign in instead.
//
// @Summary     Exchange secret for token
// @Description First run only: exchanges the bootstrap secret for a token valid for one hour. Refused with 410 once any user exists; sign in with /api/v1/auth/login or use a personal access token instead.
// @Tags        auth
// @Accept      json
// @Produce     json
// @Param       body body      tokenRequest   true "Server secret"
// @Success     200  {object}  tokenResponse
// @Failure     400  {object}  tokenError
// @Failure     401  {object}  tokenError
// @Failure     410  {object}  tokenError
// @Router      /api/v1/auth/token [post]
func (a *Auth) TokenEndpoint() gin.HandlerFunc {
	return func(c *gin.Context) {
		var req struct {
			Secret string `json:"secret"`
		}
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, tokenError{Error: "invalid request"})
			return
		}
		if a.legacyClosed(c.Request.Context()) {
			c.JSON(http.StatusGone, tokenError{Error: "the bootstrap secret no longer signs in: sign in with a user account or a personal access token"})
			return
		}
		if subtle.ConstantTimeCompare([]byte(req.Secret), []byte(a.secret)) != 1 {
			c.JSON(http.StatusUnauthorized, tokenError{Error: "invalid secret"})
			return
		}
		token := a.CreateToken()
		c.JSON(http.StatusOK, tokenResponse{Token: token})
	}
}

// Middleware returns a gin middleware that validates Bearer tokens.
// Requests without valid tokens get 401 Unauthorized.
func (a *Auth) Middleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		authHeader := c.GetHeader("Authorization")
		if authHeader == "" {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "missing authorization header"})
			return
		}

		parts := strings.SplitN(authHeader, " ", 2)
		if len(parts) != 2 || !strings.EqualFold(parts[0], "bearer") {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "invalid authorization format"})
			return
		}

		if a.validateLegacy(c.Request.Context(), parts[1]) {
			c.Next()
			return
		}
		if a.opaqueVerifier != nil {
			if _, _, isOpaque := optoken.DetectKind(parts[1]); isOpaque {
				p, reason, err := a.opaqueVerifier.Verify(c.Request.Context(), parts[1])
				if err == nil && reason == "success" && p != nil {
					SetPrincipal(c, p)
					c.Next()
					return
				}
			}
		}
		c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "invalid token"})
	}
}

func generateRandomHex(n int) string {
	b := make([]byte, n)
	// crypto/rand.Read on Linux/macOS reads from getrandom(2) — it only errors
	// if the OS RNG is completely unavailable, which is fatal anyway. Ignore.
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
