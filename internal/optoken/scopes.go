package optoken

import (
	"slices"
	"strings"

	"github.com/WangYihang/Platypus/internal/user"
)

// Kind classifies an opaque token by its issuance purpose. The wire
// format is identical across kinds — only the prefix differs — so this
// is the value that storage, verifier, and audit code branch on.
type Kind string

const (
	KindUserSession     Kind = "user_session"
	KindPAT             Kind = "pat"
	KindEnrollmentToken Kind = "enrollment"
	KindInstall         Kind = "install"
)

// The prefixes make a leaked token visible to people and to secret scanners,
// as GitHub's `ghp_` does. The underscore is part of the prefix, so that it
// cannot occur inside an id. EnrollmentTokenPrefix keeps its old "plt_", which
// is in deployed configuration files.
const (
	UserSessionPrefix     = "pst_"
	PATPrefix             = "pat_"
	EnrollmentTokenPrefix = "plt_"
	InstallPrefix         = "dl_"
	// AccountLinkPrefix is that of the secret in an invitation or a link for a
	// new password. It signs nobody in, so it is no Kind.
	AccountLinkPrefix = "pli_"
	// DisplayPrefix is that of the secret of a display on a wall. It is no Kind
	// either: only the route of displays takes it.
	DisplayPrefix = "pdl_"
	// TerminalsPrefix is that of a sign-in of a command line for the terminals
	// of its user (docs/design/terminal-cli.md). It is no Kind, so whoever asks
	// DetectKind refuses it: only the routes that say so take it.
	TerminalsPrefix = "ptm_"
)

// ForTerminals says whether id is that of a sign-in for terminals only.
func ForTerminals(id string) bool { return strings.HasPrefix(id, TerminalsPrefix) }

// kindByPrefix is the single source of truth for prefix↔kind mapping.
// Adding a new kind = one entry here + one Kind constant + one prefix
// constant; nothing else in this package needs touching.
var kindByPrefix = map[string]Kind{
	UserSessionPrefix:     KindUserSession,
	PATPrefix:             KindPAT,
	EnrollmentTokenPrefix: KindEnrollmentToken,
	InstallPrefix:         KindInstall,
}

// KindForPrefix resolves an exact prefix string (including the trailing
// underscore) to its Kind. Returns ("", false) for unknown prefixes.
func KindForPrefix(prefix string) (Kind, bool) {
	k, ok := kindByPrefix[prefix]
	return k, ok
}

// DetectKind inspects a raw token string and returns the matching kind
// plus its prefix. Used by verifiers to dispatch to the right code path
// before any storage lookup. Returns ok=false for empty strings, JWTs,
// or any token whose prefix isn't registered — caller should treat
// those as 401 unrecognized.
func DetectKind(raw string) (kind Kind, prefix string, ok bool) {
	for p, k := range kindByPrefix {
		if strings.HasPrefix(raw, p) {
			return k, p, true
		}
	}
	return "", "", false
}

// Scope strings follow "<resource>:<verb>". Lowercase, no spaces — the
// storage column is space-delimited, so a scope containing whitespace
// would silently corrupt the row.
const (
	ScopeHostsRead    = "hosts:read"
	ScopeHostsExec    = "hosts:exec"
	ScopeFilesRead    = "files:read"
	ScopeFilesWrite   = "files:write"
	ScopeRPCInvoke    = "rpc:invoke"
	ScopeProjectsRead = "projects:read"
	ScopeActivityRead = "activity:read"
)

// allScopes is the canonical full set, ordered to match the role
// hierarchy: read scopes first, then write/exec (operator).
// AllScopes returns a defensive copy so callers can't mutate it.
var allScopes = []string{
	ScopeHostsRead,
	ScopeFilesRead,
	ScopeProjectsRead,
	ScopeActivityRead,
	ScopeHostsExec,
	ScopeFilesWrite,
	ScopeRPCInvoke,
}

// AllScopes returns every scope known to the server. Useful for the
// "ScopesFromRole(admin)" implementation and for any future
// scoped-token surface.
func AllScopes() []string {
	out := make([]string, len(allScopes))
	copy(out, allScopes)
	return out
}

// readScopes are the strict-read subset granted to viewers and any
// stricter principal that needs only to observe state.
var readScopes = []string{
	ScopeHostsRead,
	ScopeProjectsRead,
	ScopeActivityRead,
}

// ScopesFromRole returns the scope set a human user implicitly holds
// based on their builtin global role. Unknown / empty roles return
// nil. Authorization does not use it: a session's scopes never bind,
// and what anyone may do is internal/authz's decision.
func ScopesFromRole(r user.Role) []string {
	switch r {
	case user.RoleAdmin, user.RoleOperator:
		return AllScopes()
	case user.RoleViewer:
		out := make([]string, len(readScopes))
		copy(out, readScopes)
		return out
	default:
		return nil
	}
}

// HasScope reports whether granted contains want. Case-sensitive — the
// canonical form is lowercase and we never want a typo'd "Hosts:Read"
// to silently accept an "hosts:read" check.
func HasScope(granted []string, want string) bool {
	if want == "" {
		return false
	}
	return slices.Contains(granted, want)
}

// IntersectScopes returns a new slice with the scopes in both, in a's order. A
// token never has more than its owner's role has now.
func IntersectScopes(a, b []string) []string {
	if len(a) == 0 || len(b) == 0 {
		return nil
	}
	bset := make(map[string]struct{}, len(b))
	for _, s := range b {
		bset[s] = struct{}{}
	}
	out := make([]string, 0, len(a))
	for _, s := range a {
		if _, ok := bset[s]; ok {
			out = append(out, s)
		}
	}
	return out
}

// ParseList splits a stored scope string into individual scopes,
// tolerant of any whitespace (space, tab, newline) and collapsing
// runs. Returns nil for an empty / whitespace-only input so callers
// can range over the result without a length check.
func ParseList(s string) []string {
	fields := strings.Fields(s)
	if len(fields) == 0 {
		return nil
	}
	return fields
}

// FormatList joins scopes with single spaces — the on-disk
// representation. Empty input yields the empty string so storage rows
// stay clean.
func FormatList(scopes []string) string {
	return strings.Join(scopes, " ")
}
