package operations

import (
	"context"
	"errors"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/secondfactor"
	"github.com/WangYihang/Platypus/internal/signin"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
)

// What would give the thief of a session everything takes the password of the
// account again, and a code if it has a second factor: a backup of the server,
// a change to who is an administrator or to the account of one, and to one's
// own second factor. See docs/design/second-factor.md.

// Proof says once more who calls. It is never recorded.
type Proof struct {
	AccountPassword string `json:"-"`
	Code            string `json:"-"`
	// Passkey is the answer of the browser to ConfirmOptions, in place of both.
	Passkey []byte `json:"-"`
}

// confirmIdentity refuses a signed-in caller without the right proof. The
// password comes first: a wrong one uses up no code.
func (s *Service) confirmIdentity(ctx context.Context, c *Call, p Proof) error {
	if len(p.Passkey) > 0 {
		return s.confirmPasskey(ctx, c, p.Passkey)
	}
	if err := s.confirmPassword(ctx, c, p.AccountPassword); err != nil {
		return err
	}
	f, err := s.secondFactorOf(ctx, c.Caller.UserID)
	if err != nil || f == nil {
		return err
	}
	return s.confirmCode(ctx, c, f, p.Code, nil)
}

func passwordAnd(factor string) string {
	if factor == FactorRecoveryCode {
		return "password_and_recovery_code"
	}
	return "password_and_code"
}

// confirmed notes by what the caller has just confirmed who they are.
func (c *Call) confirmed(with string) {
	c.confirmedWith = with
	c.setMeta("confirmed_with", with)
}

// changeOwnFactor is confirmIdentity for a change of the second factor, which
// the caller has. The change is stored with the use of the code, or neither.
func (s *Service) changeOwnFactor(ctx context.Context, c *Call, p Proof, change func(*storage.SecondFactorTx) error) error {
	f, err := s.secondFactorOf(ctx, c.Caller.UserID)
	if err != nil {
		return err
	}
	if f == nil {
		return Errorf(apierror.CodeConflict, "there is no second factor")
	}
	if len(p.Passkey) > 0 {
		if err := s.confirmPasskey(ctx, c, p.Passkey); err != nil {
			return err
		}
		return s.changeFactor(ctx, c.Caller.UserID, func(t *storage.SecondFactorTx) error {
			if t.Current == nil { // turned off in another tab since
				return Errorf(apierror.CodeConflict, "there is no second factor")
			}
			return change(t)
		})
	}
	if err := s.confirmPassword(ctx, c, p.AccountPassword); err != nil {
		return err
	}
	return s.confirmCode(ctx, c, f, p.Code, change)
}

func (s *Service) confirmPassword(ctx context.Context, c *Call, password string) error {
	if signin.Confirms() && c.Caller.SignInProof != "" {
		return s.confirmProof(ctx, c)
	}
	if password == "" {
		c.skipAudit() // a client asks its user now
		return Errorf(apierror.CodeConfirmationRequired, "this takes the password of your account again (account_password)")
	}
	u, err := s.db.Users().GetByID(ctx, c.Caller.UserID)
	if err != nil {
		return userLookup(err, "lookup user")
	}
	end, err := s.checkOwnPassword(ctx, c, u, password)
	if KindOf(err) == apierror.CodeForbidden {
		return Errorf(apierror.CodeConfirmationRequired, "%s", err.Error())
	}
	if err != nil {
		return err
	}
	end(LoginSucceeded)
	c.confirmed("password")
	return nil
}

// confirmCode takes a code of f, the second factor of the caller. change is as
// for useCode.
func (s *Service) confirmCode(ctx context.Context, c *Call, f *storage.SecondFactor, code string, change func(*storage.SecondFactorTx) error) error {
	if code == "" {
		c.skipAudit()
		return refuseCode(apierror.CodeConfirmationRequired, CodeMissing, "this takes a code of your second factor too (code)", f)
	}
	used, err := s.useCode(ctx, c.Caller.UserID, code, apierror.CodeConfirmationRequired, change)
	if err != nil {
		return err
	}
	if c.confirmedWith == "password" {
		c.confirmed(passwordAnd(used.Method))
	} else {
		c.confirmed(c.confirmedWith + "_and_code") // of an edition
	}
	return nil
}

// confirmAdministrator is confirmIdentity for a change to who is an
// administrator, or to the account of one. No token may do it; instead is the way left to a program.
func (s *Service) confirmAdministrator(ctx context.Context, c *Call, p Proof, instead string) error {
	if c.Caller.Token || c.Caller.Grant != nil {
		return Errorf(apierror.CodeSessionRequired, "an access token cannot do this to an administrator: %s", instead)
	}
	return s.confirmIdentity(ctx, c, p)
}

const (
	insteadOfRole   = "sign in, or to make one run platypus-server user make-admin NAME on the server"
	insteadOfReset  = "sign in, or run platypus-server user set-password NAME on the server"
	insteadOfEdit   = "somebody on this server has the role, so sign in to change its admin permissions"
	insteadOfOthers = "sign in to do this under Admin → Users"
)

var errUnconfirmed = errors.New("operations: this changes an administrator")

// noAdministrator refuses the role of one.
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

// withConfirmation runs change, and once more with the proof if it is about an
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
