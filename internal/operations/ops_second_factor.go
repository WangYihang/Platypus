package operations

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/cryptobox"
	"github.com/WangYihang/Platypus/internal/secondfactor"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
)

// The caller's own second factor. All of it takes a browser session
// (authz.ManageSecondFactor), and changing it the password and a current code,
// so that a stolen session is not enough. See docs/design/second-factor.md.

// SecondFactorStatus is the caller's second factor.
type SecondFactorStatus struct {
	Enabled bool `json:"enabled"`
	// CreatedAt is when it was set up.
	CreatedAt         *time.Time `json:"created_at,omitempty"`
	RecoveryCodesLeft int        `json:"recovery_codes_left"`
	// Required: the server asks for one, so it cannot be turned off.
	Required bool `json:"required"`
}

// NewSecondFactorRequest makes a secret. Host is the name of this server in
// the app.
type NewSecondFactorRequest struct {
	Host string
}

func (*NewSecondFactorRequest) scope() Scope { return Scope{} }

// NewSecondFactor is a secret that is not stored yet.
type NewSecondFactor struct {
	Secret string `json:"secret"`
	// URI is what the QR code holds.
	URI string `json:"uri"`
}

// SetSecondFactorRequest turns the second factor on or changes the app.
type SetSecondFactorRequest struct {
	Secret string
	// Code is the first one of the new app.
	Code string
	// Proof has a code, of the old app or a recovery code, for another app.
	Proof Proof
}

func (*SetSecondFactorRequest) scope() Scope { return Scope{} }

// ChangeSecondFactorRequest changes the one that the caller has.
type ChangeSecondFactorRequest struct{ Proof }

func (*ChangeSecondFactorRequest) scope() Scope { return Scope{} }

// RecoveryCodes are just made; they leave the server only here.
type RecoveryCodes struct {
	Codes []string `json:"recovery_codes"`
}

func (s *Service) registerSecondFactor() {
	own := func(name string, effect SideEffect, audit string) Spec {
		spec := Spec{Name: name, Action: authz.ManageSecondFactor, Reach: ReachNoHosts, SideEffect: effect}
		if audit != "" {
			spec.Audit = authAudit(audit)
		}
		return spec
	}
	s.GetSecondFactor = define(s, own("get_second_factor", ReadOnly, ""), s.getSecondFactor)
	s.NewSecondFactor = define(s, own("new_second_factor", ReadOnly, ""), s.newSecondFactor)
	s.SetSecondFactor = define(s, own("set_second_factor", Destructive, "user.second_factor_on"), s.setSecondFactor)
	s.NewRecoveryCodes = define(s, own("new_recovery_codes", Destructive, "user.recovery_codes_new"), s.newRecoveryCodes)
	s.TurnOffSecondFactor = define(s, own("turn_off_second_factor", Destructive, "user.second_factor_off"), s.turnOffSecondFactor)
}

// secondFactorOf is the second factor of a user, or nil.
func (s *Service) secondFactorOf(ctx context.Context, userID string) (*storage.SecondFactor, error) {
	f, err := s.db.SecondFactors().Get(ctx, userID)
	if errors.Is(err, storage.ErrNotFound) {
		return nil, nil //nolint:nilnil // having none is no error
	}
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "read the second factor", Err: err}
	}
	return f, nil
}

// mustHaveSecondFactor asks the rule of the server (Deps.SecondFactorRequired).
func (s *Service) mustHaveSecondFactor(ctx context.Context, u *user.User) (bool, error) {
	if s.secondFactorRequired == nil {
		return false, nil
	}
	yes, err := s.secondFactorRequired(ctx, u)
	if err != nil {
		return false, &Error{Kind: apierror.CodeInternal, Msg: "read who needs a second factor", Err: err}
	}
	return yes, nil
}

// self is the caller as a user.
func (s *Service) self(ctx context.Context, c *Call) (*user.User, error) {
	u, err := s.db.Users().GetByID(ctx, c.Caller.UserID)
	if err != nil {
		return nil, userLookup(err, "lookup user")
	}
	c.setTarget("user", u.ID, u.Username)
	return u, nil
}

func (s *Service) getSecondFactor(ctx context.Context, c *Call, _ *AuthRequest) (*SecondFactorStatus, error) {
	u, err := s.self(ctx, c)
	if err != nil {
		return nil, err
	}
	out := &SecondFactorStatus{}
	if out.Required, err = s.mustHaveSecondFactor(ctx, u); err != nil {
		return nil, err
	}
	f, err := s.secondFactorOf(ctx, u.ID)
	if err != nil || f == nil {
		return out, err
	}
	out.Enabled, out.CreatedAt, out.RecoveryCodesLeft = true, &f.CreatedAt, f.RecoveryCodes
	return out, nil
}

// canStoreSecondFactor refuses while a secret could not be kept, or an older
// replica would not ask for it.
func (s *Service) canStoreSecondFactor(ctx context.Context) error {
	if err := cryptobox.Check(); err != nil {
		return &Error{Kind: apierror.CodeNotConfigured, Msg: "the server has no key-encryption key (PLATYPUS_CA_KEK) to keep the secret with", Err: err}
	}
	if !s.db.FormatReady(ctx, storage.FormatSecondFactor) {
		return Errorf(apierror.CodeConflict, "a server of an older version is still running: try again after the upgrade")
	}
	return nil
}

func (s *Service) newSecondFactor(ctx context.Context, c *Call, req *NewSecondFactorRequest) (*NewSecondFactor, error) {
	u, err := s.self(ctx, c)
	if err != nil {
		return nil, err
	}
	if err := s.canStoreSecondFactor(ctx); err != nil {
		return nil, err
	}
	issuer := "Platypus"
	if req.Host != "" {
		issuer += " (" + req.Host + ")"
	}
	secret := secondfactor.NewSecret()
	return &NewSecondFactor{Secret: secret, URI: secondfactor.URI(secret, issuer, u.Username)}, nil
}

func (s *Service) setSecondFactor(ctx context.Context, c *Call, req *SetSecondFactorRequest) (*RecoveryCodes, error) {
	u, err := s.self(ctx, c)
	if err != nil {
		return nil, err
	}
	if err := s.canStoreSecondFactor(ctx); err != nil {
		return nil, err
	}
	// First, so that a typing error does not use up the current code.
	step, err := firstCode(req.Secret, req.Code, time.Now())
	if err != nil {
		return nil, err
	}
	old, err := s.secondFactorOf(ctx, u.ID)
	if err != nil {
		return nil, err
	}
	codes, hashes := secondfactor.NewRecoveryCodes()
	set := func(t *storage.SecondFactorTx) error { return t.Set(req.Secret, step, hashes, time.Now()) }
	if old != nil {
		c.setAction("user.second_factor_changed")
		err = s.changeOwnFactor(ctx, c, req.Proof, set)
	} else {
		err = s.firstSecondFactor(ctx, c, u.ID, req.Proof, set)
	}
	if err != nil {
		return nil, err
	}
	if err := s.secondFactorChanged(ctx, c, u.ID, "second factor set up"); err != nil {
		return nil, err
	}
	return &RecoveryCodes{Codes: codes}, nil
}

// firstCode returns the step of the first code of a new app.
func firstCode(secretText, code string, now time.Time) (int64, error) {
	secret, err := secondfactor.ParseSecret(secretText)
	if err != nil {
		return 0, Errorf(apierror.CodeInvalidArgument, "%s", err.Error())
	}
	digits, _ := secondfactor.IsAppCode(code)
	if step, ok := secondfactor.Match(secret, digits, now); ok {
		return step, nil
	}
	msg := "wrong code: is this the entry you just added?"
	diff, found := secondfactor.ClockDifference(secret, digits, now)
	if found {
		msg = fmt.Sprintf("the clocks of the phone and the server differ by about %s", diff.Abs())
	}
	return 0, &Error{Kind: apierror.CodeInvalidArgument, Msg: msg, Err: &SecondFactorRefused{
		Reason: CodeNewWrong, Methods: []string{}, ServerTime: now.UTC(), ClockDifference: diff,
	}}
}

// firstSecondFactor stores one for a user who has none, for their password.
func (s *Service) firstSecondFactor(ctx context.Context, c *Call, userID string, p Proof, set func(*storage.SecondFactorTx) error) error {
	// It has no code to ask for.
	if err := s.confirmIdentity(ctx, c, p); err != nil {
		return err
	}
	return s.changeFactor(ctx, userID, func(t *storage.SecondFactorTx) error {
		if t.Current != nil { // set up in another tab since
			return Errorf(apierror.CodeConflict, "there is a second factor already")
		}
		return set(t)
	})
}

// changeFactor is SecondFactorRepo.Change with the errors of an operation.
func (s *Service) changeFactor(ctx context.Context, userID string, change func(*storage.SecondFactorTx) error) error {
	err := s.db.SecondFactors().Change(ctx, userID, change)
	var known *Error
	if err != nil && !errors.As(err, &known) {
		return &Error{Kind: apierror.CodeInternal, Msg: "store the second factor", Err: err}
	}
	return err
}

// secondFactorChanged ends the other sessions of the user, which were made
// without the new factor or with a phone that is gone. Tokens stay.
func (s *Service) secondFactorChanged(ctx context.Context, c *Call, userID, reason string) error {
	n, err := s.revokeOtherSessions(ctx, c, userID, reason)
	c.setMeta("sessions_revoked", n)
	s.userChanged(userID) // this session may go on without setting one up
	return err
}

func (s *Service) newRecoveryCodes(ctx context.Context, c *Call, req *ChangeSecondFactorRequest) (*RecoveryCodes, error) {
	if _, err := s.self(ctx, c); err != nil {
		return nil, err
	}
	codes, hashes := secondfactor.NewRecoveryCodes()
	err := s.changeOwnFactor(ctx, c, req.Proof, func(t *storage.SecondFactorTx) error {
		return t.SetRecoveryCodes(hashes)
	})
	if err != nil {
		return nil, err
	}
	return &RecoveryCodes{Codes: codes}, nil
}

func (s *Service) turnOffSecondFactor(ctx context.Context, c *Call, req *ChangeSecondFactorRequest) (*Done, error) {
	u, err := s.self(ctx, c)
	if err != nil {
		return nil, err
	}
	required, err := s.mustHaveSecondFactor(ctx, u)
	if err != nil {
		return nil, err
	}
	if required {
		return nil, Errorf(apierror.CodeConflict, "this server requires a second factor: you can change the phone, but not turn it off")
	}
	if err := s.changeOwnFactor(ctx, c, req.Proof, (*storage.SecondFactorTx).Remove); err != nil {
		return nil, err
	}
	s.userChanged(u.ID)
	return &Done{}, nil
}
