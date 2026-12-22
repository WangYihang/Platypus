package api

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
)

// SessionHardTTL is the absolute upper bound on a browser session's
// lifetime (operations.SessionHardTTL).
const SessionHardTTL = operations.SessionHardTTL

// AuthHandler serves bootstrap / login / logout / change-password and
// the caller's own sessions: thin adapters over the auth operations
// (internal/operations/ops_auth.go). Revocations invalidate the
// verifier's cache before they answer, so other tabs lose access at
// once.
type AuthHandler struct {
	ops  *operations.Service
	deps operations.Deps
}

// NewAuthHandler builds the handler. verifier is told about every
// revoked token.
func NewAuthHandler(db *storage.DB, verifier *TokenVerifier, bootstrapSecret string) *AuthHandler {
	deps := operations.Deps{
		DB: db, BootstrapSecret: bootstrapSecret, LoginThrottle: newLoginThrottle(),
		Hooks: operations.Hooks{TokenRevoked: tokenRevokedHook(verifier)},
	}
	return &AuthHandler{deps: deps, ops: operations.New(deps)}
}

// OnBootstrapped runs fn once bootstrap has created the first admin.
func (h *AuthHandler) OnBootstrapped(fn func()) *AuthHandler {
	h.deps.Hooks.Bootstrapped = fn
	h.ops = operations.New(h.deps)
	return h
}

// UseSharedLoginThrottle moves the failed-login throttle into the shared
// database with --cluster, so every replica counts the same attempts (#505).
func (h *AuthHandler) UseSharedLoginThrottle(db *storage.DB) *AuthHandler {
	h.deps.LoginThrottle = newSharedLoginThrottle(db)
	h.ops = operations.New(h.deps)
	return h
}

// tokenRevokedHook is the verifier's Invalidate, or nil without one.
func tokenRevokedHook(verifier *TokenVerifier) func(string) {
	if verifier == nil {
		return nil
	}
	return verifier.Invalidate
}

// publicCaller is the operation caller of a request that need not be
// authenticated: no principal, only the transport details.
func publicCaller(c *gin.Context) *operations.Caller {
	return &operations.Caller{
		Origin:    operations.OriginREST,
		IP:        c.ClientIP(),
		UserAgent: c.Request.UserAgent(),
		RequestID: c.GetString("request_id"),
	}
}

type bootstrapRequest struct {
	Secret   string `json:"secret" binding:"required"`
	Username string `json:"username" binding:"required"`
	Password string `json:"password" binding:"required"`
}

type loginRequest struct {
	Username string `json:"username" binding:"required"`
	Password string `json:"password" binding:"required"`
}

type userBody struct {
	ID       string    `json:"id"`
	Username string    `json:"username"`
	Role     user.Role `json:"role"`
}

// loginResponse is what Login / Bootstrap return. The plaintext token
// is included exactly once; the expiry pair lets the browser show the
// remaining lifetime without another round trip.
type loginResponse struct {
	SessionToken  string    `json:"session_token"`
	TokenID       string    `json:"token_id"`
	ExpiresAt     time.Time `json:"expires_at"`
	IdleExpiresAt time.Time `json:"idle_expires_at"`
	User          *userBody `json:"user,omitempty"`
}

func writeNewSession(c *gin.Context, s *operations.NewSession) {
	c.JSON(http.StatusOK, loginResponse{
		SessionToken:  s.Token,
		TokenID:       s.Session.TokenID,
		ExpiresAt:     s.Session.ExpiresAt,
		IdleExpiresAt: s.Session.IdleExpiresAt,
		User:          &userBody{ID: s.User.ID, Username: s.User.Username, Role: s.User.Role},
	})
}

// PublicInfo answers GET /api/v1/auth/info without a bearer token: what
// the onboarding wizard needs to show Log-in or First-time-setup.
func (h *AuthHandler) PublicInfo(c *gin.Context) {
	res, err := h.ops.AuthInfo.Do(c.Request.Context(), publicCaller(c), nil)
	if err != nil {
		writeOpJSONError(c, err)
		return
	}
	c.JSON(http.StatusOK, res)
}

// Bootstrap is the one-shot "set up the first admin" flow: only while
// there is no user, and only with the server's bootstrap secret.
func (h *AuthHandler) Bootstrap(c *gin.Context) {
	var req bootstrapRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	res, err := h.ops.Bootstrap.Do(c.Request.Context(), publicCaller(c), &operations.BootstrapRequest{
		Secret: req.Secret, Username: req.Username, Password: req.Password,
	})
	if err != nil {
		writeOpJSONError(c, err)
		return
	}
	writeNewSession(c, res)
}

// Login authenticates by username + password and mints a session. Every
// refusal is the same 401, and failures are throttled per (ip,
// username).
func (h *AuthHandler) Login(c *gin.Context) {
	var req loginRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	res, err := h.ops.Login.Do(c.Request.Context(), publicCaller(c), &operations.LoginRequest{
		Username: req.Username, Password: req.Password,
	})
	if err != nil {
		writeOpJSONError(c, err)
		return
	}
	writeNewSession(c, res)
}

// Refresh is intentionally rejected: sessions slide their idle window,
// so there is nothing to refresh. 410 Gone tells clients migrating off
// the old JWT pair to stop calling it.
func (h *AuthHandler) Refresh(c *gin.Context) {
	c.JSON(http.StatusGone, gin.H{
		"error":   "endpoint deprecated",
		"message": "session tokens use sliding idle windows; no refresh needed",
	})
}

// Logout revokes the token the request came with. Idempotent.
func (h *AuthHandler) Logout(c *gin.Context) {
	if _, err := h.ops.Logout.Do(c.Request.Context(), restCaller(c), nil); err != nil {
		writeOpJSONError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

// ChangePassword rotates the caller's password and revokes their other
// sessions; the current one stays signed in. revoke_tokens: true also
// revokes the caller's personal access tokens.
func (h *AuthHandler) ChangePassword(c *gin.Context) {
	var req struct {
		OldPassword  string `json:"old_password" binding:"required"`
		NewPassword  string `json:"new_password" binding:"required"`
		RevokeTokens bool   `json:"revoke_tokens"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	_, err := h.ops.ChangePassword.Do(c.Request.Context(), restCaller(c), &operations.ChangePasswordRequest{
		OldPassword: req.OldPassword, NewPassword: req.NewPassword, RevokeTokens: req.RevokeTokens,
	})
	if err != nil {
		writeOpJSONError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

type authSessionItem struct {
	TokenID       string     `json:"token_id"`
	UserAgent     string     `json:"user_agent,omitempty"`
	CreatedAt     time.Time  `json:"created_at"`
	ExpiresAt     time.Time  `json:"expires_at"`
	IdleExpiresAt time.Time  `json:"idle_expires_at"`
	LastUsedAt    *time.Time `json:"last_used_at,omitempty"`
	LastUsedIP    string     `json:"last_used_ip,omitempty"`
	Current       bool       `json:"current"`
}

// ListSessions returns the caller's own live sessions ("logged-in
// devices").
func (h *AuthHandler) ListSessions(c *gin.Context) {
	res, err := h.ops.ListAuthSessions.Do(c.Request.Context(), restCaller(c), nil)
	if err != nil {
		writeOpJSONError(c, err)
		return
	}
	out := make([]authSessionItem, 0, len(res.Sessions))
	for _, s := range res.Sessions {
		out = append(out, authSessionItem{
			TokenID: s.TokenID, UserAgent: s.UserAgent, CreatedAt: s.CreatedAt,
			ExpiresAt: s.ExpiresAt, IdleExpiresAt: s.IdleExpiresAt,
			LastUsedAt: s.LastUsedAt, LastUsedIP: s.LastUsedIP, Current: s.TokenID == res.Current,
		})
	}
	c.JSON(http.StatusOK, gin.H{"sessions": out})
}

// RevokeSession revokes one of the caller's sessions. Another user's
// is "not found", like a missing one.
func (h *AuthHandler) RevokeSession(c *gin.Context) {
	_, err := h.ops.RevokeAuthSession.Do(c.Request.Context(), restCaller(c), &operations.AuthSessionRequest{SessionID: c.Param("sid")})
	switch {
	case operations.ObjectMissing(err, operations.PersonalSession):
		c.JSON(http.StatusNotFound, gin.H{"error": "not found"})
	case err != nil:
		writeOpJSONError(c, err)
	default:
		c.Status(http.StatusNoContent)
	}
}
