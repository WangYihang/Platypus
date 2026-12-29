package api

import (
	"context"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authn"
	"github.com/WangYihang/Platypus/internal/backup"
	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/optoken"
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
	login := newLoginThrottle()
	deps := operations.Deps{
		DB: db, BootstrapSecret: bootstrapSecret, LoginThrottle: login, PasswordThrottle: newPasswordThrottle(login.gate),
		SetupLimiter: addressThrottle{newThrottle(setupRateConfig)}, FirstRefusal: FirstRefusal(),
		Later: &operations.Later{}, Codes: authn.NewMemoryTickets(), Refresh: refreshPrincipal(verifier),
		Hooks: operations.Hooks{TokenRevoked: tokenRevokedHook(verifier)},
	}
	if verifier != nil {
		deps.Hooks.UserChanged = verifier.InvalidateUser
		deps.SecondFactorRequired = verifier.SecondFactorRequired
	}
	return &AuthHandler{deps: deps, ops: operations.New(deps)}
}

// PasswordThrottle limits the checks of the password of a signed-in user.
func (h *AuthHandler) PasswordThrottle() operations.LoginThrottle { return h.deps.PasswordThrottle }

// WithPasskeys says where people can sign in with a passkey.
func (h *AuthHandler) WithPasskeys(p *operations.Passkeys) *AuthHandler {
	h.deps.Passkeys = p
	h.ops = operations.New(h.deps)
	return h
}

// Wait waits, until ctx ends, for what sign-ins have still to store. Call it when
// no request is left.
func (h *AuthHandler) Wait(ctx context.Context) { h.deps.Later.Wait(ctx) }

// OnBootstrapped runs fn once bootstrap has created the first admin.
func (h *AuthHandler) OnBootstrapped(fn func()) *AuthHandler {
	h.deps.Hooks.Bootstrapped = fn
	h.ops = operations.New(h.deps)
	return h
}

// WithRestores lets a new server take a backup instead of a first admin.
func (h *AuthHandler) WithRestores(in *backup.Incoming) *AuthHandler {
	h.deps.Restores = in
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
	Secret   string `json:"secret" binding:"required" example:"the-secret-from-the-data-directory"`
	Username string `json:"username" binding:"required" example:"admin"`
	Password string `json:"password" binding:"required" minLength:"8" example:"correct-horse-battery-staple"`
}

type loginRequest struct {
	Username string `json:"username" binding:"required" example:"alice"`
	Password string `json:"password" binding:"required" example:"correct-horse-battery-staple"`
	// Code is of the second factor, if the user has one: the six digits of the
	// app, or a recovery code.
	Code string `json:"code,omitempty"`
}

type changePasswordRequest struct {
	OldPassword string `json:"old_password" binding:"required"`
	NewPassword string `json:"new_password" binding:"required" minLength:"8"`
	// RevokeTokens also revokes the caller's personal access tokens.
	RevokeTokens bool `json:"revoke_tokens,omitempty"`
}

type userBody struct {
	ID       string    `json:"id"`
	Username string    `json:"username"`
	Role     user.Role `json:"role" swaggertype:"string"`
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
	// MustSetUpSecondFactor: this session can only set up a second factor and
	// sign out.
	MustSetUpSecondFactor bool `json:"must_set_up_second_factor,omitempty"`
	// WrongCodes were given since the last sign-in with a right one.
	WrongCodes int `json:"wrong_codes,omitempty"`
	// RecoveryCodesLeft is set after signing in with a recovery code.
	RecoveryCodesLeft *int `json:"recovery_codes_left,omitempty"`
	// Confirmation is as in the answer of confirm_identity: whoever has just
	// signed in need not confirm at once who they are.
	Confirmation string `json:"confirmation,omitempty"`
}

func writeNewSession(c *gin.Context, s *operations.NewSession) {
	c.JSON(http.StatusOK, newLoginResponse(s))
}

func newLoginResponse(s *operations.NewSession) loginResponse {
	out := loginResponse{
		SessionToken:  s.Token,
		TokenID:       s.Session.TokenID,
		ExpiresAt:     s.Session.ExpiresAt,
		IdleExpiresAt: s.Session.IdleExpiresAt,
		User:          &userBody{ID: s.User.ID, Username: s.User.Username, Role: s.User.Role},

		MustSetUpSecondFactor: s.MustSetUp,
	}
	if s.Confirmed != nil {
		out.Confirmation = s.Confirmed.Receipt
	}
	if f := s.Factor; f != nil {
		out.WrongCodes = f.WrongCodes
		if f.Method == operations.FactorRecoveryCode {
			out.RecoveryCodesLeft = &f.RecoveryCodesLeft
		}
	}
	return out
}

// PublicInfo answers GET /api/v1/auth/info without a bearer token: what
// the onboarding wizard needs to show Log-in or First-time-setup.
//
// @Summary     Say whether the server is set up
// @Description Needs no token. admin_bootstrapped is false until the first administrator
// @Description exists. passkeys is true if somebody can sign in with one at the address.
// @ID          auth_info
// @x-web-ui    true
// @Tags        auth
// @Produce     json
// @Param       address query string false "The host in the address bar, with its port" example(platypus.example.com)
// @Success     200 {object} operations.AuthInfo
// @Router      /api/v1/auth/info [get]
func (h *AuthHandler) PublicInfo(c *gin.Context) {
	res, err := h.ops.AuthInfo.Do(c.Request.Context(), publicCaller(c), &operations.AuthInfoRequest{Address: c.Query("address")})
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, res)
}

// Bootstrap is the one-shot "set up the first admin" flow: only while
// there is no user, and only with the server's bootstrap secret.
//
// @Summary     Create the first administrator
// @Description Works once, on a server without users, with the secret from its data
// @Description directory. Signs the new administrator in.
// @ID          bootstrap
// @Tags        auth
// @Accept      json
// @Produce     json
// @Param       body body bootstrapRequest true "The secret and the new user"
// @Success     200 {object} loginResponse
// @Failure     400 {object} errorJSON "invalid body"
// @Failure     401 {object} errorJSON "wrong secret"
// @Failure     409 {object} errorJSON "there is a user already"
// @Failure     429 {object} errorJSON "too many refused attempts; Retry-After says how long to wait"
// @Router      /api/v1/auth/bootstrap [post]
func (h *AuthHandler) Bootstrap(c *gin.Context) {
	var req bootstrapRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		badRequest(c, "%s", err)
		return
	}
	res, err := h.ops.Bootstrap.Do(c.Request.Context(), publicCaller(c), &operations.BootstrapRequest{
		Secret: req.Secret, Username: req.Username, Password: req.Password,
	})
	if err != nil {
		writeError(c, err)
		return
	}
	writeNewSession(c, res)
}

// Login authenticates by username + password and mints a session. A wrong name
// and a wrong password get the same 401, and attempts are limited
// (loginThrottle): 429 with Retry-After. A user with a second factor needs a
// code too.
//
// @Summary     Sign in with a password
// @Description Answers a session token for a person. Programs use a personal access token
// @Description instead. For a user with a second factor, the right password without
// @Description a right code answers second_factor_required: send all three again.
// @ID          login
// @Tags        auth
// @Accept      json
// @Produce     json
// @Param       body body loginRequest true "User name, password and, with a second factor, the code"
// @Success     200 {object} loginResponse
// @Failure     400 {object} errorJSON "invalid body"
// @Failure     401 {object} secondFactorJSON "wrong user name or password; or second_factor_required, with reason and methods"
// @Failure     429 {object} errorJSON "too many attempts; Retry-After says how long to wait"
// @Router      /api/v1/auth/login [post]
func (h *AuthHandler) Login(c *gin.Context) {
	var req loginRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		badRequest(c, "%s", err)
		return
	}
	res, err := h.ops.Login.Do(c.Request.Context(), publicCaller(c), &operations.LoginRequest{
		Username: req.Username, Password: req.Password, Code: req.Code,
	})
	if err != nil {
		writeError(c, err)
		return
	}
	writeNewSession(c, res)
}

// Refresh is intentionally rejected: sessions slide their idle window,
// so there is nothing to refresh. 410 Gone tells clients migrating off
// the old JWT pair to stop calling it.
func (h *AuthHandler) Refresh(c *gin.Context) {
	writeCode(c, apierror.CodeGone, "endpoint deprecated: a session extends itself while it is used")
}

// Logout revokes the token the request came with. Idempotent.
//
// @Summary     Sign out
// @Description Ends the session or the personal access token the request was made with, and
// @Description nothing else.
// @ID          logout
// @Tags        auth
// @Produce     json
// @Success     204
// @Security    BearerAuth
// @Router      /api/v1/auth/logout [post]
func (h *AuthHandler) Logout(c *gin.Context) {
	if _, err := h.ops.Logout.Do(c.Request.Context(), restCaller(c), nil); err != nil {
		writeError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

// ChangePassword rotates the caller's password and revokes their other
// sessions; the current one stays signed in. revoke_tokens: true also
// revokes the caller's personal access tokens.
//
// @Summary     Change your password
// @Description Signs out all other sessions of the caller. Needs a signed-in session.
// @ID          change_password
// @x-web-ui    true
// @Tags        auth
// @Accept      json
// @Produce     json
// @Param       body body changePasswordRequest true "The old and the new password"
// @Success     204
// @Failure     400 {object} errorJSON "invalid body or new password"
// @Failure     403 {object} deniedJSON "the current password is wrong, or not a session"
// @Failure     429 {object} errorJSON "too many wrong passwords; Retry-After says how long to wait"
// @Security    BearerAuth
// @Router      /api/v1/auth/password [patch]
func (h *AuthHandler) ChangePassword(c *gin.Context) {
	caller := restCaller(c)
	var req changePasswordRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeUnparsed(c, h.ops.ChangePassword.Check(c.Request.Context(), caller, &operations.ChangePasswordRequest{}), "%s", err)
		return
	}
	_, err := h.ops.ChangePassword.Do(c.Request.Context(), caller, &operations.ChangePasswordRequest{
		OldPassword: req.OldPassword, NewPassword: req.NewPassword, RevokeTokens: req.RevokeTokens,
	})
	if err != nil {
		writeError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

type authSessionItem struct {
	TokenID string `json:"token_id"`
	// Name is that of a command line which is signed in for terminals only
	// (exchange_terminal_code). A browser has none.
	Name          string     `json:"name,omitempty"`
	ForTerminals  bool       `json:"for_terminals"`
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
//
// @Summary     List where you are signed in
// @ID          list_auth_sessions
// @x-web-ui    true
// @Tags        auth
// @Produce     json
// @Success     200 {object} object{sessions=[]authSessionItem}
// @Failure     403 {object} deniedJSON "a token for chosen projects"
// @Security    BearerAuth
// @Router      /api/v1/auth/sessions [get]
func (h *AuthHandler) ListSessions(c *gin.Context) {
	res, err := h.ops.ListAuthSessions.Do(c.Request.Context(), restCaller(c), nil)
	if err != nil {
		writeError(c, err)
		return
	}
	out := make([]authSessionItem, 0, len(res.Sessions))
	for _, s := range res.Sessions {
		out = append(out, authSessionItem{
			TokenID: s.TokenID, Name: s.Name, ForTerminals: optoken.ForTerminals(s.TokenID), UserAgent: s.UserAgent, CreatedAt: s.CreatedAt,
			ExpiresAt: s.ExpiresAt, IdleExpiresAt: s.IdleExpiresAt,
			LastUsedAt: s.LastUsedAt, LastUsedIP: s.LastUsedIP, Current: s.TokenID == res.Current,
		})
	}
	c.JSON(http.StatusOK, gin.H{"sessions": out})
}

// RevokeSession revokes one of the caller's sessions. Another user's
// is "not found", like a missing one.
//
// @Summary     Sign out one of your sessions
// @Description Needs a signed-in session: a personal access token cannot do this.
// @ID          revoke_auth_session
// @x-web-ui    true
// @Tags        auth
// @Produce     json
// @Param       sid path string true "token_id of the session"
// @Success     204
// @Failure     403 {object} deniedJSON "not a session"
// @Failure     404 {object} errorJSON "no such session of the caller"
// @Security    BearerAuth
// @Router      /api/v1/auth/sessions/{sid} [delete]
func (h *AuthHandler) RevokeSession(c *gin.Context) {
	_, err := h.ops.RevokeAuthSession.Do(c.Request.Context(), restCaller(c), &operations.AuthSessionRequest{SessionID: c.Param("sid")})
	switch {
	case operations.ObjectMissing(err, operations.PersonalSession):
		writeCode(c, apierror.CodeNotFound, "not found")
	case err != nil:
		writeError(c, err)
	default:
		c.Status(http.StatusNoContent)
	}
}
