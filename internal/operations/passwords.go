package operations

import (
	"context"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/settings"
	"github.com/WangYihang/Platypus/internal/user"
)

// minPasswordLength is the fewest characters of a new password.
func (s *Service) minPasswordLength(ctx context.Context) (int, error) {
	n, err := settings.MinPasswordLength(ctx, s.db)
	if err != nil {
		return 0, &Error{Kind: apierror.CodeInternal, Msg: "read the shortest password", Err: err}
	}
	return n, nil
}

// hashNewPassword is the hash of a password that username is to get. An error
// says for people why it cannot be that one.
func (s *Service) hashNewPassword(ctx context.Context, plain, username string) (string, error) {
	shortest, err := s.minPasswordLength(ctx)
	if err != nil {
		return "", err
	}
	if err := user.CheckNewPassword(plain, username, shortest); err != nil {
		return "", Errorf(apierror.CodeInvalidArgument, "%s", err.Error())
	}
	hash, err := user.HashPassword(plain)
	if err != nil {
		return "", &Error{Kind: apierror.CodeInternal, Msg: "hash the password", Err: err}
	}
	return hash, nil
}
