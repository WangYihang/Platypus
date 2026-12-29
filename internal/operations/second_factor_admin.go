package operations

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/secondfactor"
	"github.com/WangYihang/Platypus/internal/settings"
	"github.com/WangYihang/Platypus/internal/storage"
)

// What an administrator does about the second factor of others.

// RemoveSecondFactorRequest removes that of somebody who lost the phone.
type RemoveSecondFactorRequest struct {
	UserID string
	Proof
}

// The rule of a password reset, every permission that the user has, and not
// with a token.
func (r *RemoveSecondFactorRequest) scope() Scope {
	return Scope{Server: true, Session: true, Grants: &GrantRef{UserRole: r.UserID, UserProjects: r.UserID}}
}

// SecondFactorCoverage says whom requiring a second factor would send to the
// setup page.
type SecondFactorCoverage struct {
	Administrators SecondFactorCount `json:"administrators"`
	Everybody      SecondFactorCount `json:"everybody"`
}

// SecondFactorCount counts users.
type SecondFactorCount struct {
	Users int `json:"users"`
	// Without have neither an app nor a passkey that works at an address of the
	// server.
	Without int `json:"without"`
}

func (s *Service) removeSecondFactor(ctx context.Context, c *Call, req *RemoveSecondFactorRequest) (*Done, error) {
	c.setTarget("user", req.UserID, req.UserID)
	u, err := s.db.Users().GetByID(ctx, req.UserID)
	if err != nil {
		return nil, userLookup(err, "lookup user")
	}
	c.setTarget("user", u.ID, u.Username)
	if u.ID == c.Caller.UserID {
		return nil, Errorf(apierror.CodeConflict, "change your own second factor on your account page")
	}
	err = s.withConfirmation(ctx, c, req.Proof, insteadOfOthers, func(confirmed bool) error {
		return s.db.SecondFactors().Change(ctx, u.ID, func(t *storage.SecondFactorTx) error {
			if err := t.CheckRole(roleCheck(confirmed)); err != nil {
				return err
			}
			return t.Remove()
		})
	})
	if _, refused := errors.AsType[*Error](err); refused {
		return nil, err
	}
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "remove the second factor", Err: err}
	}
	s.tellRemoved(ctx, c, u, "", storage.RemovedSecondFactor)
	// The lost phone may be signed in.
	n, err := s.db.AuthTokens().RevokeAllSessionsForUser(ctx, u.ID, c.Caller.UserID, "second factor removed", time.Now().UTC())
	s.userChanged(u.ID)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "revoke sessions", Err: err}
	}
	c.setMeta("sessions_revoked", n)
	return &Done{}, nil
}

func (s *Service) secondFactorCoverage(ctx context.Context, _ *Call, _ *SettingsRequest) (*SecondFactorCoverage, error) {
	fail := func(err error) (*SecondFactorCoverage, error) {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "count second factors", Err: err}
	}
	users, err := s.db.Users().List(ctx)
	if err != nil {
		return fail(err)
	}
	have, err := s.db.SecondFactors().Users(ctx)
	if err != nil {
		return fail(err)
	}
	passkeys, err := s.usersWithPasskey(ctx)
	if err != nil {
		return fail(err)
	}
	permissions := map[string][]string{} // by role
	out := &SecondFactorCoverage{}
	for _, u := range users {
		role := string(u.Role)
		if _, known := permissions[role]; !known {
			r, err := s.db.Roles().Get(ctx, role)
			if err != nil {
				return fail(err)
			}
			permissions[role] = r.Permissions
		}
		has := have[u.ID] || passkeys[u.ID]
		out.Everybody.add(has)
		if secondfactor.Administrator(u.Role, permissions[role]) {
			out.Administrators.add(has)
		}
	}
	return out, nil
}

func (n *SecondFactorCount) add(has bool) {
	n.Users++
	if !has {
		n.Without++
	}
}

// mayRequireSecondFactor refuses to require one of others to somebody without
// one: they have not seen that it works.
func (s *Service) mayRequireSecondFactor(ctx context.Context, c *Call, req *SetSettingRequest) error {
	if req.Key != settings.KeyAuthRequireSecondFactor {
		return nil
	}
	var to string
	if json.Unmarshal([]byte(req.Value), &to) != nil || to == secondfactor.RequireNobody {
		return nil // a bad value is refused later
	}
	f, err := s.secondFactorOf(ctx, c.Caller.UserID)
	if err != nil {
		return err
	}
	if f != nil {
		return nil
	}
	passkey, err := s.db.Passkeys().MadeSession(ctx, c.Caller.TokenID)
	if err != nil {
		return &Error{Kind: apierror.CodeInternal, Msg: "read how you signed in", Err: err}
	}
	if !passkey {
		return Errorf(apierror.CodeConflict, "set up your own second factor first, or sign in with a passkey")
	}
	return nil
}
