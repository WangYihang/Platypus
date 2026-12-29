package authn

import (
	"context"
	"errors"
	"time"

	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/optoken"
	"github.com/WangYihang/Platypus/internal/signin"
	"github.com/WangYihang/Platypus/internal/storage"
)

// TokenVerifier returns the Principal of a raw token, from the cache or the
// database.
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
	// require says whom the server requires a second factor of; nil for
	// nobody.
	require func(context.Context) (string, error)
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

// WrongAddress is the reason for a valid token that may not be used from the
// address of the client.
const WrongAddress = "wrong_address"

// Verify returns the principal of a raw token, and a reason for the logs:
// "success", "unrecognized" (no known prefix), "malformed", or one of
// storage.AuthTokens.Verify. The principal is nil for any other reason than
// "success"; do not tell the caller which it was, except for WrongAddress.
// client is the address the request came from.
func (v *TokenVerifier) Verify(ctx context.Context, raw, client string) (*Principal, string, error) {
	kind, prefix, ok := optoken.DetectKind(raw)
	if !ok {
		return nil, "unrecognized", nil
	}
	return v.verify(ctx, raw, kind, prefix, client)
}

// VerifyForTerminals is Verify where a sign-in for terminals is good too. That
// is a session in all but what it opens.
func (v *TokenVerifier) VerifyForTerminals(ctx context.Context, raw, client string) (*Principal, string, error) {
	if optoken.ForTerminals(raw) {
		return v.verify(ctx, raw, optoken.KindUserSession, optoken.TerminalsPrefix, client)
	}
	return v.Verify(ctx, raw, client)
}

func (v *TokenVerifier) verify(ctx context.Context, raw string, kind optoken.Kind, prefix, client string) (*Principal, string, error) {
	id, secret, err := optoken.Parse(raw, prefix)
	if err != nil {
		return nil, "malformed", nil
	}
	now := v.clock()

	// A cache hit short-circuits the DB.
	if p, old := v.cached(id, secret, kind, now); p != nil {
		if !optoken.AllowsFrom(p.Addresses, client) {
			v.NoteWrongAddress(ctx, id, p.UserID, client)
			return nil, WrongAddress, nil
		}
		if v.cache.FirstFrom(id, client+" "+p.Secret) {
			go v.touch(ctx, p, old, client, nil, now)
		}
		return p, "success", nil
	}

	gen := v.cache.Generation()
	verified, reason, err := v.db.AuthTokens().Verify(ctx, id, secret, kind, now)
	if err != nil {
		return nil, "", err
	}
	if reason != "success" {
		return nil, reason, nil
	}

	// Before anything notes a use of the token: this is none.
	if !optoken.AllowsFrom(verified.Addresses, client) {
		v.NoteWrongAddress(ctx, id, verified.UserID, client)
		return nil, WrongAddress, nil
	}

	// Sessions and PATs act with their owner's live role.
	if kind == optoken.KindUserSession || kind == optoken.KindPAT {
		if !v.refreshOwner(ctx, verified, kind) {
			return nil, "revoked", nil
		}
	}

	v.cache.PutSince(gen, id, verified)
	secretID, old, _ := verified.Match(secret, now)
	p := principalWith(verified, secretID)
	v.cache.FirstFrom(id, client+" "+p.Secret)

	// last_used_* update runs detached so it never blocks the
	// request hot path. Sessions also need their idle window
	// pushed forward — that's the sliding-window mechanism. Other token kinds
	// pass nil so idle_expires_at stays NULL on their rows.
	var newIdle *time.Time
	if kind == optoken.KindUserSession {
		bumped := now.Add(SessionIdleWindow)
		newIdle = &bumped
	}
	go v.touch(ctx, p, old, client, newIdle, now)

	return p, "success", nil
}

// touch notes a use of the token, with its old secret or the current one. A
// missed one is a stale last_used, not a security issue, so an error is
// ignored.
func (v *TokenVerifier) touch(ctx context.Context, p *Principal, old bool, client string, idle *time.Time, at time.Time) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer cancel()
	_ = v.db.AuthTokens().TouchLastUsed(ctx, p.TokenID, client, "", idle, at)
	if old {
		_ = v.db.AuthTokens().TouchOldSecret(ctx, p.TokenID, p.Secret, at)
	}
}

// NoteWrongAddress puts into the activity log that somebody who has the token
// tried it from where it may not be used: it may be stolen. Its tries from one
// address share a row for an hour.
func (v *TokenVerifier) NoteWrongAddress(ctx context.Context, id, userID, client string) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer cancel()
	_, err := v.db.Activities().RecordWithin(ctx, &storage.Activity{
		At: v.clock().UTC(), ActorType: storage.ActorTypeAPIToken, ActorUser: userID, ActorTokenID: id, ActorIP: client,
		Category: storage.CategoryAuth, Action: storage.ActionWrongAddress, TargetType: "pat", TargetID: id,
		Outcome: storage.OutcomeDenied, Error: "the token may not be used from this address",
	}, time.Hour)
	if err != nil {
		log.L.Warn("token.wrong_address_not_recorded", "error", err.Error())
	}
}

// cached returns the principal of a cached token if the secret, the kind and
// the deadlines still hold. Otherwise it drops the entry, and the database
// gives the reason. The secret is compared too, so that a token id from a log
// is of no use. old says that it was the old secret of the token.
func (v *TokenVerifier) cached(id string, secret []byte, kind optoken.Kind, now time.Time) (p *Principal, old bool) {
	c, hit := v.cache.Get(id)
	if !hit {
		return nil, false
	}
	secretID, old, ok := c.Match(secret, now)
	if ok && c.Kind == kind &&
		c.ExpiresAt.After(now) && (c.IdleExpiresAt.IsZero() || c.IdleExpiresAt.After(now)) {
		return principalWith(c, secretID), old
	}
	v.cache.Invalidate(id)
	return nil, false
}

// principalWith is the principal of a token that came with this secret; that
// of a session is not noted, as it has only one.
func principalWith(v *optoken.Verified, secretID string) *Principal {
	p := PrincipalFromVerified(v)
	if p.Kind == PrincipalPATKind {
		p.Secret = secretID
	}
	return p
}

// refreshOwner gives a session or PAT its owner's live username and role, and
// a session the role's permissions as its scopes. A PAT keeps its stored
// scopes: authz intersects them on every call with the owner's live role. It
// reports false, treated as revoked, when the owner or the role is gone.
func (v *TokenVerifier) refreshOwner(ctx context.Context, verified *optoken.Verified, kind optoken.Kind) bool {
	u, err := v.db.Users().GetByID(ctx, verified.UserID)
	if err != nil || signin.Access(ctx, v.db, u.ID) != nil {
		return false
	}
	ceiling, err := v.rolePermissions(ctx, string(u.Role))
	if err != nil {
		return false
	}
	verified.Role, verified.Username = u.Role, u.Username
	if kind == optoken.KindUserSession {
		verified.Scopes = ceiling
		if verified.MustSetUp, err = v.mustSetUp(ctx, u, verified.TokenID, ceiling); err != nil {
			return false
		}
	}
	return true
}

// Revocation and the verification cache
//
// Verify caches a success for the cache TTL, so every write that revokes a
// token or changes what it grants must also clear the cache, after the commit
// and before the response:
//
//	Invalidate(tokenID)   a session or PAT ends, also the other
//	                      sessions when a password changes
//	InvalidateUser(id)    password reset, role change, deleted user
//	InvalidateRole(slug)  the permissions of a role
//	InvalidateAllLocal()  whom the server requires a second factor of; each
//	                      replica hears of the setting itself
//
// Each one also tells the listeners of OnInvalidate and OnInvalidateUser: the
// /notify hub and the ticket store hold state by token or user too. Gates of a
// project read project_members on every request and cache nothing.
//
// With several replicas the cluster bus publishes these events, and the others
// apply them with the *Local forms, which do not notify, so nothing is
// published twice. A bus that reconnects may have missed events and calls
// InvalidateAllLocal.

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

// Refresh reads the token and the user of a known principal again, without the
// secret, and returns it with the current role and scopes. ok is false once
// the token or the user is gone, and also when the lookup fails; Recheck tells
// the two apart. It does not extend an idle session.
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
	userID, pat, err := v.liveToken(ctx, p)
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
	if err := signin.Access(ctx, v.db, u.ID); err != nil {
		return nil, signedOut(err)
	}
	ceiling, err := v.rolePermissions(ctx, string(u.Role))
	if err != nil {
		return nil, signedOut(err)
	}
	cur := *p
	cur.Role, cur.Username = u.Role, u.Username
	if pat == nil {
		cur.Scopes = ceiling
		if cur.MustSetUp, err = v.mustSetUp(ctx, u, p.TokenID, ceiling); err != nil {
			return nil, err
		}
	} else {
		cur.Scopes, cur.Projects, cur.Addresses = pat.Scopes, pat.Projects, pat.Addresses
	}
	return &cur, nil
}

// KeepSignedIn has an open terminal or desktop count as a use of the session p
// came with. The hard end of the session stays.
func (v *TokenVerifier) KeepSignedIn(ctx context.Context, p *Principal) error {
	if p.Kind != PrincipalUser {
		return nil // only a session has an idle end
	}
	now := v.clock()
	return v.db.AuthTokens().KeepSignedIn(ctx, p.TokenID, now.Add(SessionIdleWindow), now)
}

// signedOut is err, or ErrSignedOut when it says that a row is gone or that the
// user has no access.
func signedOut(err error) error {
	if _, no := errors.AsType[*signin.Refused](err); no || errors.Is(err, storage.ErrNotFound) {
		return ErrSignedOut
	}
	return err
}

// liveToken loads p's token row, ErrSignedOut when it is not usable any
// more: its owner and, unless it is a session, the token.
func (v *TokenVerifier) liveToken(ctx context.Context, p *Principal) (userID string, pat *storage.PAT, err error) {
	now := v.clock()
	if p.Kind == PrincipalUser {
		s, err := v.db.AuthTokens().GetSession(ctx, p.TokenID)
		if err != nil {
			return "", nil, err
		}
		if s.Revoked || !s.ExpiresAt.After(now) || !s.IdleExpiresAt.After(now) {
			return "", nil, ErrSignedOut
		}
		return s.UserID, nil, nil
	}
	t, err := v.db.AuthTokens().GetPAT(ctx, p.TokenID)
	if err != nil {
		return "", nil, err
	}
	if t.Revoked || !t.ExpiresAt.After(now) || !t.SecretWorks(p.Secret, now) {
		return "", nil, ErrSignedOut
	}
	return t.UserID, t, nil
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
