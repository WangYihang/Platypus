package authn

import (
	"context"
	"errors"

	"github.com/WangYihang/Platypus/internal/optoken"
	"github.com/WangYihang/Platypus/internal/secondfactor"
	"github.com/WangYihang/Platypus/internal/signin"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
)

// RequireSecondFactor sets who must have a second factor: rule returns one of
// secondfactor.Require…. Call it at startup.
func (v *TokenVerifier) RequireSecondFactor(rule func(context.Context) (string, error)) {
	v.require = rule
}

// SecondFactorRequired reports whether u must have a second factor.
func (v *TokenVerifier) SecondFactorRequired(ctx context.Context, u *user.User) (bool, error) {
	permissions, err := v.rolePermissions(ctx, string(u.Role))
	if err != nil {
		return false, err
	}
	return v.secondFactorRequired(ctx, u, permissions)
}

func (v *TokenVerifier) secondFactorRequired(ctx context.Context, u *user.User, permissions []string) (bool, error) {
	if v.require == nil {
		return false, nil
	}
	require, err := v.require(ctx)
	return err == nil && secondfactor.RequiredOf(require, u.Role, permissions), err
}

// mustSetUp reports whether u must have a second factor and has none, in a
// session that is not from a passkey and where it was not asked for elsewhere.
func (v *TokenVerifier) mustSetUp(ctx context.Context, u *user.User, sessionID string, permissions []string) (bool, error) {
	required, err := v.secondFactorRequired(ctx, u, permissions)
	if err != nil || !required {
		return false, err
	}
	_, err = v.db.SecondFactors().Get(ctx, u.ID)
	if errors.Is(err, storage.ErrNotFound) {
		if optoken.ForTerminals(sessionID) {
			// It was asked for in the session that gave it.
			signIn, err := v.db.AuthTokens().GetSession(ctx, sessionID)
			if err != nil {
				return true, err
			}
			sessionID = signIn.GivenBy
		}
		// A passkey is two factors itself.
		if done, err := v.db.Passkeys().MadeSession(ctx, sessionID); done || err != nil {
			return err != nil, err
		}
		done, err := signin.FactorDone(ctx, v.db, sessionID)
		return !done || err != nil, err
	}
	return false, err
}
