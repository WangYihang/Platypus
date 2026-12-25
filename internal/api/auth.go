package api

import (
	"crypto/rand"
	"encoding/hex"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authn"
	"github.com/WangYihang/Platypus/internal/storage"
)

// Auth authenticates the bearer tokens and tickets of the routes that are not
// behind RBAC: the server's info and the WebSocket of events. It also keeps
// the secret with which the first user is made.
type Auth struct {
	secret    string
	wsTickets authn.Tickets // short-lived one-shot tickets for WS auth
	verifier  *TokenVerifier
}

// NewAuth creates an Auth instance with a random server secret. Without
// SetOpaqueVerifier it takes no token.
func NewAuth() *Auth {
	return &Auth{secret: generateRandomHex(32), wsTickets: authn.NewMemoryTickets()}
}

// IssueWSTicketFor mints a short-lived, one-shot ticket for WebSocket auth,
// which stands for p. Browsers can't set Bearer headers on a WS upgrade, so
// clients trade a Bearer token for a ticket and pass ?ticket=<value> on the
// WS URL.
func (a *Auth) IssueWSTicketFor(p *Principal) (string, error) {
	return a.wsTickets.IssueFor(p)
}

// Codes are the codes that sign a command line in, kept with the tickets.
func (a *Auth) Codes() authn.Codes { return a.wsTickets }

// ConsumeWSTicketPrincipal validates and consumes a ticket, and returns the
// principal the ticket was issued to.
func (a *Auth) ConsumeWSTicketPrincipal(t string) (*Principal, bool) {
	return a.wsTickets.ConsumePrincipal(t)
}

// bearerPrincipal validates the Bearer token of a request. The reason is that
// of TokenVerifier.Verify; p is the principal if it is "success", else nil.
func (a *Auth) bearerPrincipal(c *gin.Context, token string) (p *Principal, reason string) {
	if a.verifier == nil {
		return nil, "unrecognized"
	}
	p, reason, err := a.verifier.Verify(c.Request.Context(), token, c.ClientIP())
	if err != nil {
		return nil, "error"
	}
	return p, reason
}

// GetSecret returns the secret that /api/v1/auth/bootstrap asks for.
func (a *Auth) GetSecret() string {
	return a.secret
}

// UseSharedWSTickets keeps WebSocket tickets in the database, so a
// ticket minted on one replica opens a socket on another. Call
// at startup, before SetOpaqueVerifier.
func (a *Auth) UseSharedWSTickets(db *storage.DB) {
	a.wsTickets = authn.NewDBTickets(db)
}

// SetOpaqueVerifier sets what checks the tokens, the TokenVerifier that RBAC
// has. It also subscribes the WebSocket ticket store to v's revocations,
// so a ticket minted with a token dies with it.
func (a *Auth) SetOpaqueVerifier(v *TokenVerifier) {
	a.verifier = v
	v.OnInvalidate(a.wsTickets.ForgetToken)
	v.OnInvalidateUser(a.wsTickets.ForgetUser)
}

// Middleware returns a gin middleware that validates Bearer tokens.
// Requests without valid tokens get 401 Unauthorized.
func (a *Auth) Middleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		authHeader := c.GetHeader("Authorization")
		if authHeader == "" {
			writeCode(c, apierror.CodeUnauthenticated, "missing authorization header")
			return
		}

		parts := strings.SplitN(authHeader, " ", 2)
		if len(parts) != 2 || !strings.EqualFold(parts[0], "bearer") {
			writeCode(c, apierror.CodeUnauthenticated, "invalid authorization format")
			return
		}

		p, reason := a.bearerPrincipal(c, parts[1])
		if reason != "success" {
			refuseToken(c, reason)
			return
		}
		if admit(c, p) {
			c.Next()
		}
	}
}

func generateRandomHex(n int) string {
	b := make([]byte, n)
	// crypto/rand.Read on Linux/macOS reads from getrandom(2) — it only errors
	// if the OS RNG is completely unavailable, which is fatal anyway. Ignore.
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
