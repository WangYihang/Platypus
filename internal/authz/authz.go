// Package authz is the server's authorization layer: one decision,
// "may this principal perform this action on this resource?", taken
// in one place for every transport (HTTP, MCP, later CLI).
//
// Authentication is not done here: adapters verify the credential and
// hand over a Principal. Business logic is not done here either: the
// operation layer (internal/operations) declares which Action each
// operation needs and resolves the Resource from its request; this
// package only decides.
//
// The model is the one already in the database: an Action is a
// permission slug (role_permissions.perm_slug, e.g. hosts:read), a
// global admin passes every project check, any other principal needs
// a project_members row whose role holds the permission. A personal
// access token is additionally limited to the scopes stored on it,
// which are permission slugs as well.
package authz

import (
	"context"
	"errors"
	"fmt"
	"slices"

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

	// Host inventory (#460), seeded by migration 000052. Reading the
	// inventory at all shows variable names and masked values; the
	// unredacted values and the command history are separate
	// permissions because they routinely hold credentials.
	InventoryRead    Action = "inventory:read"
	InventorySecrets Action = "inventory:secrets"
	InventoryHistory Action = "inventory:history"
	InventoryRefresh Action = "inventory:refresh"
	InventoryPolicy  Action = "inventory:policy"
)

// Host lifecycle and agent RPC actions (#441 batch 2). HostsManage and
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

// Plugin and host security actions (#441 batch 3), seeded by migration
// 000056.
const (
	// PluginsRead lists the plugins installed on a host, reads their
	// logs and the host's plugin compatibility report.
	PluginsRead Action = "plugins:read"
	// PluginsManage installs, upgrades, removes, enables and disables
	// plugins on hosts, and refreshes the server's marketplace index.
	PluginsManage Action = "plugins:manage"
	// HostsScan runs security scans and config audits on hosts. Their
	// stored results are read with HostsRead.
	HostsScan Action = "hosts:scan"
)

// Activity log and host log actions (#441 batch 4). ActivityRead and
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

// Project, user and role administration actions (#441 batch 5).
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
)

// Terminal recording actions (#441 batch 6), seeded by migration
// 000060. Opening a terminal and dispatching a command to a project's
// sessions are HostsExec; listing sessions is HostsRead.
const (
	// RecordingsRead lists a project's terminal recordings, reads
	// their metadata and downloads their casts.
	RecordingsRead Action = "recordings:read"
	// RecordingsManage renames and deletes recordings.
	RecordingsManage Action = "recordings:manage"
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
	// EnforceScopes limits the principal to Scopes. Adapters set it
	// for tokens on surfaces that enforce token scopes (MCP); the REST
	// routes do not enforce them yet, and keep that behaviour.
	EnforceScopes bool
	Scopes        []string
	// Grant, when set, stands in for a user: the principal is a
	// verified capability for one resource (a signed preview URL) and
	// may do exactly what the grant names, nothing else.
	Grant *Grant
}

// Grant is a capability the adapter verified (e.g. the signature of a
// preview URL). It allows Action on the host with agent AgentID in
// ProjectID and, when Path is set, only on that path.
type Grant struct {
	Action    Action
	ProjectID string
	AgentID   string
	Path      string
}

// authenticated reports whether p is a verified subject: a user or a
// grant.
func (p *Principal) authenticated() bool {
	return p != nil && (p.UserID != "" || p.Grant != nil)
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
	// Grants are permissions the action hands to someone or acts over
	// (the role a member or user is given, the role a user holds, the
	// permissions of a role being edited). The principal must hold
	// each of them itself, in its global role for a Server resource,
	// in its project role otherwise, so nobody grants or takes over
	// more than they have. A global admin holds everything.
	Grants []string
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
}

// Errors returned by Authorize. Callers map them with errors.Is.
var (
	ErrUnauthenticated = errors.New("unauthenticated")
	ErrForbidden       = errors.New("forbidden")
	ErrNotFound        = errors.New("not found")
)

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
}

// New returns an Authorizer over db.
func New(db *storage.DB) *Authorizer { return &Authorizer{db: db} }

// Authorize decides whether p may perform action on res. A nil error
// is the only "yes"; everything else denies.
func (a *Authorizer) Authorize(ctx context.Context, p *Principal, action Action, res Resource) error {
	if !p.authenticated() {
		return deny(ErrUnauthenticated, "unauthenticated")
	}
	if action == "" {
		return deny(ErrForbidden, "no action declared")
	}
	if p.Grant != nil {
		return grantAllows(p.Grant, action, res)
	}
	if action == Authenticated {
		return nil
	}
	if err := CheckScope(p, action); err != nil {
		return err
	}
	if res.Global {
		return a.globalAllows(ctx, p)
	}
	if res.Server {
		if err := a.serverAllows(ctx, p, action); err != nil {
			return err
		}
		return a.holdsGrants(ctx, p, "", res.Grants)
	}
	if res.ProjectID == "" {
		return deny(ErrForbidden, "%s needs a project", action)
	}
	if err := a.projectAllows(ctx, p, action, res.ProjectID); err != nil {
		return err
	}
	if err := owns(res); err != nil {
		return err
	}
	return a.holdsGrants(ctx, p, res.ProjectID, res.Grants)
}

// serverAllows applies the rule for server permissions: a global
// admin passes, anyone else needs a global role holding the action.
// The denial reads like RequireGlobalRole's.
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
	ok, err := a.db.Roles().HasPermission(ctx, role, string(action))
	if err != nil {
		return false, fmt.Errorf("role lookup: %w", err)
	}
	return ok, nil
}

// holdsGrants checks that p holds every permission in grants: in its
// global role when projectID is empty, else in its role in the
// project. A global admin holds everything.
func (a *Authorizer) holdsGrants(ctx context.Context, p *Principal, projectID string, grants []string) error {
	if len(grants) == 0 || p.IsGlobalAdmin() {
		return nil
	}
	role := string(p.Role)
	if projectID != "" {
		r, err := a.db.Projects().MemberRole(ctx, projectID, p.UserID)
		if err != nil && !errors.Is(err, storage.ErrNotFound) {
			return fmt.Errorf("project member lookup: %w", err)
		}
		role = string(r)
	}
	for _, perm := range grants {
		ok, err := a.roleHolds(ctx, role, Action(perm))
		if err != nil {
			return err
		}
		if !ok {
			return &Denied{Kind: ErrForbidden, Msg: "cannot grant permission " + perm + " you do not hold", Permission: Action(perm)}
		}
	}
	return nil
}

// owns applies the ownership rule: every host and object the resource
// names belongs to its project. A host the caller named but that does
// not exist comes with an empty ProjectID and is refused like one in
// another project, so agent ids do not leak. A host elsewhere is forbidden (the
// REST routes name hosts by agent id, and have always answered "agent
// not in project"); an object elsewhere is not found.
func owns(res Resource) error {
	for _, h := range res.Hosts {
		if h.ProjectID == res.ProjectID {
			continue
		}
		switch {
		case res.NameHosts:
			return deny(ErrForbidden, "agent %s not in project %s", h.AgentID, res.ProjectID)
		case res.NameAgent:
			return deny(ErrForbidden, "agent %s not in project", h.AgentID)
		}
		return deny(ErrForbidden, "agent not in project")
	}
	for _, o := range res.Owned {
		if o.ProjectID != res.ProjectID {
			return deny(ErrNotFound, "%s not found", o.Kind)
		}
	}
	return nil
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
	if !p.authenticated() {
		return deny(ErrUnauthenticated, "unauthenticated")
	}
	if p.Grant != nil {
		if action != p.Grant.Action {
			return deny(ErrForbidden, "grant does not cover this request")
		}
		return nil
	}
	if action != Authenticated && p.EnforceScopes && !slices.Contains(p.Scopes, string(action)) {
		return &Denied{Kind: ErrForbidden, Msg: fmt.Sprintf("token lacks scope %s", action), Permission: action}
	}
	return nil
}

// Can is Authorize as a yes/no answer for decisions that shape a
// result rather than refuse it (e.g. whether inventory values are
// shown unredacted). A denial is (false, nil); only a failed lookup
// is an error.
func (a *Authorizer) Can(ctx context.Context, p *Principal, action Action, res Resource) (bool, error) {
	err := a.Authorize(ctx, p, action, res)
	if err == nil {
		return true, nil
	}
	var d *Denied
	if errors.As(err, &d) {
		return false, nil
	}
	return false, err
}

// SeesAllGlobalActivity answers which project-less activity rows
// (sign-ins, user, role and server administration) p may see merged
// into a project's log: all of them when the global activity log is
// open to p (a global admin), otherwise only p's own.
func (a *Authorizer) SeesAllGlobalActivity(ctx context.Context, p *Principal) (bool, error) {
	return a.Can(ctx, p, ActivityRead, Resource{Global: true})
}

// PermissionOf returns the permission a denial names, or "".
func PermissionOf(err error) Action {
	var d *Denied
	if errors.As(err, &d) {
		return d.Permission
	}
	return ""
}

// projectAllows applies the membership rule: a global admin passes on
// any existing project (unknown project: not found), anyone else
// needs a member role holding the action (unknown project or no
// membership: forbidden, so project ids do not leak).
func (a *Authorizer) projectAllows(ctx context.Context, p *Principal, action Action, projectID string) error {
	if p.IsGlobalAdmin() {
		if _, err := a.db.Projects().GetByID(ctx, projectID); err != nil {
			if errors.Is(err, storage.ErrNotFound) {
				return deny(ErrNotFound, "project not found")
			}
			return fmt.Errorf("project lookup: %w", err)
		}
		return nil
	}
	role, err := a.db.Projects().MemberRole(ctx, projectID, p.UserID)
	if errors.Is(err, storage.ErrNotFound) {
		return deny(ErrForbidden, "insufficient project role")
	}
	if err != nil {
		return fmt.Errorf("project member lookup: %w", err)
	}
	ok, err := a.db.Roles().HasPermission(ctx, string(role), string(action))
	if err != nil {
		return fmt.Errorf("role lookup: %w", err)
	}
	if !ok {
		return &Denied{Kind: ErrForbidden, Msg: "insufficient project role", Permission: action}
	}
	return nil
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
	if p.EnforceScopes && action != Authenticated && !slices.Contains(p.Scopes, string(action)) {
		return nil, nil
	}
	projects, err := a.db.Projects().ListForUser(ctx, p.UserID, p.Role)
	if err != nil {
		return nil, fmt.Errorf("list projects: %w", err)
	}
	out := make([]string, 0, len(projects))
	for _, pr := range projects {
		if action == Authenticated || p.IsGlobalAdmin() {
			out = append(out, pr.ID)
			continue
		}
		err := a.projectAllows(ctx, p, action, pr.ID)
		switch {
		case err == nil:
			out = append(out, pr.ID)
		case errors.Is(err, ErrForbidden), errors.Is(err, ErrNotFound):
		default:
			return nil, err
		}
	}
	return out, nil
}

// RoleHasAllOf reports whether the role userRole holds every
// permission of minRole: the "permission superset" rule the HTTP
// middleware (RBAC.RequireProjectRole / RequireGlobalRole) uses to
// compare a custom role with a builtin minimum. Unknown roles fail
// closed.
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
