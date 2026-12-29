package operations

import (
	"context"
	"errors"
	"time"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/confirmation"
)

// An access token outlives the session that made it, so making one, or giving
// one more rights, asks who is there. One answer counts for a few minutes: the
// page gets a receipt for it and sends that along. Nothing else takes a receipt.
// See docs/design/confirm-identity.md.

// ConfirmRequest says once more who calls.
type ConfirmRequest struct{ Proof }

func (*ConfirmRequest) scope() Scope { return Scope{} }

// Confirmed is the receipt of an answer: Caller.Confirmation.
type Confirmed struct {
	Receipt string
	Ends    time.Time
}

func (s *Service) registerConfirm() {
	refusals := authAudit("user.confirm")
	refusals.FailuresOnly = true // what it was for says how the caller confirmed
	s.Confirm = define(s, Spec{
		Name: "confirm_identity", Action: authz.ChangeAccount, Reach: ReachNoHosts, SideEffect: ReadOnly, Audit: refusals,
	}, s.confirm)
}

func (s *Service) confirm(ctx context.Context, c *Call, req *ConfirmRequest) (*Confirmed, error) {
	c.setTarget("user", c.Caller.UserID, c.Caller.Username)
	if err := s.confirmIdentity(ctx, c, req.Proof); err != nil {
		return nil, err
	}
	return s.receipt(c.Caller.TokenID, c.confirmedWith)
}

func (s *Service) receipt(session, with string) (*Confirmed, error) {
	receipt, ends, err := confirmation.New(session, with, s.now())
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "make the receipt", Err: err}
	}
	return &Confirmed{Receipt: receipt, Ends: ends}, nil
}

// justConfirmed gives a new session the receipt for the sign-in itself.
func (s *Service) justConfirmed(in *NewSession, with string) (err error) {
	in.Confirmed, err = s.receipt(in.Session.TokenID, with)
	return err
}

// confirmForTokens refuses a call that does not come with the receipt of its
// session. The answer itself goes to confirm.
func (s *Service) confirmForTokens(c *Call) error {
	with, err := confirmation.Check(c.Caller.Confirmation, c.Caller.TokenID, s.now())
	if errors.Is(err, confirmation.ErrNotValid) {
		c.skipAudit() // a client asks its user now
		return Errorf(apierror.CodeConfirmationRequired,
			"this takes your password or passkey again: send it to /api/v1/account/confirm, and the answer along in %s", confirmation.Header)
	}
	if err != nil {
		return &Error{Kind: apierror.CodeInternal, Msg: "check the receipt", Err: err}
	}
	c.confirmed(with)
	return nil
}
