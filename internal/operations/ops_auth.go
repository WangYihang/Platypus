package operations

import (
	"cmp"
	"context"
	"crypto/subtle"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authn"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/backup"
	"github.com/WangYihang/Platypus/internal/optoken"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
)

// Signing in and the caller's own browser sessions.
// auth_info, bootstrap and login are Public: the request carries its
// own credential (a password, the bootstrap secret) or asks for
// nothing secret. The others act on the caller's own sessions only:
// another user's session is "not found". Those that change something are
// ChangeAccount, which an access token may not do; it may only end itself,
// with logout.

// SessionHardTTL is the absolute upper bound on a browser session's
// lifetime; the sliding idle window (authn.SessionIdleWindow) signs
// inactive users out far sooner.
const SessionHardTTL = 30 * 24 * time.Hour

// LoginOutcome is how an attempt LoginThrottle.Begin let through ended.
type LoginOutcome int

const (
	// LoginUnchecked: no password was checked; the attempt does not count.
	LoginUnchecked LoginOutcome = iota
	LoginFailed
	LoginSucceeded
	// LoginSucceededHere is LoginSucceeded, but the other replicas are only
	// told by LoginThrottle.Succeeded.
	LoginSucceededHere
)

// LoginThrottle limits password checks. Begin reserves an attempt before
// its password is checked, so parallel attempts see each other, and
// waits for its turn when many are being checked. It returns the
// function that ends the attempt (only the first call counts), or nil
// and how long to wait when the attempt is refused.
type LoginThrottle interface {
	Begin(ctx context.Context, ip, username string) (end func(LoginOutcome), retryAfter time.Duration)
	// Succeeded tells the other replicas that an attempt succeeded at a time,
	// which waits for the database.
	Succeeded(ip, username string, at time.Time)
}

// beginAttempt is t.Begin; without a throttle every attempt goes ahead.
func beginAttempt(ctx context.Context, t LoginThrottle, ip, username string) (func(LoginOutcome), time.Duration) {
	if t == nil {
		return func(LoginOutcome) {}, 0
	}
	return t.Begin(ctx, ip, username)
}

// AuthInfo is what the sign-in screen needs before anyone signs in.
type AuthInfo struct {
	Product           string `json:"product"`
	AdminBootstrapped bool   `json:"admin_bootstrapped"`
	// CanRestore is true while the server takes a backup instead of a first
	// administrator.
	CanRestore bool `json:"can_restore"`
	// Passkeys is true if somebody can sign in with one at the address that the
	// request names.
	Passkeys bool `json:"passkeys"`
}

// AuthInfoRequest asks for AuthInfo.
type AuthInfoRequest struct {
	// Address is the host in the address bar, with its port; "" if unknown.
	Address string
}

func (*AuthInfoRequest) scope() Scope { return Scope{} }

// BootstrapRequest creates the first admin.
type BootstrapRequest struct {
	Secret   string
	Username string
	Password string
}

func (*BootstrapRequest) scope() Scope { return Scope{} }

// LoginRequest signs a user in with a password and, for a user with a second
// factor, a code of the app or a recovery code.
type LoginRequest struct {
	Username string
	Password string
	Code     string
}

func (*LoginRequest) scope() Scope { return Scope{} }

// NewSession is a browser session just issued. Token, its plaintext,
// leaves the server only here.
type NewSession struct {
	Token   string
	Session *storage.UserSession
	User    *user.User
	// Factor is what the code told, nil without a second factor.
	Factor *usedFactor
	// MustSetUp: the session can only set up a second factor.
	MustSetUp bool
}

// AuthRequest is a request about the caller alone.
type AuthRequest struct{}

func (*AuthRequest) scope() Scope { return Scope{} }

// ChangePasswordRequest changes the caller's password.
type ChangePasswordRequest struct {
	OldPassword string
	NewPassword string
	// RevokeTokens also revokes every personal access token of the
	// caller. Off by default: tokens are meant to outlive a routine
	// password change.
	RevokeTokens bool
}

func (*ChangePasswordRequest) scope() Scope { return Scope{} }

// AuthSessions are the caller's live browser sessions.
type AuthSessions struct {
	Sessions []*storage.UserSession
	// Current is the session the call came with.
	Current string
}

// AuthSessionRequest names one of the caller's sessions.
type AuthSessionRequest struct {
	SessionID string
}

func (r *AuthSessionRequest) scope() Scope {
	return Scope{Personal: &ObjectRef{Kind: PersonalSession, ID: r.SessionID}}
}

func authAudit(action string) *AuditSpec {
	return &AuditSpec{Category: storage.CategoryAuth, Action: action}
}

func (s *Service) registerAuth() {
	s.AuthInfo = define(s, Spec{Name: "auth_info", Action: authz.Public, Reach: ReachNoHosts}, s.authInfo)
	s.Bootstrap = define(s, Spec{
		Name: "bootstrap", Action: authz.Public, Reach: ReachNoHosts, SideEffect: Additive, Audit: authAudit("user.bootstrap"),
	}, s.bootstrap)
	s.Login = define(s, Spec{
		Name: "login", Action: authz.Public, Reach: ReachNoHosts, SideEffect: Additive, Audit: authAudit("user.login"),
	}, s.login)
	s.SignInOptions = define(s, Spec{Name: "passkey_sign_in_options", Action: authz.Public, Reach: ReachNoHosts}, s.signInOptions)
	s.SignInWithPasskey = define(s, Spec{
		Name: "passkey_sign_in", Action: authz.Public, Reach: ReachNoHosts, SideEffect: Additive, Audit: authAudit("user.login"),
	}, s.signInWithPasskey)
	s.Logout = define(s, Spec{
		Name: "logout", ForTerminals: true, Action: authz.SignOut, Reach: ReachNoHosts, SideEffect: Destructive, Audit: authAudit("user.logout"),
	}, s.logout)
	s.ChangePassword = define(s, Spec{
		Name: "change_password", Action: authz.ChangeAccount, Reach: ReachNoHosts, SideEffect: Destructive, Audit: authAudit("user.password_change"),
	}, s.changePassword)
	s.ListAuthSessions = define(s, Spec{Name: "list_auth_sessions", Action: authz.Authenticated, Reach: ReachNoHosts}, s.listAuthSessions)
	s.RevokeAuthSession = define(s, Spec{
		Name: "revoke_auth_session", Action: authz.ChangeAccount, Reach: ReachNoHosts, SideEffect: Destructive, Audit: authAudit("user.session_revoke"),
	}, s.revokeAuthSession)
}

func (s *Service) authInfo(ctx context.Context, _ *Call, req *AuthInfoRequest) (*AuthInfo, error) {
	n, err := s.db.Users().Count(ctx)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "count users", Err: err}
	}
	passkeys, err := s.passkeysAt(ctx, req.Address)
	if err != nil {
		return nil, err
	}
	return &AuthInfo{
		Product: "platypus", AdminBootstrapped: n > 0, Passkeys: passkeys,
		CanRestore: n == 0 && s.restores != nil && s.restores.Supported(),
	}, nil
}

// maySetUp allows what is only for a server without accounts, and only with
// its bootstrap secret.
func (s *Service) maySetUp(ctx context.Context, c *Call, secret string) error {
	if err := s.notSetUp(ctx, c); err != nil {
		return err
	}
	if subtle.ConstantTimeCompare([]byte(secret), []byte(s.bootstrapSecret)) != 1 {
		return s.refuseSetup(c, apierror.CodeUnauthenticated, "invalid secret")
	}
	if s.restores != nil && s.restores.Restoring() {
		return Errorf(apierror.CodeConflict, "%s", backup.ErrRestoring)
	}
	return nil
}

func (s *Service) notSetUp(ctx context.Context, c *Call) error {
	n, err := s.db.Users().Count(ctx)
	if err != nil {
		return &Error{Kind: apierror.CodeInternal, Msg: "count users", Err: err}
	}
	if n > 0 {
		return s.refuseSetup(c, apierror.CodeConflict, "already bootstrapped")
	}
	return nil
}

// refuseSetup answers a wrong secret or key. The right one is random and long,
// and never has to wait: others may have the same address.
func (s *Service) refuseSetup(c *Call, kind apierror.Code, why string) error {
	s.refusedByAddress(c, why)
	if ip := c.Caller.IP; s.setupLimiter != nil && !s.setupLimiter.Allow(ip) {
		return &Error{Kind: apierror.CodeRateLimited, Msg: "too many refused attempts — wait a moment and try again", RetryAfter: s.setupLimiter.RetryAfter(ip)}
	}
	return Errorf(kind, "%s", why)
}

// bootstrap creates the first admin, only while there is no user and
// only for the server's bootstrap secret, and signs it in.
func (s *Service) bootstrap(ctx context.Context, c *Call, req *BootstrapRequest) (*NewSession, error) {
	if err := s.maySetUp(ctx, c, req.Secret); err != nil {
		return nil, err
	}
	c.setMeta("username", req.Username)
	name, err := NewUserName(req.Username)
	if err != nil {
		return nil, err
	}
	hashed, err := user.HashPassword(req.Password)
	if err != nil {
		return nil, Errorf(apierror.CodeInvalidArgument, "%s", err.Error())
	}
	u := &user.User{
		ID: uuid.NewString(), Username: name, PasswordHash: hashed,
		Role: user.RoleAdmin, CreatedAt: time.Now().UTC(),
	}
	// CreateFirst re-checks "no user yet" atomically with the insert:
	// the Count above is only the cheap early answer.
	if err := s.db.Users().CreateFirst(ctx, u); err != nil {
		if errors.Is(err, storage.ErrUsersExist) {
			c.setOutcome(storage.OutcomeDenied, "already bootstrapped")
			return nil, Errorf(apierror.CodeConflict, "already bootstrapped")
		}
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "create user", Err: err}
	}
	c.setActorUser(u.ID)
	c.setTarget("user", u.ID, u.Username)
	c.setMeta("role", string(u.Role))
	if _, err := s.db.Projects().GetBySlug(ctx, "default"); errors.Is(err, storage.ErrNotFound) {
		_ = s.db.Projects().Create(ctx, &storage.Project{
			ID: uuid.NewString(), Name: "Default", Slug: "default",
			CreatedAt: time.Now().UTC(), CreatedBy: u.ID,
		})
	}
	if s.restores != nil {
		s.restores.Discard()
	}
	if s.hooks.Bootstrapped != nil {
		s.hooks.Bootstrapped()
	}
	return s.issueSession(ctx, c, u, nil)
}

// loginDummyHash is a bcrypt hash of an unguessable password, built
// once: the unknown-user path compares against it so its CPU cost
// matches a wrong password's. Empty if hashing failed (the OS RNG is
// gone), which only costs the timing flatness.
var loginDummyHash = sync.OnceValue(newLoginDummyHash)

func newLoginDummyHash() string {
	h, _ := user.HashPassword("platypus-login-timing-flat-dummy-do-not-use")
	return h
}

// errInvalidCredentials is every refused login's answer, whatever was
// wrong, so the answer does not tell which.
func errInvalidCredentials() error {
	return Errorf(apierror.CodeUnauthenticated, "invalid credentials")
}

// login checks a password and signs the user in. Failed attempts are
// throttled: once over budget, attempts are refused before any lookup
// or bcrypt work.
func (s *Service) login(ctx context.Context, c *Call, req *LoginRequest) (*NewSession, error) {
	ip := c.Caller.IP
	c.setMeta("username", TruncateForAudit(req.Username, maxUsernameRecorded))
	end, retryAfter := beginAttempt(ctx, s.loginThrottle, ip, req.Username)
	if end == nil {
		c.setAction("user.login_blocked")
		c.setMeta("client_ip", ip)
		s.refusedByAddress(c, "rate limit exceeded")
		return nil, &Error{Kind: apierror.CodeRateLimited, Msg: "too many login attempts — wait a moment and try again", RetryAfter: retryAfter}
	}
	defer end(LoginUnchecked)
	u, err := s.db.Users().GetByUsername(ctx, req.Username)
	if errors.Is(err, storage.ErrNotFound) {
		// Same bcrypt work as a wrong password, so timing does not
		// tell whether the user exists.
		if dummy := loginDummyHash(); dummy != "" {
			user.VerifyPassword(dummy, req.Password)
		}
		end(LoginFailed)
		loginFailed(c, "unknown_user", "unknown user")
		return nil, errInvalidCredentials()
	}
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "lookup user", Err: err}
	}
	hash := u.PasswordHash
	if !u.HasPassword() {
		hash = loginDummyHash() // the same work here too
	}
	if !user.VerifyPassword(hash, req.Password) || !u.HasPassword() {
		end(LoginFailed)
		c.setTarget("user", u.ID, u.Username)
		loginFailed(c, "bad_password", "invalid password")
		return nil, errInvalidCredentials()
	}
	c.setTarget("user", u.ID, u.Username)
	before, err := s.secondFactorOf(ctx, u.ID)
	if err != nil {
		return nil, err
	}
	factor, mustSetUp, err := s.loginFactor(ctx, c, u, before, req.Code)
	if err != nil {
		return nil, err // ends the attempt as LoginUnchecked: the password was right, the user is not in
	}
	end(LoginSucceededHere)
	// Behind the session, whose transaction would else wait for theirs.
	defer s.noteSignIn(ctx, u.ID, ip, req.Username, time.Now())
	c.setActorUser(u.ID)
	c.setMeta("username", u.Username)
	c.setMeta("method", "password")
	if factor != nil {
		c.setMeta("method", factor.Method)
	}
	out, err := s.sessionAfter(ctx, c, u, before, nil)
	if err != nil {
		return nil, err
	}
	out.Factor, out.MustSetUp = factor, mustSetUp
	return out, nil
}

// noteSignIn stores what a sign-in at a time leaves besides its session, after
// the answer. username is as it was typed, which is what the throttle counts.
func (s *Service) noteSignIn(ctx context.Context, userID, ip, username string, at time.Time) {
	s.later.Do(ctx, "last sign-in", func(ctx context.Context) error { return s.db.Users().TouchLastLogin(ctx, userID, at) })
	if s.loginThrottle != nil && username != "" {
		s.later.Do(ctx, "wrong passwords before a sign-in", func(context.Context) error {
			s.loginThrottle.Succeeded(ip, username, at)
			return nil
		})
	}
}

// sessionAfter is issueSession after a sign-in that began with the second
// factor before, and with a passkey unless with is nil.
func (s *Service) sessionAfter(ctx context.Context, c *Call, u *user.User, before *storage.SecondFactor, with *storage.PasskeyUse) (*NewSession, error) {
	out, err := s.issueSession(ctx, c, u, with)
	if err != nil {
		return nil, err
	}
	if err := s.sameFactor(ctx, c, u.ID, before, out.Session.TokenID); err != nil {
		return nil, err
	}
	return out, nil
}

// sameFactor ends a new session if the second factor changed since before: a
// change ends the sessions it sees, and may have missed this one.
func (s *Service) sameFactor(ctx context.Context, c *Call, userID string, before *storage.SecondFactor, sessionID string) error {
	now, err := s.secondFactorOf(ctx, userID)
	if err == nil && (now == nil) == (before == nil) && (now == nil || now.CreatedAt.Equal(before.CreatedAt)) {
		return nil
	}
	if rerr := s.db.AuthTokens().Revoke(ctx, sessionID, userID, "second factor changed", time.Now().UTC()); rerr != nil {
		return &Error{Kind: apierror.CodeInternal, Msg: "revoke session", Err: rerr}
	}
	if err != nil {
		return err
	}
	loginFailed(c, "factor_changed", "the second factor changed during the sign-in")
	return refuseCode(apierror.CodeSecondFactorRequired, CodeMissing, "the second factor has just changed: sign in again", now)
}

// loginFactor asks for the second factor f, if any, of a user whose password was right.
// It returns nil for a user without one, and whether they must set one up. Where
// one is required, a user with a passkey instead has to use that.
func (s *Service) loginFactor(ctx context.Context, c *Call, u *user.User, f *storage.SecondFactor, code string) (*usedFactor, bool, error) {
	if f == nil {
		must, err := s.mustHaveSecondFactor(ctx, u)
		if err != nil || !must {
			return nil, false, err
		}
		hosts, err := s.passkeyHosts(ctx, u.ID)
		if err != nil || len(hosts) == 0 {
			return nil, true, err
		}
		c.skipAudit() // as below
		return nil, false, &Error{
			Kind: apierror.CodeSecondFactorRequired, Msg: "this account signs in with its passkey, at " + strings.Join(hosts, ", "),
			Err: &SecondFactorRefused{Reason: CodeMissing, Methods: []string{FactorPasskey}, ServerTime: time.Now().UTC(), PasskeyHosts: hosts},
		}
	}
	if code == "" {
		c.skipAudit() // the usual first step, not a failure
		return nil, false, refuseCode(apierror.CodeSecondFactorRequired, CodeMissing,
			"a code of the second factor is needed too; programs use an access token", f)
	}
	used, err := s.useCode(ctx, u.ID, code, apierror.CodeSecondFactorRequired, nil)
	if refused, ok := errors.AsType[*SecondFactorRefused](err); ok {
		reason := map[string]string{CodeLocked: "code_locked"}[refused.Reason]
		loginFailed(c, cmp.Or(reason, "wrong_code"), "the code of the second factor: "+refused.Reason)
	}
	return used, false, err
}

// maxUsernameRecorded bounds a name that nobody has checked, in bytes.
const maxUsernameRecorded = 256

// refusedByAddress records a refusal that anybody can cause, once for each
// address and action in a while.
func (s *Service) refusedByAddress(c *Call, why string) {
	c.setOutcome(storage.OutcomeDenied, why)
	if s.firstRefusal != nil && !s.firstRefusal(c.Spec.Name, c.Caller.IP) {
		c.skipAudit()
	}
}

// loginFailed records a refused password in the activity row.
func loginFailed(c *Call, reason, msg string) {
	c.setAction("user.login_failed")
	c.setMeta("reason", reason)
	c.setOutcome(storage.OutcomeDenied, msg)
}

// issueSession mints a browser session for u, who used a passkey unless with is
// nil.
func (s *Service) issueSession(ctx context.Context, c *Call, u *user.User, with *storage.PasskeyUse) (*NewSession, error) {
	if err := s.hasAccess(ctx, c, u.ID); err != nil {
		return nil, err
	}
	return s.storeSession(ctx, c, u, optoken.UserSessionPrefix, storage.UserSession{}, with)
}

// storeSession stores a session of u whose id begins with prefix. They
// used a passkey unless with is nil.
func (s *Service) storeSession(ctx context.Context, c *Call, u *user.User, prefix string, sess storage.UserSession, with *storage.PasskeyUse) (*NewSession, error) {
	id, _, hash, plaintext, err := optoken.Generate(prefix)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "generate session", Err: err}
	}
	now := time.Now().UTC()
	sess.TokenID, sess.SecretHash, sess.UserID, sess.UserAgent = id, hash, u.ID, c.Caller.UserAgent
	sess.CreatedAt, sess.ExpiresAt, sess.IdleExpiresAt = now, now.Add(SessionHardTTL), now.Add(authn.SessionIdleWindow)
	err = s.db.AuthTokens().CreateSessionWith(ctx, &sess, u.PasswordHash, with)
	if isStalePasskey(err) {
		loginFailed(c, "wrong_passkey", err.Error())
		return nil, errPasskey(apierror.CodeUnauthenticated)
	}
	if errors.Is(err, storage.ErrPasswordChanged) {
		loginFailed(c, "password_changed", "the password changed during the sign-in")
		return nil, errInvalidCredentials()
	}
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "persist session", Err: err}
	}
	return &NewSession{Token: plaintext, Session: &sess, User: u}, nil
}

// logout ends the session or the access token the call came with, and only
// that. Idempotent.
func (s *Service) logout(ctx context.Context, c *Call, _ *AuthRequest) (*Done, error) {
	tokenID := c.Caller.TokenID
	c.setTarget("user", c.Caller.UserID, "")
	if c.Caller.Token {
		c.setTarget("user_pat", tokenID, tokenID)
	}
	if tokenID == "" {
		return &Done{}, nil
	}
	err := s.db.AuthTokens().Revoke(ctx, tokenID, c.Caller.UserID, "logout", time.Now().UTC())
	if err != nil && !errors.Is(err, storage.ErrNotFound) {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "end the session", Err: err}
	}
	s.tokenRevoked(tokenID)
	return &Done{}, nil
}

// tokenRevoked runs Hooks.TokenRevoked.
func (s *Service) tokenRevoked(tokenID string) {
	if s.hooks.TokenRevoked != nil {
		s.hooks.TokenRevoked(tokenID)
	}
}

// changePassword rotates the caller's password and revokes every other
// session of theirs, so a stolen one does not outlive the change. The
// session the call came with stays signed in. With RevokeTokens the
// caller's personal access tokens are revoked too. The audit row says
// how many of each were revoked.
func (s *Service) changePassword(ctx context.Context, c *Call, req *ChangePasswordRequest) (*Done, error) {
	c.setTarget("user", c.Caller.UserID, c.Caller.Username)
	u, err := s.db.Users().GetByID(ctx, c.Caller.UserID)
	if err != nil {
		return nil, userLookup(err, "lookup user")
	}
	end, err := s.checkOwnPassword(ctx, c, u, req.OldPassword)
	if err != nil {
		return nil, err
	}
	defer end(LoginUnchecked)
	hashed, err := user.HashPassword(req.NewPassword)
	end(LoginSucceeded) // both hashes ran in the one turn
	if err != nil {
		return nil, Errorf(apierror.CodeInvalidArgument, "%s", err.Error())
	}
	err = s.db.Users().ReplacePasswordHash(ctx, u.ID, u.PasswordHash, hashed)
	if errors.Is(err, storage.ErrPasswordChanged) {
		return nil, Errorf(apierror.CodeConflict, "the password has just been changed: sign in again")
	}
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "update password", Err: err}
	}
	revoked, err := s.revokeOtherSessions(ctx, c, u.ID, "password change")
	c.setMeta("sessions_revoked", revoked)
	if err != nil {
		return nil, err
	}
	if !req.RevokeTokens {
		c.setMeta("tokens_revoked", 0)
		return &Done{}, nil
	}
	pats, err := s.db.AuthTokens().RevokeAllPATsForUser(ctx, u.ID, u.ID, "password change", time.Now().UTC())
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "revoke tokens", Err: err}
	}
	for _, id := range pats {
		s.tokenRevoked(id)
	}
	c.setMeta("tokens_revoked", len(pats))
	return &Done{}, nil
}

// checkOwnPassword checks the password of the signed-in caller u. The returned
// function ends the attempt, after what else needs the turn.
func (s *Service) checkOwnPassword(ctx context.Context, c *Call, u *user.User, password string) (end func(LoginOutcome), err error) {
	// Counted per session or token, not per user, so that sessions do
	// not limit each other.
	end, retryAfter := beginAttempt(ctx, s.passwordThrottle, c.Caller.IP, c.Caller.TokenID)
	if end == nil {
		return nil, &Error{Kind: apierror.CodeRateLimited, Msg: "too many wrong passwords — wait a moment and try again", RetryAfter: retryAfter}
	}
	if !user.VerifyPassword(u.PasswordHash, password) {
		end(LoginFailed)
		// Not apierror.CodeUnauthenticated: the caller is signed in, and clients
		// read a 401 as a lost session.
		return nil, Errorf(apierror.CodeForbidden, "current password is incorrect")
	}
	return end, nil
}

// revokeOtherSessions ends the sessions of a user but the one the call came
// with, and returns how many.
func (s *Service) revokeOtherSessions(ctx context.Context, c *Call, userID, reason string) (int, error) {
	sessions, err := s.db.AuthTokens().ListSessionsForUser(ctx, userID)
	if err != nil {
		return 0, &Error{Kind: apierror.CodeInternal, Msg: "list sessions", Err: err}
	}
	revoked := 0
	for _, sess := range sessions {
		if sess.TokenID == c.Caller.TokenID {
			continue
		}
		if rerr := s.db.AuthTokens().Revoke(ctx, sess.TokenID, userID, reason, time.Now().UTC()); rerr != nil && !errors.Is(rerr, storage.ErrNotFound) {
			err = &Error{Kind: apierror.CodeInternal, Msg: "revoke sessions", Err: rerr}
			continue
		}
		revoked++
		s.tokenRevoked(sess.TokenID)
	}
	return revoked, err
}

func (s *Service) listAuthSessions(ctx context.Context, c *Call, _ *AuthRequest) (*AuthSessions, error) {
	if c.Caller.Limited() { // they are of the account, not of its projects
		return nil, Errorf(apierror.CodeSessionRequired, "a token for chosen projects cannot list the sessions of its owner: sign in to do this")
	}
	sessions, err := s.db.AuthTokens().ListSessionsForUser(ctx, c.Caller.UserID)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "list sessions", Err: err}
	}
	return &AuthSessions{Sessions: sessions, Current: c.Caller.TokenID}, nil
}

func (s *Service) revokeAuthSession(ctx context.Context, c *Call, req *AuthSessionRequest) (*Done, error) {
	c.setTarget("auth_session", req.SessionID, "")
	_ = s.db.AuthTokens().Revoke(ctx, req.SessionID, c.Caller.UserID, "user revoked", time.Now().UTC())
	s.tokenRevoked(req.SessionID)
	return &Done{}, nil
}
