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

// A new secret for a personal access token, whose id and limits stay; its
// end does too, unless the owner chooses another.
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
	// Days is how long the token works from now on, with the bounds of a new
	// one: nil keeps its end.
	Days *int
}

func (r *NewPATSecretRequest) scope() Scope {
	return Scope{Personal: &ObjectRef{Kind: PersonalPAT, ID: r.TokenID}}
}

func (s *Service) registerTokenSecrets() {
	s.NewPATSecret = define(s, Spec{
		Name: "new_pat_secret", Action: authz.ChangeAccount, Reach: ReachNoHosts, SideEffect: Destructive, Audit: patAudit("pat.new_secret"),
	}, s.newPATSecret)
	s.EndOldPATSecret = define(s, Spec{
		Name: "end_old_pat_secret", Action: authz.ChangeAccount, Reach: ReachNoHosts, SideEffect: Destructive, Audit: patAudit("pat.end_old_secret"),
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

// newEnd is the end that days from now gives a token; zero keeps the one it has.
func newEnd(days *int, now time.Time) (time.Time, error) {
	const most = int(MaxPATTTL / (24 * time.Hour))
	switch {
	case days == nil:
		return time.Time{}, nil
	case *days < 1 || *days > most:
		return time.Time{}, Errorf(apierror.CodeInvalidArgument, "expires_in_days can be 1 to %d", most)
	}
	return now.Add(time.Duration(*days) * 24 * time.Hour).UTC(), nil
}

// mayGetEnd refuses a new end for a token without permissions: a server of
// v2.2.0 that is put back would let it do all that its owner can.
func mayGetEnd(p *storage.PAT) error {
	if err := patUsable(p); err != nil || len(p.Scopes) > 0 {
		return err
	}
	return Errorf(apierror.CodeConflict, "a token without permissions gets no new end: give it permissions first, or revoke it; without expires_in_days it can get a new secret")
}

func (s *Service) newPATSecret(ctx context.Context, c *Call, req *NewPATSecretRequest) (*NewPAT, error) {
	c.setTarget("user_pat", req.TokenID, req.TokenID)
	life, err := oldSecretLife(req.OldSeconds)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	end, err := newEnd(req.Days, now)
	if err != nil {
		return nil, err
	}
	usable := patUsable
	if !end.IsZero() {
		usable = mayGetEnd
	}
	was, _ := c.Object.(*storage.PAT)
	if err := usable(was); err != nil {
		return nil, err
	}
	if err := s.takeReceipt(ctx, c); err != nil {
		return nil, err
	}
	var oldUntil time.Time
	if life > 0 {
		oldUntil = now.Add(life)
	}
	_, hash, plaintext, err := optoken.NewSecret(req.TokenID)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "generate secret", Err: err}
	}
	err = s.db.AuthTokens().NewPATSecret(ctx, req.TokenID, storage.NewSecret{Hash: hash, OldUntil: oldUntil, End: end}, usable)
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
	if life > 0 {
		c.setMeta("old_secret_until", pat.Old.Until)
	}
	if !end.IsZero() {
		c.setMeta("expires_at", pat.ExpiresAt)
	}
	s.tellToken(ctx, c, pat, storage.EventAccount{Changed: true, NewSecret: true})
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
