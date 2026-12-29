package operations

import (
	"context"
	"errors"
	"time"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/storage"
)

// The sessions of a user.

// revokeOtherSessions ends the sessions of a user but the one the call came
// with, and returns how many.
func (s *Service) revokeOtherSessions(ctx context.Context, c *Call, userID, reason string) (int, error) {
	revoked, err := s.revokeListedSessions(ctx, c, userID, reason)
	if err != nil {
		return revoked, err
	}
	// Again for a sign-in that one of them gave after the list was read.
	more, err := s.revokeListedSessions(ctx, c, userID, reason)
	return revoked + more, err
}

func (s *Service) revokeListedSessions(ctx context.Context, c *Call, userID, reason string) (int, error) {
	sessions, err := s.db.AuthTokens().ListSessionsForUser(ctx, userID)
	if err != nil {
		return 0, &Error{Kind: apierror.CodeInternal, Msg: "list sessions", Err: err}
	}
	revoked := 0
	for _, sess := range sessions {
		if sess.TokenID == c.Caller.TokenID {
			continue
		}
		if rerr := s.db.AuthTokens().Revoke(ctx, sess.TokenID, userID, reason, time.Now().UTC()); rerr != nil && !errors.Is(rerr, storage.ErrNotFound) {
			err = &Error{Kind: apierror.CodeInternal, Msg: "revoke sessions", Err: rerr}
			continue
		}
		revoked++
		s.tokenRevoked(sess.TokenID)
	}
	return revoked, err
}

func (s *Service) listAuthSessions(ctx context.Context, c *Call, _ *AuthRequest) (*AuthSessions, error) {
	if c.Caller.Limited() { // they are of the account, not of its projects
		return nil, Errorf(apierror.CodeSessionRequired, "a token for chosen projects cannot list the sessions of its owner: sign in to do this")
	}
	sessions, err := s.db.AuthTokens().ListSessionsForUser(ctx, c.Caller.UserID)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "list sessions", Err: err}
	}
	return &AuthSessions{Sessions: sessions, Current: c.Caller.TokenID}, nil
}

func (s *Service) revokeAuthSession(ctx context.Context, c *Call, req *AuthSessionRequest) (*Done, error) {
	c.setTarget("auth_session", req.SessionID, "")
	_ = s.db.AuthTokens().Revoke(ctx, req.SessionID, c.Caller.UserID, "user revoked", time.Now().UTC())
	s.tokenRevoked(req.SessionID)
	return &Done{}, nil
}
