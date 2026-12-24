package operations

import (
	"context"
	"errors"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/secondfactor"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
)

// What would give the thief of a session everything takes the password of the
// account again, and a code if it has a second factor: a backup of the server,
// and what makes or takes over an administrator. See docs/design/second-factor.md.

// Proof says once more who calls. It is never recorded.
type Proof struct {
	AccountPassword string `json:"-"`
	Code            string `json:"-"`
}

// confirmIdentity refuses a signed-in caller without the right proof.
func (s *Service) confirmIdentity(ctx context.Context, c *Call, p Proof) error {
	if p.AccountPassword == "" {
		c.skipAudit() // a client asks its user now
		return Errorf(apierror.CodeConfirmationRequired, "this takes the password of your account again (account_password)")
	}
	u, err := s.db.Users().GetByID(ctx, c.Caller.UserID)
	if err != nil {
		return userLookup(err, "lookup user")
	}
	end, err := s.checkOwnPassword(ctx, c, u, p.AccountPassword)
	if KindOf(err) == apierror.CodeForbidden {
		return Errorf(apierror.CodeConfirmationRequired, "%s", err.Error())
	}
	if err != nil {
		return err
	}
	end(LoginSucceeded)
	f, err := s.secondFactorOf(ctx, u.ID)
	if err != nil || f == nil {
		return err
	}
	if p.Code == "" {
		c.skipAudit()
		return refuseCode(apierror.CodeConfirmationRequired, CodeMissing, "this takes a code of your second factor too (code)", f)
	}
	_, err = s.useCode(ctx, u.ID, p.Code, apierror.CodeConfirmationRequired, nil)
	return err
}

// confirmAdministrator is confirmIdentity for what makes or takes over an
// administrator. No token may do it; instead is the way left to a program.
func (s *Service) confirmAdministrator(ctx context.Context, c *Call, p Proof, instead string) error {
	if c.Caller.Token || c.Caller.Grant != nil {
		return Errorf(apierror.CodeSessionRequired, "an access token cannot do this to an administrator: %s", instead)
	}
	return s.confirmIdentity(ctx, c, p)
}

const (
	insteadOfRole     = "sign in, or run platypus-server user make-admin NAME on the server"
	insteadOfPassword = "sign in, or run platypus-server user set-password NAME on the server"
	insteadOfEdit     = "somebody on this server has the role, so sign in to add admin permissions"
)

var errUnconfirmed = errors.New("operations: this makes an administrator")

// noAdministrator refuses a role that makes one.
func noAdministrator(role *storage.Role) error {
	if secondfactor.Administrator(user.Role(role.Slug), role.Permissions) {
		return errUnconfirmed
	}
	return nil
}

func roleCheck(confirmed bool) storage.RoleCheck {
	if confirmed {
		return nil
	}
	return noAdministrator
}

// withConfirmation runs change, and once more with the proof if it makes an
// administrator. The storage decides that in the transaction of the change, so
// that a change of the role in between cannot slip through.
func (s *Service) withConfirmation(ctx context.Context, c *Call, p Proof, instead string, change func(confirmed bool) error) error {
	err := change(false)
	if !errors.Is(err, errUnconfirmed) {
		return err
	}
	if err := s.confirmAdministrator(ctx, c, p, instead); err != nil {
		return err
	}
	return change(true)
}

// isAdministrator is about a user as the setting auth.require_second_factor
// means it.
func (s *Service) isAdministrator(ctx context.Context, u *user.User) (bool, error) {
	perms, err := s.rolePermissions(ctx, string(u.Role))
	return secondfactor.Administrator(u.Role, perms), err
}
