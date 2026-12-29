package operations

import (
	"context"
	"errors"
	"maps"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/WangYihang/Platypus/internal/activity"
	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
)

// User accounts, managed with admin:users. That alone makes nobody an admin: a
// caller only gives a role, and only changes or deletes a user, whose
// permissions it holds itself (authz grants). Resetting a password and
// deleting also need the permissions of the user's role in each project.
//
// Every change of a role or password, and a deletion, runs Hooks.UserChanged
// before it returns, so that cached tokens do not outlive it.

// Users are user accounts.
type Users struct {
	Users []*UserListing
}

// UserListing is a user and the projects they are a member of, as far as
// the caller can see those. OtherProjects counts the rest.
type UserListing struct {
	User          *user.User
	Projects      []*storage.UserProject
	OtherProjects int
	SecondFactor  bool
	// Passkeys is how many the user has.
	Passkeys int
	// ByLink: they joined with an invitation link, which InvitedBy made ("" when
	// that user is not known any more).
	ByLink    bool
	InvitedBy string
}

// AssignableRole is a role and whether the caller may give it.
type AssignableRole struct {
	Role       *storage.Role
	Assignable bool
}

// AssignableRoles are the roles of a role picker.
type AssignableRoles struct {
	Roles []AssignableRole
}

// ProjectRole is a role in one project.
type ProjectRole struct {
	Project string `json:"project"`
	Role    string `json:"role"`
	// EndsAt is when it ends by itself; zero for never.
	EndsAt time.Time `json:"ends_at,omitzero"`
	// HostTags are the tags that a host must all have for them to see it; none
	// for every host.
	HostTags []string `json:"host_tags,omitempty"`
}

// UserRow is one user account.
type UserRow struct {
	User *user.User
}

// ListUsersRequest lists every user.
type ListUsersRequest struct{}

func (*ListUsersRequest) scope() Scope { return Scope{Server: true} }

// CreateUserRequest creates a user with a global role and, in the same
// step, their role in each of Projects.
type CreateUserRequest struct {
	Username string        `json:"username"`
	Password string        `json:"password"`
	Role     string        `json:"role"`
	Projects []ProjectRole `json:"projects"`
	Proof
}

func (r *CreateUserRequest) scope() Scope {
	return Scope{Server: true, Grants: &GrantRef{Role: r.Role}}
}

// UserRequest names a user.
type UserRequest struct {
	UserID string `json:"user_id"`
}

func (*UserRequest) scope() Scope { return Scope{Server: true} }

// UpdateUserRequest changes a user's role, password or both.
type UpdateUserRequest struct {
	UserID   string  `json:"user_id"`
	Role     *string `json:"role,omitempty"`
	Password *string `json:"password,omitempty" minLength:"8"`
	// RemovePasskeys goes with a new password.
	RemovePasskeys bool `json:"remove_passkeys,omitempty"`
	Proof
}

func (r *UpdateUserRequest) scope() Scope {
	g := &GrantRef{UserRole: r.UserID}
	if r.Role != nil {
		g.Role = *r.Role
	}
	if r.Password != nil {
		g.UserProjects = r.UserID
	}
	return Scope{Server: true, Session: r.RemovePasskeys, Grants: g} // as for RemovePasskeys
}

// DeleteUserRequest deletes a user.
type DeleteUserRequest struct {
	UserID string `json:"user_id"`
	Proof
}

func (r *DeleteUserRequest) scope() Scope {
	return Scope{Server: true, Grants: &GrantRef{UserRole: r.UserID, UserProjects: r.UserID}}
}

func userAudit(action string) *AuditSpec {
	return &AuditSpec{Category: storage.CategoryUser, Action: action}
}

func (s *Service) registerUsers() {
	s.ListUsers = define(s, Spec{Name: "list_users", Action: authz.AdminUsers, Reach: ReachNoHosts}, s.listUsers)
	s.ListGlobalRoles = define(s, Spec{Name: "list_global_roles", Action: authz.AdminUsers, Reach: ReachNoHosts}, s.listGlobalRoles)
	s.GetUser = define(s, Spec{Name: "get_user", Action: authz.AdminUsers, Reach: ReachNoHosts}, s.getUser)
	s.CreateUser = define(s, Spec{
		Name: "create_user", Action: authz.AdminUsers, Reach: ReachNoHosts, SideEffect: Additive, Audit: userAudit("user.create"),
	}, s.createUser)
	s.UpdateUser = define(s, Spec{
		Name: "update_user", Action: authz.AdminUsers, Reach: ReachNoHosts, SideEffect: Destructive, Audit: userAudit("user.update"),
	}, s.updateUser)
	s.DeleteUser = define(s, Spec{
		Name: "delete_user", Action: authz.AdminUsers, Reach: ReachNoHosts, SideEffect: Destructive, Audit: userAudit("user.delete"),
	}, s.deleteUser)
	s.RemoveSecondFactor = define(s, Spec{
		Name: "remove_second_factor", Action: authz.AdminUsers, Reach: ReachNoHosts, SideEffect: Destructive, Audit: userAudit("user.second_factor_remove"),
	}, s.removeSecondFactor)
	s.RemovePasskeys = define(s, Spec{
		Name: "remove_passkeys", Action: authz.AdminUsers, Reach: ReachNoHosts, SideEffect: Destructive, Audit: userAudit("user.passkeys_remove"),
	}, s.removePasskeys)
}

func (s *Service) userChanged(id string) {
	if s.hooks.UserChanged != nil {
		s.hooks.UserChanged(id)
	}
}

func (s *Service) listUsers(ctx context.Context, c *Call, _ *ListUsersRequest) (*Users, error) {
	users, err := s.db.Users().List(ctx)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "list users", Err: err}
	}
	visible, err := s.authz.VisibleProjects(ctx, &c.Caller.Principal, authz.ProjectsRead)
	if err != nil {
		return nil, fromAuthz(err)
	}
	reach, err := s.authz.Reach(ctx, &c.Caller.Principal)
	if err != nil {
		return nil, fromAuthz(err)
	}
	memberships, err := s.db.Projects().Memberships(ctx)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "list members", Err: err}
	}
	secondFactors, err := s.db.SecondFactors().Users(ctx)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "list second factors", Err: err}
	}
	passkeys, err := s.db.Passkeys().PasskeyNames(ctx)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "list passkeys", Err: err}
	}
	out := &Users{Users: make([]*UserListing, 0, len(users))}
	byID := map[string]*UserListing{}
	for _, u := range users {
		l := &UserListing{User: u, SecondFactor: secondFactors[u.ID], Passkeys: len(passkeys[u.ID])}
		byID[u.ID], out.Users = l, append(out.Users, l)
	}
	if err := s.addInviters(ctx, byID); err != nil {
		return nil, err
	}
	for _, m := range memberships {
		l := byID[m.UserID]
		switch {
		case l == nil:
		case slices.Contains(visible, m.ProjectID):
			if len(m.Hosts) > 0 && reach.LimitIn(m.ProjectID) != nil && m.UserID != c.Caller.UserID {
				m.Hosts = storage.HiddenLimit()
			}
			l.Projects = append(l.Projects, m)
		default:
			l.OtherProjects++
		}
	}
	return out, nil
}

// addInviters says of the users, by id, who joined with whose link.
func (s *Service) addInviters(ctx context.Context, users map[string]*UserListing) error {
	invitedBy, err := s.db.Users().InvitedBy(ctx)
	if err != nil {
		return &Error{Kind: apierror.CodeInternal, Msg: "list who invited", Err: err}
	}
	makers, err := s.db.Users().Names(ctx, slices.Compact(slices.Sorted(maps.Values(invitedBy))))
	if err != nil {
		return &Error{Kind: apierror.CodeInternal, Msg: "name who invited", Err: err}
	}
	for id, by := range invitedBy {
		l := users[id]
		if l == nil {
			continue
		}
		l.ByLink, l.InvitedBy = true, makers[by]
	}
	return nil
}

// listGlobalRoles lists the roles a user can have on the server.
// Assignable is the answer CreateUser would give the caller.
func (s *Service) listGlobalRoles(ctx context.Context, c *Call, _ *ListUsersRequest) (*AssignableRoles, error) {
	yes := true
	return s.assignableRoles(ctx, storage.RoleFilter{IsGlobal: &yes}, func(slug string) error {
		if err := s.CreateUser.Check(ctx, c.Caller.asking(), &CreateUserRequest{Role: slug}); err != nil || !c.Caller.Token {
			return err
		}
		role, err := s.loadRole(ctx, slug)
		if err != nil {
			return err
		}
		if noAdministrator(role) != nil {
			return s.confirmAdministrator(ctx, c, Proof{}, insteadOfRole)
		}
		return nil
	})
}

// assignableRoles lists the roles f selects, each with whether check
// lets the caller give it.
func (s *Service) assignableRoles(ctx context.Context, f storage.RoleFilter, check func(slug string) error) (*AssignableRoles, error) {
	roles, err := s.db.Roles().List(ctx, f)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "list roles", Err: err}
	}
	out := &AssignableRoles{Roles: make([]AssignableRole, 0, len(roles))}
	for _, r := range roles {
		err := check(r.Slug)
		if KindOf(err) == apierror.CodeInternal && err != nil {
			return nil, err
		}
		out.Roles = append(out.Roles, AssignableRole{Role: r, Assignable: err == nil})
	}
	return out, nil
}

func userLookup(err error, msg string) error {
	if errors.Is(err, storage.ErrNotFound) {
		return Errorf(apierror.CodeNotFound, "user not found")
	}
	return &Error{Kind: apierror.CodeInternal, Msg: msg, Err: err}
}

func (s *Service) getUser(ctx context.Context, _ *Call, req *UserRequest) (*UserRow, error) {
	u, err := s.db.Users().GetByID(ctx, req.UserID)
	if err != nil {
		return nil, userLookup(err, "lookup user")
	}
	return &UserRow{User: u}, nil
}

func (s *Service) createUser(ctx context.Context, c *Call, req *CreateUserRequest) (*UserRow, error) {
	name, err := NewUserName(req.Username)
	if err != nil {
		return nil, err
	}
	role, err := s.assignableRole(ctx, req.Role, false)
	if err != nil {
		return nil, err
	}
	memberships, err := s.newMemberships(ctx, c, req.Projects)
	if err != nil {
		return nil, err
	}
	hashed, err := user.HashPassword(req.Password)
	if err != nil {
		return nil, Errorf(apierror.CodeInvalidArgument, "%s", err.Error())
	}
	u := &user.User{
		ID: uuid.NewString(), Username: name,
		PasswordHash: hashed, Role: role, CreatedAt: time.Now().UTC(),
	}
	err = s.withConfirmation(ctx, c, req.Proof, insteadOfRole, func(confirmed bool) error {
		return s.db.Users().CreateIf(ctx, u, roleCheck(confirmed), memberships...)
	})
	if err != nil {
		if _, refused := errors.AsType[*Error](err); refused {
			return nil, err
		}
		if errors.Is(err, storage.ErrUsernameTaken) {
			return nil, errUsernameTaken()
		}
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "create user", Err: err}
	}
	c.setTarget("user", u.ID, u.Username)
	c.setMeta("username", u.Username)
	c.setMeta("role", string(u.Role))
	s.tellNewAdmin(ctx, c, u, "")
	for _, m := range memberships {
		s.recordNewMember(c, u, m)
	}
	if len(memberships) > 0 {
		c.setMeta("projects", projectRoles(memberships))
	}
	return &UserRow{User: u}, nil
}

// newMemberships checks each project role a new user is to get the way
// AddMember checks one.
func (s *Service) newMemberships(ctx context.Context, c *Call, roles []ProjectRole) ([]storage.Membership, error) {
	out := make([]storage.Membership, 0, len(roles))
	for _, pr := range roles {
		if pr.Project == "" {
			return nil, Errorf(apierror.CodeInvalidArgument, "each project needs a project_id")
		}
		if slices.ContainsFunc(out, func(m storage.Membership) bool { return m.ProjectID == pr.Project }) {
			return nil, Errorf(apierror.CodeInvalidArgument, "a project is listed twice")
		}
		if err := s.AddMember.Check(ctx, c.Caller, &AddMemberRequest{Project: pr.Project, Role: pr.Role, EndsAt: &pr.EndsAt}); err != nil {
			return nil, err
		}
		role, err := s.assignableRole(ctx, pr.Role, true)
		if err != nil {
			return nil, err
		}
		hosts, err := parseHostLimit(pr.HostTags)
		if err != nil {
			return nil, err
		}
		m := storage.Membership{ProjectID: pr.Project, Role: role, EndsAt: pr.EndsAt, Hosts: hosts}
		if err := s.checkMembership(ctx, m); err != nil {
			return nil, err
		}
		given, err := s.givenByRoles(ctx, string(role))
		if err != nil {
			return nil, err
		}
		c.alsoNeeds = append(c.alsoNeeds, need{s.AddMember.Spec().Action, authz.Resource{ProjectID: pr.Project, Grants: given, GrantEnds: []time.Time{m.EndsAt}}})
		out = append(out, m)
	}
	return out, nil
}

// recordNewMember writes the activity row AddMember would have written
// for a membership a user was created with.
func (s *Service) recordNewMember(c *Call, u *user.User, m storage.Membership) {
	spec := s.AddMember.Spec()
	row := &Call{Spec: &spec, Caller: c.Caller, Start: c.Start}
	row.setProject(m.ProjectID)
	row.setTarget("user", u.ID, u.Username)
	setMembershipMeta(row, m)
	if by := c.Meta["link_by"]; by != nil {
		row.setActorUser(u.ID)
		row.setMeta("link_by", by)
	}
	activity.Record(auditRow(row, nil))
}

// updateUser checks the whole request before its first write, so a
// refused one changes nothing.
func (s *Service) updateUser(ctx context.Context, c *Call, req *UpdateUserRequest) (*UserRow, error) {
	c.setTarget("user", req.UserID, req.UserID)
	role, hashed, err := s.parseUserChange(ctx, c, req)
	if err != nil {
		return nil, err
	}
	u, err := s.db.Users().GetByID(ctx, req.UserID)
	if err != nil {
		return nil, userLookup(err, "lookup user")
	}
	c.setTarget("user", u.ID, u.Username)
	c.setMeta("username", u.Username)
	confirmed := false // a code works once, for the role and the password
	if req.Role != nil && role != u.Role {
		set := func(now bool) error {
			confirmed = now
			return s.setUserRole(ctx, u.ID, role, roleCheck(now))
		}
		if err := s.withConfirmation(ctx, c, req.Proof, insteadOfRole, set); err != nil {
			return nil, err
		}
		c.rightsUsed = u.ID == c.Caller.UserID // their own password may follow
		before := u.Role
		u.Role = role
		c.setMeta("role", string(role))
		s.tellNewAdmin(ctx, c, u, before)
	}
	if req.Password != nil {
		set := func(now bool) error {
			return s.resetPassword(ctx, c, u, storage.PasswordReset{UserID: u.ID, Hash: hashed, RemovePasskeys: req.RemovePasskeys}, roleCheck(confirmed || now))
		}
		if err := s.withConfirmation(ctx, c, req.Proof, insteadOfReset, set); err != nil {
			return nil, err
		}
		c.setMeta("password_changed", true)
	}
	return &UserRow{User: u}, nil
}

// parseUserChange validates the role and hashes the password of req, as
// far as it has them.
func (s *Service) parseUserChange(ctx context.Context, c *Call, req *UpdateUserRequest) (role user.Role, hashed string, err error) {
	if req.RemovePasskeys && req.Password == nil {
		return "", "", Errorf(apierror.CodeInvalidArgument, "remove_passkeys goes with a new password")
	}
	if req.RemovePasskeys && req.UserID == c.Caller.UserID {
		return "", "", errOwnPasskeys()
	}
	if req.Role != nil {
		if role, err = s.assignableRole(ctx, *req.Role, false); err != nil {
			return "", "", err
		}
	}
	if req.Password != nil {
		if hashed, err = user.HashPassword(*req.Password); err != nil {
			return "", "", Errorf(apierror.CodeInvalidArgument, "%s", err.Error())
		}
	}
	return role, hashed, nil
}

func errLastGlobalAdmin() error {
	return Errorf(apierror.CodeConflict, "the user is the server's last global admin: make somebody else a global admin first")
}

// setUserRole applies a role change, then runs the change hook: the
// user's cached tokens must not keep the old role.
func (s *Service) setUserRole(ctx context.Context, id string, role user.Role, check storage.RoleCheck) error {
	if err := s.db.Users().UpdateRole(beforeUserChange(ctx, id, role), id, role, check); err != nil {
		if _, refused := errors.AsType[*Error](err); refused || errors.Is(err, errUnconfirmed) {
			return err
		}
		if errors.Is(err, storage.ErrLastGlobalAdmin) {
			return errLastGlobalAdmin()
		}
		return userLookup(err, "update role")
	}
	s.userChanged(id)
	return nil
}

// resetPassword sets a new password and revokes all sessions and tokens of the
// user: the account may be in the wrong hands, and a token would outlive the
// reset. The hook runs before the operation returns, so they are refused at
// once.
func (s *Service) resetPassword(ctx context.Context, c *Call, u *user.User, p storage.PasswordReset, check storage.RoleCheck) error {
	p.By, p.Reason, p.At = c.Caller.UserID, "admin password reset", time.Now()
	done, err := s.db.Users().ResetPassword(ctx, p, check)
	if err != nil {
		if errors.Is(err, errUnconfirmed) {
			return err
		}
		return userLookup(err, "update password")
	}
	return s.accessEnded(ctx, c, u, p, done, "")
}

// accessEnded is endAccess after p, with what p itself took away. by is who gave
// the link for p, "" without one.
func (s *Service) accessEnded(ctx context.Context, c *Call, u *user.User, p storage.PasswordReset, done storage.ResetDone, by string) error {
	if p.RemovePasskeys {
		c.setMeta("passkeys_removed", done.Passkeys)
	}
	if done.Passkeys > 0 {
		s.tellRemoved(ctx, c, u, by, storage.RemovedPasskeys)
	}
	err := s.endAccess(ctx, c, p.UserID, p.By, p.Reason)
	if n, ok := c.Meta["sessions_revoked"].(int); ok {
		c.setMeta("sessions_revoked", n+done.Sessions)
	}
	return err
}

// endAccess revokes all sessions and tokens of the user after a new password,
// and with the tokens the links that they made.
func (s *Service) endAccess(ctx context.Context, c *Call, id, by, reason string) error {
	now := time.Now().UTC()
	sessions, err := s.db.AuthTokens().RevokeAllSessionsForUser(ctx, id, by, reason, now)
	if err != nil {
		return &Error{Kind: apierror.CodeInternal, Msg: "revoke sessions", Err: err}
	}
	pats, err := s.db.AuthTokens().RevokeAllPATsForUser(ctx, id, by, reason, now)
	if err != nil {
		return &Error{Kind: apierror.CodeInternal, Msg: "revoke tokens", Err: err}
	}
	c.setMeta("sessions_revoked", sessions)
	c.setMeta("tokens_revoked", len(pats))
	s.userChanged(id)
	return nil
}

func (s *Service) deleteUser(ctx context.Context, c *Call, req *DeleteUserRequest) (*Done, error) {
	c.setTarget("user", req.UserID, "")
	u, err := s.db.Users().GetByID(ctx, req.UserID)
	if err != nil {
		return nil, userLookup(err, "lookup user")
	}
	c.setTarget("user", u.ID, u.Username)
	err = s.withConfirmation(ctx, c, req.Proof, insteadOfOthers, func(confirmed bool) error {
		return s.db.Users().DeleteKeepAdmins(beforeUserChange(ctx, req.UserID, ""), req.UserID, string(authz.ProjectsSettings), roleCheck(confirmed))
	})
	if _, refused := errors.AsType[*Error](err); refused {
		return nil, err
	}
	switch {
	case errors.Is(err, storage.ErrLastGlobalAdmin):
		return nil, errLastGlobalAdmin()
	case errors.Is(err, storage.ErrLastProjectAdmin):
		return nil, Errorf(apierror.CodeConflict, "the user is a project's last admin (one whose access ends does not count): reassign that project's admin before deleting them")
	case err != nil:
		return nil, userLookup(err, "delete user")
	}
	s.userChanged(req.UserID)
	return &Done{}, nil
}
