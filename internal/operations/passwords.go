package operations

import (
	"context"
	"errors"
	"time"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/settings"
	"github.com/WangYihang/Platypus/internal/storage"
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

// changePassword rotates the caller's password and revokes every other
// session of theirs, so a stolen one does not outlive the change. The
// session the call came with stays signed in. With RevokeTokens the
// caller's personal access tokens are revoked too. The audit row says
// how many of each were revoked.
func (s *Service) changePassword(ctx context.Context, c *Call, req *ChangePasswordRequest) (*Done, error) {
	c.setTarget("user", c.Caller.UserID, c.Caller.Username)
	u, err := s.db.Users().GetByID(ctx, c.Caller.UserID)
	if err != nil {
		return nil, userLookup(err, "lookup user")
	}
	end, err := s.checkOwnPassword(ctx, c, u, req.OldPassword)
	if err != nil {
		return nil, err
	}
	defer end(LoginUnchecked)
	hashed, err := s.hashNewPassword(ctx, req.NewPassword, u.Username)
	end(LoginSucceeded) // both hashes ran in the one turn
	if err != nil {
		return nil, err
	}
	err = s.db.Users().ReplacePasswordHash(ctx, u.ID, u.PasswordHash, hashed)
	if errors.Is(err, storage.ErrPasswordChanged) {
		return nil, Errorf(apierror.CodeConflict, "the password has just been changed: sign in again")
	}
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "update password", Err: err}
	}
	revoked, err := s.revokeOtherSessions(ctx, c, u.ID, "password change")
	c.setMeta("sessions_revoked", revoked)
	if err != nil {
		return nil, err
	}
	if !req.RevokeTokens {
		c.setMeta("tokens_revoked", 0)
		return &Done{}, nil
	}
	pats, err := s.db.AuthTokens().RevokeAllPATsForUser(ctx, u.ID, u.ID, "password change", time.Now().UTC())
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "revoke tokens", Err: err}
	}
	for _, id := range pats {
		s.tokenRevoked(id)
	}
	c.setMeta("tokens_revoked", len(pats))
	return &Done{}, nil
}

// checkOwnPassword checks the password of the signed-in caller u. The returned
// function ends the attempt, after what else needs the turn.
func (s *Service) checkOwnPassword(ctx context.Context, c *Call, u *user.User, password string) (end func(LoginOutcome), err error) {
	// Counted per session or token, not per user, so that sessions do
	// not limit each other.
	end, retryAfter := beginAttempt(ctx, s.passwordThrottle, c.Caller.IP, c.Caller.TokenID)
	if end == nil {
		return nil, &Error{Kind: apierror.CodeRateLimited, Msg: "too many wrong passwords — wait a moment and try again", RetryAfter: retryAfter}
	}
	if !user.VerifyPassword(u.PasswordHash, password) {
		end(LoginFailed)
		// Not apierror.CodeUnauthenticated: the caller is signed in, and clients
		// read a 401 as a lost session.
		return nil, Errorf(apierror.CodeForbidden, "current password is incorrect")
	}
	return end, nil
}
