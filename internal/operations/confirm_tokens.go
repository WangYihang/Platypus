package operations

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/confirmation"
)

// An access token outlives the session that made it, so making one, or giving
// one more rights, asks who is there. So does silencing a channel that tells of
// accounts and rights, and giving somebody access (confirm_people.go). One answer counts for a few minutes: the page gets a
// receipt for it and sends that along. Nothing else takes a receipt.
// See docs/design/confirm-identity.md.

// ConfirmRequest says once more who calls.
type ConfirmRequest struct {
	Proof
	// For is what the client wants to do then, one of ConfirmFor or "". It is
	// only for the activity log: the receipt is the same.
	For string
}

// ConfirmFor lists what a client may say that it confirms for.
var ConfirmFor = []string{"new_token", "new_secret", "wider_token", "cli_code", "terminal_code", "channel",
	"new_user", "invitation", "new_password", "rights", "second_factor"}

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
	if req.For != "" {
		if !slices.Contains(ConfirmFor, req.For) {
			return nil, Errorf(apierror.CodeInvalidArgument, "for must be one of %s", strings.Join(ConfirmFor, ", "))
		}
		c.setMeta("for", req.For)
	}
	// Before the check, so that a change in between ends the receipt.
	of, err := s.receiptOf(ctx, c.Caller.TokenID, c.Caller.UserID)
	if err != nil {
		return nil, err
	}
	if err := s.confirmIdentity(ctx, c, req.Proof); err != nil {
		return nil, err
	}
	return s.receipt(of, c.confirmedWith)
}

func (s *Service) receiptOf(ctx context.Context, session, userID string) (confirmation.Of, error) {
	state, err := s.db.Users().ProofState(ctx, userID)
	if err != nil {
		return confirmation.Of{}, &Error{Kind: apierror.CodeInternal, Msg: "read how the user signs in", Err: err}
	}
	return confirmation.Of{Session: session, State: state}, nil
}

func (s *Service) receipt(of confirmation.Of, with string) (*Confirmed, error) {
	receipt, ends, err := confirmation.New(of, with, s.now())
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "make the receipt", Err: err}
	}
	return &Confirmed{Receipt: receipt, Ends: ends}, nil
}

// justConfirmed gives a new session the receipt for the sign-in itself.
func (s *Service) justConfirmed(ctx context.Context, in *NewSession, with string) error {
	of, err := s.receiptOf(ctx, in.Session.TokenID, in.Session.UserID)
	if err != nil {
		return err
	}
	in.Confirmed, err = s.receipt(of, with)
	return err
}

// takeReceipt refuses a call that does not come with the receipt of its
// session. The answer itself goes to confirm.
func (s *Service) takeReceipt(ctx context.Context, c *Call) error {
	with, err := s.checkReceipt(ctx, c)
	if errors.Is(err, confirmation.ErrNotValid) {
		c.skipAudit() // a client asks its user now
		return errReceiptWanted()
	}
	if err != nil {
		return err
	}
	c.confirmed(with)
	return nil
}

// checkReceipt is how the caller confirmed, or confirmation.ErrNotValid.
func (s *Service) checkReceipt(ctx context.Context, c *Call) (string, error) {
	of, err := s.receiptOf(ctx, c.Caller.TokenID, c.Caller.UserID)
	if err != nil {
		return "", err
	}
	with, err := confirmation.Check(c.Caller.Confirmation, of, s.now())
	if err != nil && !errors.Is(err, confirmation.ErrNotValid) {
		return "", &Error{Kind: apierror.CodeInternal, Msg: "check the receipt", Err: err}
	}
	return with, err
}
