package operations

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
)

// User accounts (#441 batch 5). Managing them is the server
// permission admin:users. A caller may only give a role whose
// permissions it holds, and only change or delete a user whose role's
// permissions it holds (authz grants): admin:users alone does not make
// anyone an admin. Resetting a password and deleting a user also need
// the permissions of the user's role in each of their projects. Every change to a user's role or password, and a
// deletion, runs Hooks.UserChanged before the operation returns, so
// the user's cached tokens do not outlive it (#439).

// Users are user accounts.
type Users struct {
	Users []*user.User
}

// UserRow is one user account.
type UserRow struct {
	User *user.User
}

// ListUsersRequest lists every user.
type ListUsersRequest struct{}

func (*ListUsersRequest) scope() Scope { return Scope{Server: true} }

// CreateUserRequest creates a user with a builtin global role.
type CreateUserRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
	Role     string `json:"role"`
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
	Password *string `json:"password,omitempty"`
}

func (r *UpdateUserRequest) scope() Scope {
	g := &GrantRef{UserRole: r.UserID}
	if r.Role != nil {
		g.Role = *r.Role
	}
	if r.Password != nil {
		g.UserProjects = r.UserID
	}
	return Scope{Server: true, Grants: g}
}

// DeleteUserRequest deletes a user.
type DeleteUserRequest struct {
	UserID string `json:"user_id"`
}

func (r *DeleteUserRequest) scope() Scope {
	return Scope{Server: true, Grants: &GrantRef{UserRole: r.UserID, UserProjects: r.UserID}}
}

func userAudit(action string) *AuditSpec {
	return &AuditSpec{Category: storage.CategoryUser, Action: action}
}

func (s *Service) registerUsers() {
	s.ListUsers = define(s, Spec{Name: "list_users", Action: authz.AdminUsers}, s.listUsers)
	s.GetUser = define(s, Spec{Name: "get_user", Action: authz.AdminUsers}, s.getUser)
	s.CreateUser = define(s, Spec{
		Name: "create_user", Action: authz.AdminUsers, SideEffect: Additive, Audit: userAudit("user.create"),
	}, s.createUser)
	s.UpdateUser = define(s, Spec{
		Name: "update_user", Action: authz.AdminUsers, SideEffect: Destructive, Audit: userAudit("user.update"),
	}, s.updateUser)
	s.DeleteUser = define(s, Spec{
		Name: "delete_user", Action: authz.AdminUsers, SideEffect: Destructive, Audit: userAudit("user.delete"),
	}, s.deleteUser)
}

func (s *Service) userChanged(id string) {
	if s.hooks.UserChanged != nil {
		s.hooks.UserChanged(id)
	}
}

func (s *Service) listUsers(ctx context.Context, _ *Call, _ *ListUsersRequest) (*Users, error) {
	users, err := s.db.Users().List(ctx)
	if err != nil {
		return nil, &Error{Kind: KindInternal, Msg: "list users", Err: err}
	}
	return &Users{Users: users}, nil
}

func userLookup(err error, msg string) error {
	if errors.Is(err, storage.ErrNotFound) {
		return Errorf(KindNotFound, "user not found")
	}
	return &Error{Kind: KindInternal, Msg: msg, Err: err}
}

func (s *Service) getUser(ctx context.Context, _ *Call, req *UserRequest) (*UserRow, error) {
	u, err := s.db.Users().GetByID(ctx, req.UserID)
	if err != nil {
		return nil, userLookup(err, "lookup user")
	}
	return &UserRow{User: u}, nil
}

func (s *Service) createUser(ctx context.Context, c *Call, req *CreateUserRequest) (*UserRow, error) {
	role, err := user.ParseRole(req.Role)
	if err != nil {
		return nil, Errorf(KindInvalidArgument, "%s", err.Error())
	}
	hashed, err := user.HashPassword(req.Password)
	if err != nil {
		return nil, Errorf(KindInvalidArgument, "%s", err.Error())
	}
	u := &user.User{
		ID: uuid.NewString(), Username: strings.TrimSpace(req.Username),
		PasswordHash: hashed, Role: role, CreatedAt: time.Now().UTC(),
	}
	if err := s.db.Users().Create(ctx, u); err != nil {
		if storage.IsUniqueViolation(err) {
			return nil, Errorf(apierror.CodeAlreadyExists, "username already exists")
		}
		return nil, &Error{Kind: KindInternal, Msg: "create user", Err: err}
	}
	c.setTarget("user", u.ID, u.Username)
	c.setMeta("username", u.Username)
	c.setMeta("role", string(u.Role))
	return &UserRow{User: u}, nil
}

// updateUser checks the whole request before its first write, so a
// refused one changes nothing.
func (s *Service) updateUser(ctx context.Context, c *Call, req *UpdateUserRequest) (*UserRow, error) {
	c.setTarget("user", req.UserID, req.UserID)
	role, hashed, err := parseUserChange(req)
	if err != nil {
		return nil, err
	}
	u, err := s.db.Users().GetByID(ctx, req.UserID)
	if err != nil {
		return nil, userLookup(err, "lookup user")
	}
	c.setTarget("user", u.ID, u.Username)
	c.setMeta("username", u.Username)
	if req.Role != nil {
		if err := s.setUserRole(ctx, u.ID, role); err != nil {
			return nil, err
		}
		u.Role = role
		c.setMeta("role", string(role))
	}
	if req.Password != nil {
		if err := s.resetPassword(ctx, c, u.ID, hashed); err != nil {
			return nil, err
		}
		c.setMeta("password_changed", true)
	}
	return &UserRow{User: u}, nil
}

// parseUserChange validates the role and hashes the password of req, as
// far as it has them.
func parseUserChange(req *UpdateUserRequest) (role user.Role, hashed string, err error) {
	if req.Role != nil {
		if role, err = user.ParseRole(*req.Role); err != nil {
			return "", "", Errorf(KindInvalidArgument, "%s", err.Error())
		}
	}
	if req.Password != nil {
		if hashed, err = user.HashPassword(*req.Password); err != nil {
			return "", "", Errorf(KindInvalidArgument, "%s", err.Error())
		}
	}
	return role, hashed, nil
}

// setUserRole applies a role change, then runs the change hook: the
// user's cached tokens must not keep the old role (#439).
func (s *Service) setUserRole(ctx context.Context, id string, role user.Role) error {
	if err := s.db.Users().UpdateRole(ctx, id, role); err != nil {
		return userLookup(err, "update role")
	}
	s.userChanged(id)
	return nil
}

// resetPassword sets a new password and revokes every session and
// personal access token of the user: an admin resets a password when
// the account may be in the wrong hands, and a token minted with the
// old password would outlive the reset. The audit row says how many
// were revoked. The change hook runs before the operation returns, so
// the revoked tokens are refused at once (#439).
func (s *Service) resetPassword(ctx context.Context, c *Call, id, hashed string) error {
	if err := s.db.Users().UpdatePasswordHash(ctx, id, hashed); err != nil {
		return userLookup(err, "update password")
	}
	now := time.Now().UTC()
	sessions, err := s.db.AuthTokens().RevokeAllSessionsForUser(ctx, id, c.Caller.UserID, "admin password reset", now)
	if err != nil {
		return &Error{Kind: KindInternal, Msg: "revoke sessions", Err: err}
	}
	pats, err := s.db.AuthTokens().RevokeAllPATsForUser(ctx, id, c.Caller.UserID, "admin password reset", now)
	if err != nil {
		return &Error{Kind: KindInternal, Msg: "revoke tokens", Err: err}
	}
	c.setMeta("sessions_revoked", sessions)
	c.setMeta("tokens_revoked", len(pats))
	s.userChanged(id)
	return nil
}

func (s *Service) deleteUser(ctx context.Context, c *Call, req *DeleteUserRequest) (*Done, error) {
	c.setTarget("user", req.UserID, "")
	err := s.db.Users().DeleteKeepProjectAdmins(ctx, req.UserID, string(authz.ProjectsSettings))
	switch {
	case errors.Is(err, storage.ErrLastProjectAdmin):
		return nil, Errorf(KindConflict, "the user is a project's last admin: reassign that project's admin before deleting them")
	case err != nil:
		return nil, userLookup(err, "delete user")
	}
	s.userChanged(req.UserID)
	return &Done{}, nil
}
