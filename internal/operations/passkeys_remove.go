package operations

import (
	"context"
	"errors"
	"time"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/storage"
)

// Renaming and removing passkeys, the own ones and those of somebody else.

func (s *Service) renamePasskey(ctx context.Context, c *Call, req *RenamePasskeyRequest) (*Done, error) {
	name, err := passkeyName(req.Name)
	if err != nil {
		return nil, err
	}
	p, err := s.ownPasskey(ctx, c, req.ID)
	if err != nil {
		return nil, err
	}
	c.setMeta("name", name)
	err = s.db.Passkeys().Rename(ctx, p.UserID, p.ID, name)
	if errors.Is(err, storage.ErrNotFound) {
		return nil, errNoPasskey()
	}
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "rename the passkey", Err: err}
	}
	return &Done{}, nil
}

// removePasskey also ends the sessions made with it, and what they gave: the
// device may be lost.
func (s *Service) removePasskey(ctx context.Context, c *Call, req *RemovePasskeyRequest) (*Done, error) {
	p, err := s.ownPasskey(ctx, c, req.ID)
	if err != nil {
		return nil, err
	}
	if err := s.confirmIdentity(ctx, c, req.Proof); err != nil {
		return nil, err
	}
	ended, err := s.db.Passkeys().Remove(ctx, p.UserID, p.ID, c.Caller.TokenID, s.now())
	if errors.Is(err, storage.ErrNotFound) {
		return nil, errNoPasskey()
	}
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "remove the passkey", Err: err}
	}
	for _, id := range ended {
		s.tokenRevoked(id)
	}
	c.setMeta("sessions_revoked", len(ended))
	return &Done{}, nil
}

func errOwnPasskeys() error {
	return Errorf(apierror.CodeConflict, "remove your own passkeys on your account page")
}

// removePasskeys is removeSecondFactor for the passkeys of somebody else.
func (s *Service) removePasskeys(ctx context.Context, c *Call, req *RemovePasskeysRequest) (*Done, error) {
	c.setTarget("user", req.UserID, req.UserID)
	u, err := s.db.Users().GetByID(ctx, req.UserID)
	if err != nil {
		return nil, userLookup(err, "lookup user")
	}
	c.setTarget("user", u.ID, u.Username)
	if u.ID == c.Caller.UserID {
		return nil, errOwnPasskeys()
	}
	var removed int64
	err = s.withConfirmation(ctx, c, req.Proof, insteadOfOthers, func(confirmed bool) (err error) {
		removed, err = s.db.Passkeys().RemoveAll(ctx, u.ID, roleCheck(confirmed))
		return err
	})
	if _, refused := errors.AsType[*Error](err); refused {
		return nil, err
	}
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "remove the passkeys", Err: err}
	}
	c.setMeta("passkeys", removed)
	if removed > 0 {
		s.tellRemoved(ctx, c, u, "", storage.RemovedPasskeys)
	}
	n, err := s.db.AuthTokens().RevokeAllSessionsForUser(ctx, u.ID, c.Caller.UserID, "passkeys removed", time.Now().UTC())
	s.userChanged(u.ID)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "revoke sessions", Err: err}
	}
	c.setMeta("sessions_revoked", n)
	return &Done{}, nil
}
