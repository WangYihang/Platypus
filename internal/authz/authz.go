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
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
)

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
