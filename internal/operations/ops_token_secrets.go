package operations

import (
	"context"
	"errors"
	"time"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/optoken"
	"github.com/WangYihang/Platypus/internal/storage"
)

// A new secret for a personal access token, whose id, limits and end stay.
// The old one works for a while, so that a script can be changed without a
// break; never more than two work.

// How long the old secret works.
const (
	DefaultOldSecretLife = 24 * time.Hour
	MaxOldSecretLife     = 7 * 24 * time.Hour
)

// NewPATSecretRequest gives one of the caller's tokens a new secret.
type NewPATSecretRequest struct {
	TokenID string
	// OldSeconds is how long the secret of now works on: nil is the default, 0
	// ends it at once.
	OldSeconds *int64
}

func (r *NewPATSecretRequest) scope() Scope {
	return Scope{Personal: &ObjectRef{Kind: PersonalPAT, ID: r.TokenID}}
}

func (s *Service) registerTokenSecrets() {
	s.NewPATSecret = define(s, Spec{
		Name: "new_pat_secret", Action: authz.ChangeAccount, SideEffect: Destructive, Audit: patAudit("pat.new_secret"),
	}, s.newPATSecret)
	s.EndOldPATSecret = define(s, Spec{
		Name: "end_old_pat_secret", Action: authz.ChangeAccount, SideEffect: Destructive, Audit: patAudit("pat.end_old_secret"),
	}, s.endOldPATSecret)
}

func oldSecretLife(seconds *int64) (time.Duration, error) {
	if seconds == nil {
		return DefaultOldSecretLife, nil
	}
	if *seconds < 0 || *seconds > int64(MaxOldSecretLife/time.Second) {
		return 0, Errorf(apierror.CodeInvalidArgument, "the old secret can work for 0 to %d seconds", int64(MaxOldSecretLife/time.Second))
	}
	return time.Duration(*seconds) * time.Second, nil
}

func (s *Service) newPATSecret(ctx context.Context, c *Call, req *NewPATSecretRequest) (*NewPAT, error) {
	c.setTarget("user_pat", req.TokenID, req.TokenID)
	life, err := oldSecretLife(req.OldSeconds)
	if err != nil {
		return nil, err
	}
	_, hash, plaintext, err := optoken.NewSecret(req.TokenID)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "generate secret", Err: err}
	}
	until := time.Now().Add(life).UTC()
	c.setMeta("old_secret_until", until)
	err = s.db.AuthTokens().NewPATSecret(ctx, req.TokenID, hash, until, patUsable)
	var refused *Error
	switch {
	case errors.As(err, &refused):
		return nil, err
	case errors.Is(err, storage.ErrNotFound):
		return nil, Errorf(apierror.CodeNotFound, "token not found")
	case err != nil:
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "store secret", Err: err}
	}
	s.tokenRevoked(req.TokenID) // what was cached of it, and what it has open
	pat, err := s.db.AuthTokens().GetPAT(ctx, req.TokenID)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "read pat", Err: err}
	}
	rows, err := s.patRows(ctx, pat)
	if err != nil {
		return nil, err
	}
	return &NewPAT{Token: plaintext, PAT: rows[0]}, nil
}

// endOldPATSecret is also fine when no old secret works.
func (s *Service) endOldPATSecret(ctx context.Context, c *Call, req *PATRequest) (*Done, error) {
	c.setTarget("user_pat", req.TokenID, req.TokenID)
	if err := s.db.AuthTokens().EndOldPATSecret(ctx, req.TokenID, time.Now()); err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "end the old secret", Err: err}
	}
	s.tokenRevoked(req.TokenID)
	return &Done{}, nil
}
