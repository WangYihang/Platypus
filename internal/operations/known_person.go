package operations

import (
	"context"
	"errors"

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
