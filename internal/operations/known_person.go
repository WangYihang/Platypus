package operations

import (
	"context"
	"errors"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/signin"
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
