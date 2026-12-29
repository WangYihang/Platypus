package operations

import (
	"context"
	"errors"
	"time"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/signin"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
)

// What an edition knows of people (internal/signin), in the operations.

// signInError is an error of a hook: a no with this code, or a failure.
func signInError(err error, code apierror.Code) error {
	if err == nil {
		return nil
	}
	if no, ok := errors.AsType[*signin.Refused](err); ok {
		return &Error{Kind: code, Msg: no.Msg, Err: err}
	}
	return &Error{Kind: apierror.CodeInternal, Msg: "check the sign-in", Err: err}
}

// hasAccess refuses a session to somebody without access, whatever they sign
// in with.
func (s *Service) hasAccess(ctx context.Context, c *Call, userID string) error {
	err := signInError(signin.Access(ctx, s.db, userID), apierror.CodeForbidden)
	if err != nil {
		loginFailed(c, "no_access", err.Error())
	}
	return err
}

// confirmProof takes the proof of the caller in place of their password. It
// counts in the session it was given for, so a token has none.
func (s *Service) confirmProof(ctx context.Context, c *Call) error {
	if c.Caller.Token || c.Caller.TokenID == "" {
		return Errorf(apierror.CodeSessionRequired, "an access token cannot confirm who you are like this: sign in")
	}
	err := signin.Confirm(ctx, s.db, c.Caller.UserID, c.Caller.TokenID, c.Caller.SignInProof)
	if err == nil {
		c.setMeta("confirmed_with", "sign_in")
	}
	return signInError(err, apierror.CodeConfirmationRequired)
}

// beforeUserChange has the write with ctx ask in its transaction, after what
// ctx asks already, whether the user may get the role to or, if that is empty,
// be deleted.
func beforeUserChange(ctx context.Context, userID string, to user.Role) context.Context {
	if !signin.UserChanges() {
		return ctx
	}
	return storage.AlsoWriteCheck(ctx, func(ctx context.Context, w *storage.WriteReader) error {
		return signInError(signin.UserChange(ctx, w, userID, to), apierror.CodeConflict)
	})
}

// KnownPerson is a user whom an edition has identified itself.
type KnownPerson struct {
	UserID string
	// Code is that of the second factor, "" until it is asked for.
	Code string
	// FactorDone: the second factor was asked for elsewhere, so not here. The
	// edition remembers that of the session, for signin.Hooks.FactorDone.
	FactorDone bool
	// Before, if set, runs right before the session is made. An error of it
	// ends the sign-in.
	Before func(context.Context) error
}

// SignInKnown signs p in, in an operation with the action authz.Public. All but
// the password is as in a sign-in with one: the second factor, whether one must
// be set up, the access, and what is recorded. A *SecondFactorRefused asks for
// a code.
func (s *Service) SignInKnown(ctx context.Context, c *Call, p KnownPerson) (*NewSession, error) {
	u, err := s.db.Users().GetByID(ctx, p.UserID)
	if err != nil {
		return nil, userLookup(err, "lookup user")
	}
	if u.ID == storage.SystemUserID {
		return nil, Errorf(apierror.CodeNotFound, "user not found")
	}
	c.setTarget("user", u.ID, u.Username)
	c.setMeta("username", u.Username)
	before, err := s.secondFactorOf(ctx, u.ID)
	if err != nil {
		return nil, err
	}
	var factor *usedFactor
	var mustSetUp bool
	if !p.FactorDone {
		if factor, mustSetUp, err = s.loginFactor(ctx, c, u, before, p.Code); err != nil {
			return nil, err
		}
	}
	if p.Before != nil {
		if err := p.Before(ctx); err != nil {
			return nil, err
		}
	}
	out, err := s.sessionAfter(ctx, c, u, before, nil)
	if err != nil {
		return nil, err
	}
	s.noteSignIn(ctx, u.ID, "", "", time.Now())
	c.setActorUser(u.ID)
	if factor != nil {
		c.setMeta("second_factor", factor.Method)
	}
	out.Factor, out.MustSetUp = factor, mustSetUp
	return out, nil
}
