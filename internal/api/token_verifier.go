package api

import (
	"context"
	"time"

	"github.com/WangYihang/Platypus/internal/optoken"
	"github.com/WangYihang/Platypus/internal/storage"
)

// TokenVerifier turns a raw opaque token off the wire into an
// authenticated *Principal. It owns the cache + DB lookup decision and
// the prefix-to-kind dispatch — RBAC's RequireAuth delegates here once
// it has stripped the Bearer scheme. JWT verification stays in
// TokenIssuer; this verifier is exclusively for opaque kinds.
type TokenVerifier struct {
	db    *storage.DB
	cache *optoken.Cache
	clock func() time.Time
	// onInvalidate, if set, also hears every Invalidate (the /notify
	// hub re-checks that token's open sockets).
	onInvalidate func(tokenID string)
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

	// Cache hit short-circuits the DB. We still verify the presented
	// secret against the cached hash so a stolen token id (e.g. from
	// logs) doesn't trivially impersonate the holder. We also check
	// for hard expiry / idle expiry against the cached deadlines —
	// the cache TTL is a separate bound that limits the "missed
	// invalidate" damage window, not a substitute for the per-row
	// expiries.
	if cached, hit := v.cache.Get(id); hit {
		if cached.Kind == kind &&
			optoken.Equal(optoken.Hash(secret), cached.Hash) &&
			cached.ExpiresAt.After(now) &&
			(cached.IdleExpiresAt.IsZero() || cached.IdleExpiresAt.After(now)) {
			return PrincipalFromVerified(cached), "success", nil
		}
		// Anything off → drop the entry and fall through to a fresh
		// DB Verify so the reason is authoritative.
		v.cache.Invalidate(id)
	}

	verified, reason, err := v.db.AuthTokens().Verify(ctx, id, secret, kind, now)
	if err != nil {
		return nil, "", err
	}
	if reason != "success" {
		return nil, reason, nil
	}

	// Sessions inherit role/username from the live users row so a
	// demote takes effect within one cache TTL (≤30s). PATs do the
	// same role refresh AND intersect their stored scope set against
	// the user's current role-permission ceiling — so a token issued
	// when its issuer was admin loses write scopes the moment the
	// holder is demoted to viewer, AND a PAT loses scopes the moment
	// an admin removes the corresponding permission from the role.
	// A users row deleted out from under a token, or a missing role
	// row, yields auth failure (treated as revoked).
	switch kind {
	case optoken.KindUserSession:
		u, err := v.db.Users().GetByID(ctx, verified.UserID)
		if err != nil {
			return nil, "revoked", nil
		}
		ceiling, err := v.rolePermissions(ctx, string(u.Role))
		if err != nil {
			return nil, "revoked", nil
		}
		verified.Role = u.Role
		verified.Username = u.Username
		verified.Scopes = ceiling
	case optoken.KindPAT:
		u, err := v.db.Users().GetByID(ctx, verified.UserID)
		if err != nil {
			return nil, "revoked", nil
		}
		ceiling, err := v.rolePermissions(ctx, string(u.Role))
		if err != nil {
			return nil, "revoked", nil
		}
		verified.Role = u.Role
		verified.Username = u.Username
		verified.Scopes = optoken.IntersectScopes(verified.Scopes, ceiling)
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

// Invalidate drops the cache entry for tokenID. Called by the token
// revoke / rotate handlers after the storage write commits, so the
// next request observes the change immediately on this node. (Cross-
// node invalidation is out of scope until Platypus runs multi-node.)
func (v *TokenVerifier) Invalidate(tokenID string) {
	v.cache.Invalidate(tokenID)
	if v.onInvalidate != nil {
		v.onInvalidate(tokenID)
	}
}

// OnInvalidate registers fn to run after every Invalidate. Set once at
// startup, before the server takes requests.
func (v *TokenVerifier) OnInvalidate(fn func(tokenID string)) {
	v.onInvalidate = fn
}

// Refresh re-reads an already-authenticated principal's token row and
// user, without the secret: ok is false once the token is revoked or
// expired (sessions: idle-expired too) or the user is gone, and the
// principal returned carries the user's current role and scopes. The
// /notify hub calls it so an open socket follows revocation and role
// changes. It does not push the idle window forward.
func (v *TokenVerifier) Refresh(ctx context.Context, p *Principal) (*Principal, bool) {
	if p == nil || p.TokenID == "" {
		return nil, false
	}
	userID, scopes, ok := v.liveToken(ctx, p)
	if !ok || userID != p.UserID {
		return nil, false
	}
	u, err := v.db.Users().GetByID(ctx, userID)
	if err != nil {
		return nil, false
	}
	ceiling, err := v.rolePermissions(ctx, string(u.Role))
	if err != nil {
		return nil, false
	}
	cur := *p
	cur.Role, cur.Username = u.Role, u.Username
	if p.Kind == PrincipalUser {
		cur.Scopes = ceiling
	} else {
		cur.Scopes = optoken.IntersectScopes(scopes, ceiling)
	}
	return &cur, true
}

// liveToken loads p's token row and reports whether it is still
// usable, with its owner and (PATs) stored scopes.
func (v *TokenVerifier) liveToken(ctx context.Context, p *Principal) (userID string, scopes []string, ok bool) {
	now := v.clock()
	if p.Kind == PrincipalUser {
		s, err := v.db.AuthTokens().GetSession(ctx, p.TokenID)
		if err != nil || s.Revoked || !s.ExpiresAt.After(now) || !s.IdleExpiresAt.After(now) {
			return "", nil, false
		}
		return s.UserID, nil, true
	}
	t, err := v.db.AuthTokens().GetPAT(ctx, p.TokenID)
	if err != nil || t.Revoked || !t.ExpiresAt.After(now) {
		return "", nil, false
	}
	return t.UserID, t.Scopes, true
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
