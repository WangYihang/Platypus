// Package authz answers one question for every transport: may this principal
// do this action on this resource? internal/authn checks the credential
// before, and internal/operations declares the Action of each operation and
// finds its Resource.
//
// An Action is a permission slug such as hosts:read. A global admin passes
// every check of a project; anybody else needs a role in the project that has
// the permission. A personal access token is also limited to its own scopes.
package authz

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
)

// Action is a named permission, matching a row of the permissions
// table. Every operation declares one.
type Action string

// The actions the operation layer uses today. Their strings are the
// permission slugs seeded by migration 000019.
const (
	// Authenticated needs nothing beyond a verified principal. Used by
	// operations whose result is already filtered to what the caller
	// may see (e.g. listing one's own projects).
	Authenticated Action = "authenticated"
	ProjectsRead  Action = "projects:read"
	HostsRead     Action = "hosts:read"
	HostsExec     Action = "hosts:exec"
	FilesRead     Action = "files:read"
	FilesWrite    Action = "files:write"
	FilesDelete   Action = "files:delete"

	// Host inventory, seeded by migration 000052. Reading the
	// inventory at all shows variable names and masked values; the
	// unredacted values and the command history are separate
	// permissions because they routinely hold credentials.
	InventoryRead    Action = "inventory:read"
	InventorySecrets Action = "inventory:secrets"
	InventoryHistory Action = "inventory:history"
	InventoryRefresh Action = "inventory:refresh"
	InventoryPolicy  Action = "inventory:policy"
	// InventoryAccept accepts changes of watched files and marks
	// problems as expected, seeded by migration 000108.
	InventoryAccept Action = "inventory:accept"
)

// Host lifecycle and agent RPC actions. HostsManage and
// HostsUpgrade are seeded by migration 000051.
const (
	// RPCInvoke covers the programmatic fan-out RPCs (bulk sysinfo,
	// bulk plugin calls).
	RPCInvoke Action = "rpc:invoke"
	// HostsManage approves, rejects, archives and restores hosts.
	HostsManage Action = "hosts:manage"
	// HostsUpgrade upgrades agents, one or a batch at a time.
	HostsUpgrade Action = "hosts:upgrade"
)

// Plugin and host security actions, seeded by migration
// 000056.
const (
	// PluginsRead lists the plugins installed on a host, how they were
	// installed, and their compatibility.
	PluginsRead Action = "plugins:read"
	// PluginsManage installs, upgrades, removes, enables and disables
	// plugins on hosts, and refreshes the server's marketplace index.
	PluginsManage Action = "plugins:manage"
	// HostsScan runs security scans and config audits on hosts. Their
	// stored results are read with HostsRead.
	HostsScan Action = "hosts:scan"
)

// Activity log and host log actions. ActivityRead and
// ActivityExport are seeded by migration 000019, HostsLogs by 000058.
const (
	// ActivityRead lists and searches a project's activity log.
	ActivityRead Action = "activity:read"
	// ActivityExport downloads a project's activity log as JSONL or
	// CSV.
	ActivityExport Action = "activity:export"
	// HostsLogs reads the agent and plugin log lines a host forwards.
	HostsLogs Action = "hosts:logs"
)

// Host annotation actions, seeded by migration 000063. Reading
// a host's notes and tags uses HostsRead; editing them needs
// HostsAnnotate, a permission below host lifecycle (HostsManage) so an
// operator can label hosts without approving or archiving them.
const (
	// HostsAnnotate edits a host's notes and tags.
	HostsAnnotate Action = "hosts:annotate"
)

// Project, user and role administration actions.
// ProjectsSecrets is seeded by migration 000059, the others by 000019.
const (
	// ProjectsCreate creates projects: a server permission (the
	// principal's global role must hold it).
	ProjectsCreate Action = "projects:create"
	// ProjectsDelete deletes projects: a server permission.
	ProjectsDelete Action = "projects:delete"
	// ProjectsSettings edits a project's settings and its members.
	ProjectsSettings Action = "projects:settings"
	// ProjectsSecrets lists, creates and revokes a project's secrets.
	ProjectsSecrets Action = "projects:secrets"
	// AdminUsers manages user accounts: a server permission.
	AdminUsers Action = "admin:users"
	// AdminRoles manages roles: a server permission.
	AdminRoles Action = "admin:roles"
	// AdminSettings edits server-wide settings: a server permission.
	AdminSettings Action = "admin:settings"
)

// Terminal recording actions, seeded by migration
// 000060. Opening a terminal and dispatching a command to a project's
// sessions are HostsExec; listing sessions is HostsRead.
const (
	// RecordingsRead lists a project's recordings, reads their metadata
	// and shows and downloads what was on the screen.
	RecordingsRead Action = "recordings:read"
	// RecordingsReadInput, beside RecordingsRead, also reads what was typed.
	// Seeded by migration 000126.
	RecordingsReadInput Action = "recordings:read-input"
	// RecordingsManage renames and deletes recordings.
	RecordingsManage Action = "recordings:manage"
)

// Alert actions, seeded by migration 000073. Reading alerts and
// rules needs HostsRead and the permission to read what they are about.
const (
	// AlertsAck acknowledges alerts.
	AlertsAck Action = "alerts:ack"
	// AlertsManage changes alert rules.
	AlertsManage Action = "alerts:manage"

	// TunnelsOpen forwards ports through a host.
	TunnelsOpen Action = "tunnels:open"
	// DesktopsOpen shows a host's desktop, with mouse and keyboard.
	DesktopsOpen Action = "desktops:open"
)

// Account, enrollment and agent actions. HostsEnroll
// and ProjectsPKI are seeded by migration 000061.
const (
	// Public needs no principal at all: the request carries its own
	// credential (a password, the bootstrap secret, an enrollment
	// token) or asks for nothing secret. It is still an explicit
	// action, declared by the operation, never a default.
	Public Action = "public"
	// ChangeAccount changes the caller's own account: the password, the
	// sessions, the personal access tokens. It needs no permission, but a
	// browser session: whoever finds a token must not be able to make
	// another one, or to lock its owner out.
	ChangeAccount Action = "account:change"
	// BackUpServer makes, downloads and deletes backups of the whole server.
	// The backup has every password hash and key, so it takes a browser session
	// of a full administrator, and no role or token can be given it.
	BackUpServer Action = "server:backup"
	// ManageSecondFactor reads and changes the caller's own second factor.
	// It takes a browser session, as ChangeAccount does. It and SignOut are
	// all that a principal with MustSetUp may do.
	ManageSecondFactor Action = "account:second_factor"
	// SignOut ends the session or token that the call came with.
	SignOut Action = "account:sign_out"
	// HostsEnroll issues, lists and revokes a project's enrollment
	// tokens and install links, and manages its enrollment presets.
	HostsEnroll Action = "hosts:enroll"
	// ProjectsPKI reads and initialises a project's CA, lists and
	// revokes the certificates it issued and publishes its CRL.
	ProjectsPKI Action = "projects:pki"
	// AgentEnroll is an agent redeeming its enrollment token for a
	// certificate, AgentLink an agent opening its link. Only agent
	// principals perform them, and only for their own project and
	// host; no user ever does.
	AgentEnroll Action = "agent:enroll"
	AgentLink   Action = "agent:link"
)

// serverAction reports whether action is a server permission: the
// global role must hold it, whatever the project.
func serverAction(action Action) bool { return slices.Contains(serverActions, action) }

// agentAction reports whether action is one only agents perform.
func agentAction(action Action) bool { return action == AgentEnroll || action == AgentLink }

// Agent is an agent the server authenticated: by the certificate it
// proved in the link handshake, or by the enrollment token it just
// redeemed (which assigned AgentID).
type Agent struct {
	AgentID   string
	ProjectID string
}

// ScopeMode says where a personal access token's scopes bind.
type ScopeMode int

// Scope modes.
const (
	// ScopesEverywhere: the scopes bind on every surface (tokens
	// issued since scopes are enforced on REST, #441).
	ScopesEverywhere ScopeMode = iota
	// ScopesMCPOnly: a token issued before that. Its scopes bind over
	// MCP, as they always did; over REST it keeps its owner's access,
	// as it always had.
	ScopesMCPOnly
	// ScopesNone: a token with no scopes recorded keeps its owner's
	// access everywhere.
	ScopesNone
)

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
	// Scopes are a token's scopes and ScopeMode where they bind. A
	// token's effective permissions in a project are its scopes
	// intersected with its owner's role there (for a server
	// permission, the owner's global role).
	Scopes    []string
	ScopeMode ScopeMode
	// MustSetUp marks a browser session of somebody who must have a second
	// factor and has none: it may set one up and sign out, nothing else.
	MustSetUp bool
	// EnforceScopes limits the principal to Scopes for this call. Set
	// with BindScopes from the token's ScopeMode and the surface the
	// call came through; never set it by hand.
	EnforceScopes bool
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
// with its scopes and where they bind, and the projects it works in.
func (p *Principal) SetToken(id string, scopes []string, enforced bool, projects storage.TokenProjects) {
	p.Token, p.TokenID = true, id
	p.Scopes, p.ScopeMode = slices.Clone(scopes), TokenScopeMode(scopes, enforced)
	p.Limits = &projects
}

// Limited says that p is a token for chosen projects only.
func (p *Principal) Limited() bool { return p.Token && (p.Limits == nil || !p.Limits.All) }

// reaches says whether the limits of p, if it has any, leave it the project.
func (p *Principal) reaches(projectID string) bool {
	return !p.Limited() || p.Limits != nil && slices.Contains(p.Limits.IDs, projectID)
}

// TokenScopeMode says where the scopes of a personal access token bind.
// Tokens issued since scopes bind on REST too are enforced;
// older ones keep the behaviour they were issued with: scopes on MCP
// only, the owner's access on REST. A token with no scopes recorded
// keeps its owner's access everywhere.
func TokenScopeMode(scopes []string, enforced bool) ScopeMode {
	switch {
	case len(scopes) == 0:
		return ScopesNone
	case !enforced:
		return ScopesMCPOnly
	}
	return ScopesEverywhere
}

// BindScopes sets EnforceScopes for a call through REST (viaREST) or
// another surface (MCP): a token's scopes bind unless its ScopeMode
// exempts the surface. Not a token: nothing to bind.
func (p *Principal) BindScopes(viaREST bool) {
	switch {
	case !p.Token, p.ScopeMode == ScopesNone:
		p.EnforceScopes = false
	case p.ScopeMode == ScopesMCPOnly:
		p.EnforceScopes = !viaREST
	default:
		p.EnforceScopes = true
	}
}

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

// Host is a host named by a resource: its id and the project it
// belongs to.
type Host struct {
	ID        string
	ProjectID string
	AgentID   string
}

// Owned is a project-owned object named by a resource (a transfer, a
// recording, a job): its kind, for the denial message, its id and the
// project it belongs to.
type Owned struct {
	Kind      string
	ID        string
	ProjectID string
	// HostIDs are the hosts it is about, or NoHost says that it is about none.
	// Somebody with a limit to chosen hosts must reach every one; without
	// either there is no such object for them.
	HostIDs []string
	NoHost  bool
}

// Resource is what an action applies to. An empty ProjectID means a
// global resource: only Authenticated is allowed on it, unless Global
// is set.
type Resource struct {
	ProjectID string
	// Hosts must all belong to ProjectID.
	Hosts []Host
	// Owned objects must all belong to ProjectID; one that does not
	// is "not found", so ids in other projects do not leak.
	Owned []Owned
	// Global marks a server-wide resource spanning every project
	// (e.g. the admin transfer list): it needs a global role holding
	// every permission of the builtin admin role.
	Global bool
	// Server marks a server permission (user and role management,
	// creating and deleting projects): the principal's global role
	// must hold the action itself. ProjectID, when set, only names the
	// project the call is about (a deletion), it is not checked.
	Server bool
	// Grants are the permissions that the action gives to someone or acts
	// over. The principal must hold each of them itself, so that nobody gives
	// or takes over more than they have: in the global role for a Server
	// resource, else in the project role.
	Grants Given
	// GrantEnds are when what the action gives and acts over in the project
	// ends, zero for never. Nobody whose own access ends gives or changes
	// what lasts longer.
	GrantEnds []time.Time
	// ProjectGrants are permissions a Server action acts over in single
	// projects, by project id (the project roles of a user it changes).
	// The principal must hold them in its role there, and reach as many hosts.
	ProjectGrants map[string]ProjectGrant
	// OverGlobalAdmin marks a Server action that makes or changes a
	// global admin. As one passes every project check, only a global
	// admin may do it.
	OverGlobalAdmin bool
	// Account is the user whose account a Server action changes. A token
	// may not change its owner's this way either (ChangeAccount).
	Account string
	// Session marks what a token may not do, whatever its scopes: whoever finds
	// one could else take away second factors, or make a link that outlives it.
	Session bool
	// Path is the file path the action reads, checked against a
	// grant bound to one path.
	Path string
	// NameHosts makes a host-ownership denial name the agent and the
	// project ("agent X not in project P"), as the bulk routes always
	// have, instead of the bare "agent not in project".
	NameHosts bool
	// NameAgent makes it name the agent only ("agent X not in
	// project"), as the resumable-job routes always have.
	NameAgent bool
	// Personal objects (a browser session, a personal access token)
	// must belong to the principal; one that does not is "not found",
	// so other users' ids do not leak.
	Personal []Personal
}

// ProjectGrant is what a Server action acts over in one project, and when that
// ends: zero for never.
type ProjectGrant struct {
	Given
	EndsAt time.Time
	// Hosts is the limit to chosen hosts that whoever has it keeps, nil for none.
	Hosts storage.HostLimit
}

// Personal is an object one user owns: its kind, for the denial
// message, its id and its owner.
type Personal struct {
	Kind   string
	ID     string
	UserID string
}

// Errors returned by Authorize. Callers map them with errors.Is.
var (
	ErrUnauthenticated = errors.New("unauthenticated")
	ErrForbidden       = errors.New("forbidden")
	ErrNotFound        = errors.New("not found")
	// ErrSessionRequired is the ErrForbidden of a token for what takes a
	// browser session.
	ErrSessionRequired = fmt.Errorf("%w: needs a browser session", ErrForbidden)
	// ErrMustSetUp is an ErrForbidden for a principal with MustSetUp.
	ErrMustSetUp = fmt.Errorf("%w: a second factor is required", ErrForbidden)
)

func denyAccount() error {
	return deny(ErrSessionRequired, "an access token cannot change the account of its owner: sign in to do this")
}

// Denied is the error Authorize returns: one of the sentinel errors
// above plus a message for the client.
type Denied struct {
	Kind error
	Msg  string
	// Permission is the action the principal lacked, when the denial
	// is a missing permission (not an unknown resource), so adapters
	// can tell the client what it would need.
	Permission Action
}

func (d *Denied) Error() string { return d.Msg }
func (d *Denied) Unwrap() error { return d.Kind }

func deny(kind error, format string, args ...any) error {
	return &Denied{Kind: kind, Msg: fmt.Sprintf(format, args...)}
}

// Authorizer takes the decisions. It reads roles and memberships from
// storage on each call; the queries are single-row index lookups.
type Authorizer struct {
	db *storage.DB
	// roles is where the decisions read them: the database, or a write
	// transaction (StillMay).
	roles roleReader
}

// roleReader reads the roles that a decision needs.
type roleReader interface {
	Member(ctx context.Context, projectID, userID string) (*storage.Membership, error)
	MembershipsOf(ctx context.Context, userID string) ([]storage.Membership, error)
	HasPermission(ctx context.Context, roleSlug, permSlug string) (bool, error)
	PermissionAs(ctx context.Context, roleSlug, permSlug string) (ok bool, hostUser string, err error)
	HostUser(ctx context.Context, roleSlug string) (string, error)
	Reached(ctx context.Context, reach storage.HostReach, hostIDs ...string) (map[string]bool, error)
}

type dbRoles struct{ db *storage.DB }

func (r dbRoles) Member(ctx context.Context, projectID, userID string) (*storage.Membership, error) {
	return r.db.Projects().Member(ctx, projectID, userID)
}

func (r dbRoles) MembershipsOf(ctx context.Context, userID string) ([]storage.Membership, error) {
	return r.db.Projects().MembershipsOf(ctx, userID)
}

func (r dbRoles) HasPermission(ctx context.Context, roleSlug, permSlug string) (bool, error) {
	return r.db.Roles().HasPermission(ctx, roleSlug, permSlug)
}

func (r dbRoles) PermissionAs(ctx context.Context, roleSlug, permSlug string) (bool, string, error) {
	return r.db.Roles().PermissionAs(ctx, roleSlug, permSlug)
}

func (r dbRoles) Reached(ctx context.Context, reach storage.HostReach, hostIDs ...string) (map[string]bool, error) {
	return r.db.Hosts().Reached(ctx, reach, hostIDs...)
}

func (r dbRoles) HostUser(ctx context.Context, roleSlug string) (string, error) {
	return r.db.Roles().HostUser(ctx, roleSlug)
}

// New returns an Authorizer over db.
func New(db *storage.DB) *Authorizer { return &Authorizer{db: db, roles: dbRoles{db}} }

// StillMay decides again, inside a write transaction, what Authorize allowed
// before it: p has the role that the user has now. It refuses a resource with
// Global set, whose rule would read on another connection.
func (a *Authorizer) StillMay(ctx context.Context, w *storage.WriteReader, p Principal, action Action, res Resource) (Access, error) {
	if res.Global {
		return Access{}, deny(ErrForbidden, "%s is not for all projects at once", action)
	}
	role, err := w.UserRole(ctx, p.UserID)
	if errors.Is(err, storage.ErrNotFound) {
		return Access{}, deny(ErrUnauthenticated, "unauthenticated")
	}
	if err != nil {
		return Access{}, fmt.Errorf("user lookup: %w", err)
	}
	p.Role = role
	if res.ProjectID != "" && !res.Server && p.IsGlobalAdmin() {
		return whole(AsAgent()), nil // the write itself fails without the project
	}
	return (&Authorizer{db: a.db, roles: w}).decide(ctx, &p, action, res)
}

// Authorize decides whether p may perform action on res. A nil error
// is the only "yes"; everything else denies. With it comes the user of the
// hosts that p does this as, and which hosts p may know of.
//
// It also notes for a personal access token that it used the permission, or
// was refused for lack of it. To only look up what p may do, use Can.
func (a *Authorizer) Authorize(ctx context.Context, p *Principal, action Action, res Resource) (Access, error) {
	as, err := a.decide(ctx, p, action, res)
	if err == nil {
		a.noteUse(p, action, res)
	} else {
		a.noteRefusal(p, err)
	}
	return as, err
}

func noted(p *Principal) bool { return p != nil && p.Token && p.TokenID != "" && !p.Asking }

// noteUse notes that p used action, and the permissions it had to hold itself
// to give them to someone.
func (a *Authorizer) noteUse(p *Principal, action Action, res Resource) {
	if !noted(p) || !scoped(action) {
		return
	}
	perms := append([]string{string(action)}, res.Grants.Permissions...)
	for _, grants := range res.ProjectGrants {
		perms = append(perms, grants.Permissions...)
	}
	for _, perm := range perms {
		if knownPermissions[perm] {
			a.db.PermissionUses().Used(p.TokenID, perm)
		}
	}
}

// noteRefusal notes a denial that names the permission p lacks. Another
// reason, such as a project outside the limits, says nothing of permissions.
func (a *Authorizer) noteRefusal(p *Principal, err error) {
	if perm := string(PermissionOf(err)); knownPermissions[perm] && noted(p) {
		a.db.PermissionUses().Refused(p.TokenID, perm)
	}
}

// CheckScope is CheckScope, and notes a refusal as Authorize does.
func (a *Authorizer) CheckScope(p *Principal, action Action) error {
	err := CheckScope(p, action)
	a.noteRefusal(p, err)
	return err
}

func (a *Authorizer) decide(ctx context.Context, p *Principal, action Action, res Resource) (Access, error) {
	if action == Public {
		return whole(HostUser{}), nil
	}
	if !p.authenticated() {
		return Access{}, deny(ErrUnauthenticated, "unauthenticated")
	}
	if action == "" {
		return Access{}, deny(ErrForbidden, "no action declared")
	}
	if p.Grant != nil {
		return whole(p.Grant.As), grantAllows(p.Grant, action, res)
	}
	if p.Agent != nil {
		return whole(HostUser{}), agentAllows(p.Agent, action, res)
	}
	if err := CheckScope(p, action); err != nil {
		return Access{}, err
	}
	if err := ownsPersonal(p, res); err != nil {
		return Access{}, err
	}
	if ownAction(action) {
		return a.own(ctx, p)
	}
	if p.Token && res.Session && !res.Server {
		return Access{}, deny(ErrSessionRequired, "an access token cannot make a link that works without it: sign in to do this")
	}
	return a.userAllows(ctx, p, action, res)
}

// userAllows decides for a user whose token scopes cover action: by
// the resource's kind, server-wide or in a project.
func (a *Authorizer) userAllows(ctx context.Context, p *Principal, action Action, res Resource) (Access, error) {
	if p.Limited() && (res.Global || res.Server) {
		return Access{}, deny(ErrForbidden, "the token works in chosen projects only")
	}
	if res.Global || res.Server {
		return a.serverWideAllows(ctx, p, action, res)
	}
	if res.ProjectID == "" {
		return Access{}, deny(ErrForbidden, "%s needs a project", action)
	}
	as, err := a.projectAllows(ctx, p, action, res.ProjectID)
	if err != nil {
		return Access{}, err
	}
	if err := a.owns(ctx, as.Hosts, res); err != nil {
		return Access{}, err
	}
	if err := a.holdsGrants(ctx, p, res.ProjectID, res.Grants, res.GrantEnds); err != nil {
		return Access{}, err
	}
	return as, nil
}

// serverWideAllows decides by the role on the server.
func (a *Authorizer) serverWideAllows(ctx context.Context, p *Principal, action Action, res Resource) (Access, error) {
	var err error
	if res.Global {
		err = a.globalAllows(ctx, p)
	} else {
		err = a.serverResourceAllows(ctx, p, action, res)
	}
	if err != nil {
		return Access{}, err
	}
	if p.IsGlobalAdmin() {
		return whole(AsAgent()), nil
	}
	reach, err := a.Reach(ctx, p) // of a project that they are also in
	if err != nil || !onHost(string(action)) {
		return Access{As: AsAgent(), Hosts: reach}, err
	}
	name, err := a.roles.HostUser(ctx, string(p.Role))
	if err != nil {
		return Access{}, fmt.Errorf("role lookup: %w", err)
	}
	as, err := hostUserFor(action, name)
	return Access{As: as, Hosts: reach}, err
}

// serverResourceAllows is the rule of a resource with Server set.
func (a *Authorizer) serverResourceAllows(ctx context.Context, p *Principal, action Action, res Resource) error {
	if err := a.serverAllows(ctx, p, action); err != nil {
		return err
	}
	if p.Token && res.Account == p.UserID {
		return denyAccount()
	}
	if p.Token && res.Session {
		return denySecondFactor()
	}
	return a.holdsServerGrants(ctx, p, res)
}

// serverAllows is the rule of server permissions: a global admin passes,
// anyone else needs a global role with the action.
func (a *Authorizer) serverAllows(ctx context.Context, p *Principal, action Action) error {
	if p.IsGlobalAdmin() {
		return nil
	}
	ok, err := a.roleHolds(ctx, string(p.Role), action)
	if err != nil {
		return err
	}
	if !ok {
		return &Denied{Kind: ErrForbidden, Msg: "insufficient role", Permission: action}
	}
	return nil
}

func (a *Authorizer) roleHolds(ctx context.Context, role string, action Action) (bool, error) {
	if role == "" {
		return false, nil
	}
	ok, err := a.roles.HasPermission(ctx, role, string(action))
	if err != nil {
		return false, fmt.Errorf("role lookup: %w", err)
	}
	return ok, nil
}

// holdsServerGrants checks what a Server action hands out or acts over:
// Grants in p's global role, ProjectGrants in its role in each project.
func (a *Authorizer) holdsServerGrants(ctx context.Context, p *Principal, res Resource) error {
	if res.OverGlobalAdmin && !p.IsGlobalAdmin() {
		return deny(ErrForbidden, "cannot make or change a global admin: a role you do not hold")
	}
	if err := a.holdsGrants(ctx, p, "", res.Grants, nil); err != nil {
		return err
	}
	for _, pid := range slices.Sorted(maps.Keys(res.ProjectGrants)) {
		g := res.ProjectGrants[pid]
		if err := a.holdsGrants(ctx, p, pid, g.Given, []time.Time{g.EndsAt}); err != nil {
			return err
		}
		if err := a.reachesAsMuch(ctx, p, pid, g.Hosts); err != nil {
			return err
		}
	}
	return nil
}

// holdsGrants checks that p holds everything in given: in its global role
// when projectID is empty, else in its role in the project, and for a token
// in its scopes too. A global admin holds everything its token's scopes allow.
// An end that p's membership has must not be before any of ends.
func (a *Authorizer) holdsGrants(ctx context.Context, p *Principal, projectID string, given Given, ends []time.Time) error {
	if len(given.Permissions) == 0 && len(ends) == 0 { // a role without permissions has an end too
		return nil
	}
	for _, perm := range given.Permissions {
		if p.EnforceScopes && !slices.Contains(p.Scopes, perm) {
			return notHeld(perm)
		}
	}
	if p.IsGlobalAdmin() {
		return nil
	}
	role := string(p.Role)
	if projectID != "" {
		m, err := a.roles.Member(ctx, projectID, p.UserID)
		switch {
		case errors.Is(err, storage.ErrNotFound):
			role = ""
		case err != nil:
			return fmt.Errorf("project member lookup: %w", err)
		case slices.ContainsFunc(ends, func(end time.Time) bool { return outlasts(end, m.EndsAt) }):
			return deny(ErrForbidden, "your own access to this project ends before that: you cannot give or change what lasts longer")
		default:
			role = string(m.Role)
		}
	}
	return a.roleGives(ctx, role, given)
}

// roleGives checks that whoever has role may give given.
func (a *Authorizer) roleGives(ctx context.Context, role string, given Given) error {
	for _, perm := range given.Permissions {
		ok, err := a.roleHolds(ctx, role, Action(perm))
		if err != nil {
			return err
		}
		if !ok {
			return notHeld(perm)
		}
	}
	own, err := a.roles.HostUser(ctx, role)
	if err != nil {
		return fmt.Errorf("role lookup: %w", err)
	}
	return mayGiveHostUsers(own, given.HostUsers)
}

func notHeld(perm string) error {
	return &Denied{Kind: ErrForbidden, Msg: "cannot grant permission " + perm + " you do not hold", Permission: Action(perm)}
}

// outlasts reports whether end is later than own; zero is never.
func outlasts(end, own time.Time) bool {
	return !own.IsZero() && (end.IsZero() || end.After(own))
}

// owns requires that every host and object of the resource belongs to its
// project. An unknown host has no project and is refused like one of another
// project, so that agent ids do not leak: as forbidden, which is what the
// routes always answered. An object elsewhere is not found.
func owns(res Resource) error {
	for _, h := range res.Hosts {
		if h.ProjectID != res.ProjectID {
			return notInProject(res, h)
		}
	}
	for _, o := range res.Owned {
		if o.ProjectID != res.ProjectID {
			return deny(ErrNotFound, "%s not found", o.Kind)
		}
	}
	return nil
}

func notInProject(res Resource, h Host) error {
	switch {
	case res.NameHosts:
		return deny(ErrForbidden, "agent %s not in project %s", h.AgentID, res.ProjectID)
	case res.NameAgent:
		return deny(ErrForbidden, "agent %s not in project", h.AgentID)
	}
	return deny(ErrForbidden, "agent not in project")
}

// globalAdminRole is the builtin role whose permissions a global
// resource requires.
const globalAdminRole = "admin"

// globalAllows applies the rule for server-wide resources: the
// principal's global role holds every permission of the builtin admin
// role (the "permission superset" rule of RoleHasAllOf, so a custom
// role with admin's full set passes too).
func (a *Authorizer) globalAllows(ctx context.Context, p *Principal) error {
	ok, err := RoleHasAllOf(ctx, a.db, string(p.Role), globalAdminRole)
	if err != nil {
		return fmt.Errorf("role lookup: %w", err)
	}
	if !ok {
		return deny(ErrForbidden, "insufficient role")
	}
	return nil
}

// ownsPersonal applies the ownership rule of personal objects: each
// belongs to the principal. A missing one was refused by the lookup
// already; one of another user is not found as well.
func ownsPersonal(p *Principal, res Resource) error {
	for _, o := range res.Personal {
		if o.UserID != p.UserID {
			return deny(ErrNotFound, "%s not found", o.Kind)
		}
	}
	return nil
}

// agentAllows decides for an agent principal: only the agent actions,
// only on its own project, and only on its own host. A host of the
// agent's id in another project means the certificate names the wrong
// project.
func agentAllows(ag *Agent, action Action, res Resource) error {
	if !agentAction(action) {
		return deny(ErrForbidden, "agents may not %s", action)
	}
	if res.Global || res.Server || res.ProjectID != ag.ProjectID {
		return deny(ErrForbidden, "agent of project %s may not act on project %s", ag.ProjectID, res.ProjectID)
	}
	for _, h := range res.Hosts {
		if h.AgentID != ag.AgentID {
			return deny(ErrForbidden, "agent %s may not act on agent %s", ag.AgentID, h.AgentID)
		}
		if h.ProjectID != ag.ProjectID {
			return deny(ErrForbidden, "certificate project does not match the host's project")
		}
	}
	return nil
}

// grantAllows decides for a grant principal: only the granted action,
// only on the granted project, host and path, never on anything
// global.
func grantAllows(g *Grant, action Action, res Resource) error {
	if action != g.Action || res.Global || res.Server || res.ProjectID != g.ProjectID {
		return deny(ErrForbidden, "grant does not cover this request")
	}
	if g.Path != "" && res.Path != g.Path {
		return deny(ErrForbidden, "grant does not cover this request")
	}
	for _, h := range res.Hosts {
		if h.AgentID != g.AgentID {
			return deny(ErrForbidden, "grant does not cover this request")
		}
	}
	return owns(res)
}

// CheckScope is the principal-only part of Authorize: a personal
// access token must carry the action among its scopes. Checked before
// any resource lookup so a token without the scope learns nothing
// about resources.
func CheckScope(p *Principal, action Action) error {
	if action == Public {
		return nil
	}
	if !p.authenticated() {
		return deny(ErrUnauthenticated, "unauthenticated")
	}
	if p.Agent != nil {
		if !agentAction(action) {
			return deny(ErrForbidden, "agents may not %s", action)
		}
		return nil
	}
	if agentAction(action) {
		return deny(ErrForbidden, "only agents may %s", action)
	}
	if p.Token && p.Limits == nil {
		return deny(ErrForbidden, "the limits of the token are not known")
	}
	if err := mustSetUp(p, action); err != nil {
		return err
	}
	if err := takesSession(p, action); err != nil {
		return err
	}
	if p.Grant != nil {
		if action != p.Grant.Action {
			return deny(ErrForbidden, "grant does not cover this request")
		}
		return nil
	}
	if scoped(action) && p.EnforceScopes && !slices.Contains(p.Scopes, string(action)) {
		return &Denied{Kind: ErrForbidden, Msg: fmt.Sprintf("token lacks scope %s", action), Permission: action}
	}
	return nil
}

// takesSession refuses a token what only its signed-in owner may do.
func takesSession(p *Principal, action Action) error {
	if !p.Token && p.Grant == nil {
		return nil
	}
	switch action {
	case ChangeAccount:
		return denyAccount()
	case ManageSecondFactor:
		return denySecondFactor()
	case BackUpServer:
		return deny(ErrSessionRequired, "an access token cannot back up the server from here: sign in to do this")
	}
	return nil
}

func denySecondFactor() error {
	return deny(ErrSessionRequired, "an access token cannot change second factors or who must have one: sign in to do this")
}

// MustSetUpText is what a principal with MustSetUp reads.
const MustSetUpText = "this server requires a second factor: set one up on your account page first"

// mustSetUp refuses everything but setting up and signing out to a principal
// with MustSetUp.
func mustSetUp(p *Principal, action Action) error {
	if !p.MustSetUp || action == ManageSecondFactor || action == SignOut {
		return nil
	}
	return deny(ErrMustSetUp, "%s", MustSetUpText)
}

// ownAction reports whether action needs no permission beyond being a
// verified principal.
func ownAction(action Action) bool {
	switch action {
	case Authenticated, ChangeAccount, ManageSecondFactor, SignOut:
		return true
	}
	return false
}

// scoped reports whether action is a permission a token's scopes
// limit: every one but the pseudo-actions that need no permission.
func scoped(action Action) bool {
	return action != Public && action != BackUpServer && !ownAction(action)
}

// Can is Authorize as a yes/no answer for decisions that shape a
// result rather than refuse it (e.g. whether inventory values are
// shown unredacted). A denial is (false, nil); only a failed lookup
// is an error. It does not count as a use of the permission: where p gets
// something by it, that is Uses.
func (a *Authorizer) Can(ctx context.Context, p *Principal, action Action, res Resource) (bool, error) {
	_, err := a.decide(ctx, p, action, res)
	if err == nil {
		return true, nil
	}
	if _, ok := errors.AsType[*Denied](err); ok {
		return false, nil
	}
	return false, err
}

// Uses is Can for a result that has more in it by the permission, which p then
// used. Without it nothing was refused.
func (a *Authorizer) Uses(ctx context.Context, p *Principal, action Action, res Resource) (bool, error) {
	ok, err := a.Can(ctx, p, action, res)
	if ok {
		a.noteUse(p, action, res)
	}
	return ok, err
}

// HeldIn returns which of perms p may use: a server permission anywhere,
// any other in the project, so none of those without one. It is what
// Authorize says of each, for a UI that offers only what will work.
func (a *Authorizer) HeldIn(ctx context.Context, p *Principal, projectID string, perms []string) ([]string, error) {
	var held []string
	for _, perm := range perms {
		action := Action(perm)
		ok, err := a.Can(ctx, p, action, Resource{ProjectID: projectID, Server: serverAction(action)})
		if err != nil {
			return nil, err
		}
		if ok {
			held = append(held, perm)
		}
	}
	return held, nil
}

// SeesAllGlobalActivity answers which project-less activity rows
// (sign-ins, user, role and server administration) p may see merged
// into a project's log: all of them when the global activity log is
// open to p (a global admin), otherwise only p's own.
func (a *Authorizer) SeesAllGlobalActivity(ctx context.Context, p *Principal) (bool, error) {
	return a.Uses(ctx, p, ActivityRead, Resource{Global: true})
}

// PermissionOf returns the permission a denial names, or "".
func PermissionOf(err error) Action {
	if d, ok := errors.AsType[*Denied](err); ok {
		return d.Permission
	}
	return ""
}

// projectAllows applies the membership rule: a global admin passes on
// any existing project (unknown project: not found), anyone else
// needs a member role holding the action (unknown project or no
// membership: forbidden, so project ids do not leak). A project outside
// the limits of a token is one its owner is not a member of.
func (a *Authorizer) projectAllows(ctx context.Context, p *Principal, action Action, projectID string) (Access, error) {
	if !p.reaches(projectID) {
		return Access{}, deny(ErrForbidden, "insufficient project role")
	}
	if p.IsGlobalAdmin() {
		if _, err := a.db.Projects().GetByID(ctx, projectID); err != nil {
			if errors.Is(err, storage.ErrNotFound) {
				return Access{}, deny(ErrNotFound, "project not found")
			}
			return Access{}, fmt.Errorf("project lookup: %w", err)
		}
		return whole(AsAgent()), nil
	}
	m, err := a.roles.Member(ctx, projectID, p.UserID)
	if errors.Is(err, storage.ErrNotFound) {
		return Access{}, deny(ErrForbidden, "insufficient project role")
	}
	if err != nil {
		return Access{}, fmt.Errorf("project member lookup: %w", err)
	}
	ok, name, err := a.roles.PermissionAs(ctx, string(m.Role), string(action))
	if err != nil {
		return Access{}, fmt.Errorf("role lookup: %w", err)
	}
	if !ok {
		return Access{}, &Denied{Kind: ErrForbidden, Msg: "insufficient project role", Permission: action}
	}
	as, err := hostUserFor(action, name)
	if err != nil {
		return Access{}, err
	}
	return within(as, m, action)
}

// Projects are those p is in: every one for a global admin, else those with
// a membership, and for a token only those within its limits.
func (a *Authorizer) Projects(ctx context.Context, p *Principal) ([]*storage.Project, error) {
	projects, err := a.db.Projects().ListForUser(ctx, p.UserID, p.Role)
	if err != nil {
		return nil, fmt.Errorf("list projects: %w", err)
	}
	return slices.DeleteFunc(projects, func(pr *storage.Project) bool { return !p.reaches(pr.ID) }), nil
}

// sees is projectAllows as a yes or no, for a project that p is in.
func (a *Authorizer) sees(ctx context.Context, p *Principal, action Action, projectID string) (bool, error) {
	if action == Authenticated || p.IsGlobalAdmin() {
		return true, nil
	}
	_, err := a.projectAllows(ctx, p, action, projectID)
	if _, denied := errors.AsType[*Denied](err); denied {
		return false, nil
	}
	return err == nil, err
}

// VisibleProjects returns the ids of the projects on which p may
// perform action, for operations that span projects (a list, a host
// looked up by name). Same rules as Authorize.
func (a *Authorizer) VisibleProjects(ctx context.Context, p *Principal, action Action) ([]string, error) {
	if !p.authenticated() {
		return nil, deny(ErrUnauthenticated, "unauthenticated")
	}
	if p.Grant != nil {
		if action != p.Grant.Action {
			return nil, nil
		}
		return []string{p.Grant.ProjectID}, nil
	}
	if p.Agent != nil {
		return nil, nil
	}
	if err := mustSetUp(p, action); err != nil {
		return nil, err
	}
	if p.EnforceScopes && scoped(action) && !slices.Contains(p.Scopes, string(action)) {
		return nil, nil
	}
	projects, err := a.Projects(ctx, p)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(projects))
	for _, pr := range projects {
		sees, err := a.sees(ctx, p, action, pr.ID)
		if err != nil {
			return nil, err
		}
		if sees {
			out = append(out, pr.ID)
		}
	}
	if len(out) > 0 {
		a.noteUse(p, action, Resource{})
	}
	return out, nil
}

// CanSee is the visibility answer for an event that /notify pushes about res, a
// project or hosts of one: whether p may perform action, a read, there, so a yes
// is a use. on is for who sees some of the hosts. A denial or a failed lookup is
// false.
func (a *Authorizer) CanSee(ctx context.Context, p *Principal, action Action, res Resource, on EventHosts) bool {
	may, err := a.decide(ctx, p, action, res)
	if err != nil {
		return false
	}
	if may.Hosts.Limited() {
		if on.Whole {
			return false
		}
		if on.BulkTaskID != "" {
			if seen, err := a.db.BulkTasks().Shows(ctx, may.Hosts, on.BulkTaskID); err != nil || !seen {
				return false
			}
		}
	}
	a.noteUse(p, action, res)
	return true
}

// EventHosts is about which hosts an event is that names none.
type EventHosts struct {
	// Whole: about all of the project, or it is not known.
	Whole bool
	// BulkTaskID: about those of this bulk task.
	BulkTaskID string
}

// HeldPermissions returns every permission p's user holds somewhere:
// those of its global role and of its role in each project it is a
// member of (a global admin: the builtin admin role's). It caps what
// a personal access token may be issued with; Authorize still judges
// each use against the role in the project used.
func (a *Authorizer) HeldPermissions(ctx context.Context, p *Principal) ([]string, error) {
	if p == nil || p.UserID == "" {
		return nil, nil
	}
	perms, err := a.rolePermissions(ctx, string(p.Role))
	if err != nil || p.IsGlobalAdmin() {
		return perms, err
	}
	projects, err := a.Projects(ctx, p)
	if err != nil {
		return nil, err
	}
	out := slices.Clone(perms)
	for _, pr := range projects {
		perms, err := a.memberPermissions(ctx, pr.ID, p.UserID)
		if err != nil {
			return nil, err
		}
		for _, perm := range perms {
			if !slices.Contains(out, perm) {
				out = append(out, perm)
			}
		}
	}
	return out, nil
}

// memberPermissions are those that a user has in a project: none if they are
// not in it, and with a limit to chosen hosts none about all of them.
func (a *Authorizer) memberPermissions(ctx context.Context, projectID, userID string) ([]string, error) {
	m, err := a.db.Projects().Member(ctx, projectID, userID)
	if errors.Is(err, storage.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("project member lookup: %w", err)
	}
	perms, err := a.rolePermissions(ctx, string(m.Role))
	if err != nil || len(m.Hosts) == 0 {
		return perms, err
	}
	return slices.DeleteFunc(slices.Clone(perms), func(perm string) bool { return slices.Contains(wholeProject, Action(perm)) }), nil
}

// rolePermissions is what role slug gives: none for an empty or unknown slug,
// and no plugins:manage with a user of the hosts (hostUserFor).
func (a *Authorizer) rolePermissions(ctx context.Context, slug string) ([]string, error) {
	if slug == "" {
		return nil, nil
	}
	r, err := a.db.Roles().Get(ctx, slug)
	if errors.Is(err, storage.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("role lookup: %w", err)
	}
	if r.HostUser != "" {
		return slices.DeleteFunc(r.Permissions, func(p string) bool { return p == string(PluginsManage) }), nil
	}
	return r.Permissions, nil
}

// RoleHasAllOf reports whether the role userRole holds every
// permission of minRole: the "permission superset" rule that compares
// a custom role with a builtin one (a server-wide resource needs every
// permission of the builtin admin role). Unknown roles fail closed.
// RecordingsReadInput does not count: roles from before it do not get it, and
// must not lose the pages that this rule is for.
func RoleHasAllOf(ctx context.Context, db *storage.DB, userRole, minRole string) (bool, error) {
	if userRole == "" {
		return false, nil
	}
	minR, err := db.Roles().Get(ctx, minRole)
	if err != nil {
		if errors.Is(err, storage.ErrNotFound) {
			return false, nil
		}
		return false, err
	}
	for _, perm := range minR.Permissions {
		if perm == string(RecordingsReadInput) {
			continue
		}
		ok, err := db.Roles().HasPermission(ctx, userRole, perm)
		if err != nil {
			return false, err
		}
		if !ok {
			return false, nil
		}
	}
	return true, nil
}
