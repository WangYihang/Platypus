package authz

import (
	"slices"

	"github.com/WangYihang/Platypus/internal/optoken"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
)

// Agent is an agent the server authenticated: by the certificate it
// proved in the link handshake, or by the enrollment token it just
// redeemed (which assigned AgentID).
type Agent struct {
	AgentID   string
	ProjectID string
}

// Principal is an authenticated subject as authz sees it.
type Principal struct {
	UserID   string
	Username string
	// Role is the global role (users.role); for a token, its owner's.
	Role user.Role
	// TokenID is set when the request carried a personal access token.
	TokenID string
	// Token marks a personal access token (as opposed to a browser
	// session).
	Token bool
	// Secret is the secret of the token that it came with
	// (optoken.SecretID): what was opened with it ends with it.
	Secret string
	// Scopes are a token's scopes. A token's effective permissions in a project are its scopes
	// intersected with its owner's role there (for a server
	// permission, the owner's global role).
	Scopes []string
	// MustSetUp marks a browser session of somebody who must have a second
	// factor and has none: it may set one up and sign out, nothing else.
	MustSetUp bool
	// Asking says that p only asks what it might do, to show it: no answer
	// is noted as a use of a permission or a refusal.
	Asking bool
	// Limits are the projects a token works in. Without them it is
	// refused, so that nothing which makes a principal of a token can
	// forget its limit. Set with SetToken.
	Limits *storage.TokenProjects
	// Grant, when set, stands in for a user: the principal is a
	// verified capability for one resource (a signed preview URL) and
	// may do exactly what the grant names, nothing else.
	Grant *Grant
	// Agent, when set, is an agent, not a user: it may perform the
	// agent actions on its own project and host, nothing else.
	Agent *Agent
}

// SetToken makes p, whose user is set already, a personal access token:
// with its scopes and the projects it works in.
func (p *Principal) SetToken(id string, scopes []string, projects storage.TokenProjects) {
	p.Token, p.TokenID = true, id
	p.Scopes = slices.Clone(scopes)
	p.Limits = &projects
}

// ForTerminals says that p is a command line that somebody signed in for their
// terminals only: it may do nothing else.
func (p *Principal) ForTerminals() bool { return optoken.ForTerminals(p.TokenID) }

// Limited says that p is a token for chosen projects only.
func (p *Principal) Limited() bool { return p.Token && (p.Limits == nil || !p.Limits.All) }

// reaches says whether the limits of p, if it has any, leave it the project.
func (p *Principal) reaches(projectID string) bool {
	return !p.Limited() || p.Limits != nil && slices.Contains(p.Limits.IDs, projectID)
}

// lacks says that p is a token whose scopes do not name perm.
func (p *Principal) lacks(perm string) bool { return p.Token && !slices.Contains(p.Scopes, perm) }

// Grant is a capability the adapter verified (e.g. the signature of a
// preview URL). It allows Action on the host with agent AgentID in
// ProjectID and, when Path is set, only on that path.
type Grant struct {
	Action    Action
	ProjectID string
	AgentID   string
	Path      string
	// MadeBy is the user who made the URL. Only the activity log uses it:
	// whoever has the URL may use it.
	MadeBy string
	// As is as whom the file is read: as when the URL was made.
	As HostUser
}

// authenticated reports whether p is a verified subject: a user or a
// grant.
func (p *Principal) authenticated() bool {
	return p != nil && (p.UserID != "" || p.Grant != nil || p.Agent != nil)
}

// IsGlobalAdmin reports whether the principal bypasses project
// membership.
func (p *Principal) IsGlobalAdmin() bool {
	return p != nil && p.Role == user.RoleAdmin
}
