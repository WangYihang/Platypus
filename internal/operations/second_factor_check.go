package operations

import (
	"context"
	"errors"
	"time"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/secondfactor"
	"github.com/WangYihang/Platypus/internal/storage"
)

// The ways to answer a request for a second factor.
const (
	FactorTOTP         = "totp"
	FactorRecoveryCode = "recovery_code"
	// FactorPasskey takes the place of the password too.
	FactorPasskey = "passkey"
)

// Why a code did not do.
const (
	CodeMissing = "missing"
	CodeWrong   = "wrong"
	CodeUsed    = "used" // the last code of the app again: wait for the next
	CodeLocked  = "locked"
	// CodeNewWrong: the first code of a new app is wrong, not that of the old.
	CodeNewWrong = "new_code_wrong"
)

// SecondFactorRefused is the cause of an error about a code.
type SecondFactorRefused struct {
	Reason string
	// Methods are the ways the user has.
	Methods []string
	// ServerTime lets the user compare the clock of the phone.
	ServerTime time.Time
	// ClockDifference is how far the phone is ahead. Only setup says so: at
	// sign-in it would tell somebody guessing a code of the near future.
	ClockDifference time.Duration
	// PasskeyHosts are the names of this server that the passkeys of the user
	// are for, with FactorPasskey.
	PasskeyHosts []string
}

func (e *SecondFactorRefused) Error() string { return "second factor: " + e.Reason }

func refuseCode(kind apierror.Code, reason, msg string, f *storage.SecondFactor) *Error {
	r := &SecondFactorRefused{Reason: reason, Methods: []string{}, ServerTime: time.Now().UTC()}
	if f != nil {
		r.Methods = append(r.Methods, FactorTOTP)
		if f.RecoveryCodes > 0 {
			r.Methods = append(r.Methods, FactorRecoveryCode)
		}
	}
	return &Error{Kind: kind, Msg: msg, Err: r}
}

// usedFactor is what a right code tells the user.
type usedFactor struct {
	Method string // FactorTOTP or FactorRecoveryCode
	// WrongCodes were given since the last right one.
	WrongCodes        int
	RecoveryCodesLeft int
}

// useCode takes a code of the user's second factor, or refuses it with kind.
// What the code changed (a count, a recovery code) is stored when fn, which
// may be nil and runs only for a right code, returns nil.
func (s *Service) useCode(ctx context.Context, userID, code string, kind apierror.Code, fn func(*storage.SecondFactorTx) error) (*usedFactor, error) {
	var used *usedFactor
	var refused error
	err := s.db.SecondFactors().Change(ctx, userID, func(t *storage.SecondFactorTx) (err error) {
		if t.Current == nil {
			return Errorf(apierror.CodeConflict, "there is no second factor")
		}
		used, refused, err = takeCode(t, code, kind, time.Now())
		if err != nil || refused != nil || fn == nil {
			return err
		}
		return fn(t)
	})
	if err != nil {
		if _, ok := errors.AsType[*Error](err); ok {
			return nil, err
		}
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "check the code", Err: err}
	}
	return used, refused
}

// takeCode checks code and changes the row for it. err rolls back; refused
// does not, so that a wrong code counts.
func takeCode(t *storage.SecondFactorTx, code string, kind apierror.Code, now time.Time) (used *usedFactor, refused, err error) {
	f := t.Current
	used = &usedFactor{Method: FactorTOTP, WrongCodes: f.Failures, RecoveryCodesLeft: f.RecoveryCodes}
	digits, isApp := secondfactor.IsAppCode(code)
	if !isApp {
		// Before the lock: 80 random bits cannot be guessed.
		ok, err := t.UseRecoveryCode(secondfactor.HashRecoveryCode(code))
		if err != nil {
			return nil, nil, err
		}
		if ok {
			used.Method = FactorRecoveryCode
			used.RecoveryCodesLeft--
			return used, nil, rightCode(t, f.LastStep)
		}
	}
	if wait := f.LockedUntil.Sub(now); wait > 0 {
		locked := refuseCode(apierror.CodeRateLimited, CodeLocked, "too many wrong codes: wait, or use a recovery code", f)
		locked.RetryAfter = wait
		return nil, locked, nil
	}
	if isApp {
		step, ok, err := matchCode(f, digits, now)
		if err != nil {
			return nil, nil, err
		}
		if ok && step <= f.LastStep {
			return nil, refuseCode(kind, CodeUsed, "this code was used already: wait for the next one", f), nil
		}
		if ok {
			return used, nil, rightCode(t, step)
		}
	}
	f.Failures++
	f.LockedUntil = now.Add(secondfactor.LockFor(f.Failures))
	return nil, refuseCode(kind, CodeWrong, "wrong code", f), t.SaveCount()
}

// matchCode fails closed when the secret cannot be read.
func matchCode(f *storage.SecondFactor, digits string, now time.Time) (step int64, ok bool, err error) {
	text, err := f.Secret()
	if err == nil {
		var secret []byte
		if secret, err = secondfactor.ParseSecret(text); err == nil {
			step, ok = secondfactor.Match(secret, digits, now)
			return step, ok, nil
		}
	}
	return 0, false, &Error{
		Kind: apierror.CodeNotConfigured, Err: err,
		Msg: "the server cannot read the second factor with its key: use a recovery code or ask an administrator",
	}
}

// rightCode ends the count of wrong codes.
func rightCode(t *storage.SecondFactorTx, step int64) error {
	t.Current.LastStep, t.Current.Failures, t.Current.LockedUntil = step, 0, time.UnixMilli(0)
	return t.SaveCount()
}
