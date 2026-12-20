package authn

import (
	"github.com/WangYihang/Platypus/internal/optoken"
	"github.com/WangYihang/Platypus/internal/user"
)

// PrincipalKind tags the credential the request was authenticated with.
// User-kind principals are humans (browser session today). PrincipalPATKind
// is the scoped-opaque-token shape for any non-session bearer — today
// it covers user-issued personal access tokens; the constant is shared
// so future scoped-token kinds can flow through the same code path
// without each adding their own enum value.
type PrincipalKind int

const (
	PrincipalUser PrincipalKind = iota
	PrincipalPATKind
)

// Principal is the authenticated subject of a request. RBAC and audit
// downstream of RequireAuth read it from the gin context — they don't
// care which credential was presented, only what the principal is
// allowed to do.
type Principal struct {
	Kind     PrincipalKind
	UserID   string    // users.id of the human (or, for scoped tokens, the issuer)
	Username string    // populated for human sessions; empty for non-session kinds
	Role     user.Role // for scoped tokens, the issuer-imposed role cap
	Scopes   []string  // human: derived from role; tokens: as stored on the row
	// ScopesEnforced marks a token whose scopes bind on every surface;
	// a token issued before #441 has them bind over MCP only. Tokens
	// with no Scopes recorded keep their owner's access.
	ScopesEnforced bool
	// ProjectID is empty for human users (their project access is
	// computed via project_members) and for any future global
	// scoped-token. A non-empty value would mean the token is
	// hard-bound to that project — it cannot reach any other.
	ProjectID string
	// TokenID is the opaque token id; empty for humans authenticated
	// with no opaque carrier. Audit code stamps activities.actor_token_id
	// from this.
	TokenID string
}

// IsGlobalAdmin reports whether this principal is allowed to bypass
// project membership checks. Today only humans hold global admin —
// scoped opaque tokens that bind to a project will reintroduce a
// project-binding caveat here when they land.
func (p *Principal) IsGlobalAdmin() bool {
	if p == nil || p.Role != user.RoleAdmin {
		return false
	}
	return true
}

// PrincipalFromVerified builds a Principal from a successful optoken
// Verify result. user_session rows produce a PrincipalUser; any other
// kind (today: PAT) maps to PrincipalPATKind so the scope-checking
// path in RBAC fires.
func PrincipalFromVerified(v *optoken.Verified) *Principal {
	p := &Principal{
		UserID:         v.UserID,
		Username:       v.Username,
		Role:           v.Role,
		Scopes:         append([]string(nil), v.Scopes...),
		ProjectID:      v.ProjectID,
		TokenID:        v.TokenID,
		ScopesEnforced: v.ScopesEnforced,
	}
	switch v.Kind {
	case optoken.KindUserSession:
		p.Kind = PrincipalUser
	default:
		p.Kind = PrincipalPATKind
	}
	return p
}
