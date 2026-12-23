package authn

import (
	"context"
	"errors"
	"time"

	"github.com/WangYihang/Platypus/internal/optoken"
	"github.com/WangYihang/Platypus/internal/storage"
)

// TokenVerifier turns a raw opaque token off the wire into an
// authenticated *Principal. It owns the cache + DB lookup decision and
// the prefix-to-kind dispatch — the HTTP adapter's RequireAuth
// delegates here once it has stripped the Bearer scheme. JWT verification stays in
// TokenIssuer; this verifier is exclusively for opaque kinds.
type TokenVerifier struct {
	db    *storage.DB
	cache *optoken.Cache
	clock func() time.Time
	// Listeners that also hear every revocation: the /notify hub
	// re-checks the matching open sockets, the WebSocket ticket store
	// drops tickets minted for them. See Invalidate.
	onInvalidate     []func(tokenID string)
	onInvalidateUser []func(userID string)
	onInvalidateRole []func(slug string)
}

// NewTokenVerifier constructs a verifier sharing the storage handle
// with the rest of the API. Cache is required: zero-cache deployments
// would push every authenticated request into a DB read on each call.
func NewTokenVerifier(db *storage.DB, cache *optoken.Cache) *TokenVerifier {
	return &TokenVerifier{db: db, cache: cache, clock: time.Now}
}

// WithClock substitutes the clock used for cache-hit expiry comparison.
// Tests use it; production keeps time.Now.
func (v *TokenVerifier) WithClock(now func() time.Time) *TokenVerifier {
	v.clock = now
	return v
}

// SessionIdleWindow is how far ahead each successful Verify pushes a
// user_session's idle_expires_at. 24h matches the documented session
// behaviour: a user idle longer than this re-authenticates regardless
// of the hard ExpiresAt.
const SessionIdleWindow = 24 * time.Hour

// Verify resolves the raw token and returns the authenticated principal
// alongside a reason string callers log to the audit trail. The reason
// is one of:
//
//	"success"      — *Principal populated
//	"unrecognized" — prefix doesn't match any known kind (incl. JWTs)
//	"malformed"    — prefix matches but body is invalid
//	"unknown" / "invalid_secret" / "expired" / "idle_expired" / "revoked"
//	               — storage.AuthTokens.Verify reasons
//
// On any non-success reason the principal is nil; the caller maps the
// reason to a 401 / 403 with a generic body.
func (v *TokenVerifier) Verify(ctx context.Context, raw string) (*Principal, string, error) {
	kind, prefix, ok := optoken.DetectKind(raw)
	if !ok {
		return nil, "unrecognized", nil
	}
	id, secret, err := optoken.Parse(raw, prefix)
	if err != nil {
		return nil, "malformed", nil
	}
	now := v.clock()

	// A cache hit short-circuits the DB.
	if p := v.cached(id, secret, kind, now); p != nil {
		return p, "success", nil
	}

	verified, reason, err := v.db.AuthTokens().Verify(ctx, id, secret, kind, now)
	if err != nil {
		return nil, "", err
	}
	if reason != "success" {
		return nil, reason, nil
	}

	// Sessions and PATs act with their owner's live role.
	if kind == optoken.KindUserSession || kind == optoken.KindPAT {
		if !v.refreshOwner(ctx, verified, kind) {
			return nil, "revoked", nil
		}
	}

	v.cache.Put(id, verified)

	// last_used_* update runs detached so it never blocks the
	// request hot path. Sessions also need their idle window
	// pushed forward — that's the sliding-window mechanism. Other token kinds
	// pass nil so idle_expires_at stays NULL on their rows.
	var newIdle *time.Time
	if kind == optoken.KindUserSession {
		bumped := now.Add(SessionIdleWindow)
		newIdle = &bumped
	}
	go func(id string, idle *time.Time, t time.Time) {
		bg := context.WithoutCancel(ctx)
		ctx2, cancel := context.WithTimeout(bg, 2*time.Second)
		defer cancel()
		// Errors are best-effort; a missed touch is a stale
		// last_used, not a security issue.
		_ = v.db.AuthTokens().TouchLastUsed(ctx2, id, "", "", idle, t)
	}(id, newIdle, now)

	return PrincipalFromVerified(verified), "success", nil
}

// cached returns the principal of a cached token whose secret, kind and
// deadlines still check out; anything off drops the entry, so a fresh
// DB lookup gives the authoritative reason. The secret is checked
// against the cached hash so a token id seen in a log does not
// impersonate its holder; the cache TTL only bounds a missed
// invalidation, it does not replace the per-row expiries.
func (v *TokenVerifier) cached(id string, secret []byte, kind optoken.Kind, now time.Time) *Principal {
	c, hit := v.cache.Get(id)
	if !hit {
		return nil
	}
	if c.Kind == kind && optoken.Equal(optoken.Hash(secret), c.Hash) &&
		c.ExpiresAt.After(now) && (c.IdleExpiresAt.IsZero() || c.IdleExpiresAt.After(now)) {
		return PrincipalFromVerified(c)
	}
	v.cache.Invalidate(id)
	return nil
}

// refreshOwner gives a session or PAT its owner's live username and
// role; a session also gets the role's permissions as its scopes. The
// admin user and role handlers clear the cache on every change, so a
// demotion applies on the next request (the cache TTL bounds a missed
// one). A PAT keeps its stored scopes: authz intersects them on every
// call with the owner's live role in the project the call acts on (the
// global role for server permissions). A deleted owner or a missing
// role row reports false (treated as revoked).
func (v *TokenVerifier) refreshOwner(ctx context.Context, verified *optoken.Verified, kind optoken.Kind) bool {
	u, err := v.db.Users().GetByID(ctx, verified.UserID)
	if err != nil {
		return false
	}
	ceiling, err := v.rolePermissions(ctx, string(u.Role))
	if err != nil {
		return false
	}
	verified.Role, verified.Username = u.Role, u.Username
	if kind == optoken.KindUserSession {
		verified.Scopes = ceiling
	}
	return true
}

// Revocation and the verification cache (#439)
//
// Verify caches a successful lookup for the cache TTL (30s in
// production), so every write that revokes a token or changes what
// it grants must also clear the cache, or the old grant keeps
// working until the entry ages out. The write paths call:
//
//	Invalidate(tokenID)   logout, session revocation, PAT revocation,
//	                      the other sessions on an own-password change
//	InvalidateUser(id)    admin password reset, admin role change,
//	                      user delete (UsersHandler's change hook)
//	InvalidateRole(slug)  role permission edits (AdminRolesHandler)
//
// always after the storage write commits and before the response is
// written, so the caller's next request already sees the change.
// Each call clears this verifier's cache and then tells the
// listeners registered with OnInvalidate / OnInvalidateUser (the
// /notify hub, the WebSocket ticket store), which are the only other
// in-memory state keyed by token or user. RBAC project gates read
// project_members on every request and cache nothing.
//
// Multiple replicas (#425): the cluster bus registers with
// OnInvalidate, OnInvalidateUser and OnInvalidateRole to publish what
// this replica revoked, and every other replica applies what it
// receives with InvalidateLocal / InvalidateUserLocal /
// InvalidateRoleLocal (plus its own /notify hub; WebSocket tickets
// live in the database there). The *Local forms do not notify
// listeners, so a received event is not republished. When the bus
// listener reconnects (it may have missed events) InvalidateAllLocal
// empties the cache. An alternative that needs no bus is a per-user
// revocation generation column checked on every cache hit, which costs
// the DB read the cache exists to avoid.

// Invalidate drops the cache entry for tokenID and notifies the
// listeners. Called by the token revoke handlers after the storage
// write commits, so the next request observes the change at once.
func (v *TokenVerifier) Invalidate(tokenID string) {
	v.InvalidateLocal(tokenID)
	for _, fn := range v.onInvalidate {
		fn(tokenID)
	}
}

// InvalidateLocal drops the cache entry for tokenID without telling
// the listeners.
func (v *TokenVerifier) InvalidateLocal(tokenID string) {
	v.cache.Invalidate(tokenID)
}

// InvalidateUser drops every cached token of userID (sessions and
// PATs) and notifies the listeners. Called after a write that
// revokes the user's tokens or changes their role, or deletes them.
func (v *TokenVerifier) InvalidateUser(userID string) {
	v.InvalidateUserLocal(userID)
	for _, fn := range v.onInvalidateUser {
		fn(userID)
	}
}

// InvalidateUserLocal is InvalidateUser without telling the
// listeners.
func (v *TokenVerifier) InvalidateUserLocal(userID string) {
	if userID == "" {
		return
	}
	v.cache.InvalidateMatching(func(e *optoken.Verified) bool { return e.UserID == userID })
}

// InvalidateRole drops every cached token whose holder has role slug,
// so edits to the role's permissions apply on the next request.
func (v *TokenVerifier) InvalidateRole(slug string) {
	v.InvalidateRoleLocal(slug)
	for _, fn := range v.onInvalidateRole {
		fn(slug)
	}
}

// InvalidateRoleLocal is InvalidateRole without telling the listeners.
func (v *TokenVerifier) InvalidateRoleLocal(slug string) {
	v.cache.InvalidateMatching(func(e *optoken.Verified) bool { return string(e.Role) == slug })
}

// InvalidateAllLocal empties the cache. A replica whose bus listener
// reconnected calls it, since it may have missed revocations.
func (v *TokenVerifier) InvalidateAllLocal() { v.cache.InvalidateAll() }

// OnInvalidateRole adds fn to the listeners that hear every
// InvalidateRole. Register at startup.
func (v *TokenVerifier) OnInvalidateRole(fn func(slug string)) {
	v.onInvalidateRole = append(v.onInvalidateRole, fn)
}

// OnInvalidate adds fn to the listeners that hear every Invalidate.
// Register at startup, before the server takes requests.
func (v *TokenVerifier) OnInvalidate(fn func(tokenID string)) {
	v.onInvalidate = append(v.onInvalidate, fn)
}

// OnInvalidateUser adds fn to the listeners that hear every
// InvalidateUser. Register at startup, before the server takes
// requests.
func (v *TokenVerifier) OnInvalidateUser(fn func(userID string)) {
	v.onInvalidateUser = append(v.onInvalidateUser, fn)
}

// Refresh re-reads an already-authenticated principal's token row and
// user, without the secret: ok is false once the token is revoked or
// expired (sessions: idle-expired too) or the user is gone, and the
// principal returned carries the user's current role and scopes. The
// /notify hub calls it so an open socket follows revocation and role
// changes. It does not push the idle window forward. A lookup that
// fails is false too; Recheck tells the two apart.
func (v *TokenVerifier) Refresh(ctx context.Context, p *Principal) (*Principal, bool) {
	cur, err := v.Recheck(ctx, p)
	return cur, err == nil
}

// ErrSignedOut is Recheck's answer for a token that is no longer valid.
var ErrSignedOut = errors.New("signed out")

// Recheck is Refresh with the reason: ErrSignedOut when the token or its
// user is no longer valid, any other error when that could not be read.
func (v *TokenVerifier) Recheck(ctx context.Context, p *Principal) (*Principal, error) {
	if p == nil || p.TokenID == "" {
		return nil, ErrSignedOut
	}
	userID, scopes, enforced, err := v.liveToken(ctx, p)
	if err != nil {
		return nil, signedOut(err)
	}
	if userID != p.UserID {
		return nil, ErrSignedOut
	}
	u, err := v.db.Users().GetByID(ctx, userID)
	if err != nil {
		return nil, signedOut(err)
	}
	ceiling, err := v.rolePermissions(ctx, string(u.Role))
	if err != nil {
		return nil, signedOut(err)
	}
	cur := *p
	cur.Role, cur.Username = u.Role, u.Username
	if p.Kind == PrincipalUser {
		cur.Scopes = ceiling
	} else {
		cur.Scopes, cur.ScopesEnforced = scopes, enforced
	}
	return &cur, nil
}

// signedOut is err, or ErrSignedOut when it says that a row is gone.
func signedOut(err error) error {
	if errors.Is(err, storage.ErrNotFound) {
		return ErrSignedOut
	}
	return err
}

// liveToken loads p's token row, ErrSignedOut when it is not usable any
// more, with its owner and (PATs) stored scopes and where they bind.
func (v *TokenVerifier) liveToken(ctx context.Context, p *Principal) (userID string, scopes []string, enforced bool, err error) {
	now := v.clock()
	if p.Kind == PrincipalUser {
		s, err := v.db.AuthTokens().GetSession(ctx, p.TokenID)
		if err != nil {
			return "", nil, false, err
		}
		if s.Revoked || !s.ExpiresAt.After(now) || !s.IdleExpiresAt.After(now) {
			return "", nil, false, ErrSignedOut
		}
		return s.UserID, nil, false, nil
	}
	t, err := v.db.AuthTokens().GetPAT(ctx, p.TokenID)
	if err != nil {
		return "", nil, false, err
	}
	if t.Revoked || !t.ExpiresAt.After(now) {
		return "", nil, false, ErrSignedOut
	}
	return t.UserID, t.Scopes, t.ScopesEnforced, nil
}

// rolePermissions returns the live permission set for a role slug.
// Driven off the roles / role_permissions tables so admin edits to
// a role take effect on the next Verify, no token reissue required.
// An unknown slug is propagated as ErrNotFound; callers map that to
// "revoked" to avoid running with a stale (admin-edited-out) role.
func (v *TokenVerifier) rolePermissions(ctx context.Context, slug string) ([]string, error) {
	role, err := v.db.Roles().Get(ctx, slug)
	if err != nil {
		return nil, err
	}
	return role.Permissions, nil
}
