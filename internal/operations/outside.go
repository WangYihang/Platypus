package operations

import (
	"context"
	"time"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
)

// This file is for the operations of an edition, whose code is in another
// module (server.Edition).

// Outside is the request of such an operation: its Body, and what the
// permission is checked on.
type Outside[Body any] struct {
	Body Body
	On   Scope
}

func (r *Outside[Body]) scope() Scope { return r.On }

// Define registers such an operation on s. It gets the same checks and the
// same entry in the activity log as one of this package.
func Define[Body, Res any](s *Service, spec Spec, run RunFunc[Outside[Body], Res]) *Op[Outside[Body], Res] {
	return define(s, spec, run)
}

// NameActors sets the names that readers of the activity log see.
func NameActors(ctx context.Context, db *storage.DB, rows []*storage.Activity) error {
	return nameActors(ctx, db, rows)
}

// SetMeta adds to the entry of the activity log.
func (c *Call) SetMeta(k string, v any) { c.setMeta(k, v) }

// SetTarget names what the entry is about.
func (c *Call) SetTarget(typ, id, label string) { c.setTarget(typ, id, label) }

// SetAction replaces AuditSpec.Action in the entry.
func (c *Call) SetAction(a string) { c.setAction(a) }

// SignInFailed records a sign-in that is refused, and why.
func (c *Call) SignInFailed(reason, msg string) { loginFailed(c, reason, msg) }

// RefusedByAddress records a refusal that anybody can cause, once for each
// address in a while.
func (s *Service) RefusedByAddress(c *Call, why string) { s.refusedByAddress(c, why) }

// VisibleProjects are the ids of the projects that the caller sees.
func (s *Service) VisibleProjects(ctx context.Context, c *Call) ([]string, error) {
	ids, err := s.authz.VisibleProjects(ctx, &c.Caller.Principal, authz.ProjectsRead)
	if err != nil {
		return nil, fromAuthz(err)
	}
	return ids, nil
}

// ProjectRole is the role of a project with this name, or the refusal of one
// that does not exist.
func (s *Service) ProjectRole(ctx context.Context, name string) (user.Role, error) {
	return s.assignableRole(ctx, name, true)
}

// CreateViewer creates a user with the role viewer and without a password
// that works, whom SignInKnown can sign in. It returns storage.ErrUsernameTaken
// as it is.
func (s *Service) CreateViewer(ctx context.Context, id, name string) (*user.User, error) {
	u := &user.User{ID: id, Username: name, PasswordHash: user.NoPassword, Role: user.RoleViewer, CreatedAt: time.Now().UTC()}
	return u, s.db.Users().CreateIf(ctx, u, roleCheck(mayOthers))
}

// ConfirmIdentity takes the password of the caller again, or what stands in
// for it, and a code.
func (s *Service) ConfirmIdentity(ctx context.Context, c *Call, p Proof) error {
	return s.confirmIdentity(ctx, c, p)
}

// ConfirmUser is ConfirmIdentity for a change to the account of the user, if
// that is an administrator. It names the user as the target.
func (s *Service) ConfirmUser(ctx context.Context, c *Call, userID string, p Proof) error {
	u, err := s.db.Users().GetByID(ctx, userID)
	if err != nil {
		return userLookup(err, "lookup user")
	}
	if u.ID == storage.SystemUserID {
		return Errorf(apierror.CodeNotFound, "user not found")
	}
	c.setTarget("user", u.ID, u.Username)
	role, err := s.db.Roles().Get(ctx, string(u.Role))
	if err != nil {
		return &Error{Kind: apierror.CodeInternal, Msg: "role lookup", Err: err}
	}
	if noAdministrator(role) == nil {
		return nil
	}
	return s.confirmAdministrator(ctx, c, p, insteadOfOthers)
}

// EndAccess ends the sessions and tokens of the user.
func (s *Service) EndAccess(ctx context.Context, c *Call, userID, reason string) error {
	return s.endAccess(ctx, c, userID, c.Caller.UserID, reason)
}
