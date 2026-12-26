// Package signin is for an edition that knows people in another way than by
// their password here (server.Edition.SignIn). The rest of the server asks its
// functions at the few places that decide who gets in.
//
// Without a hook each function answers at once what the open edition does.
// With one, an error always refuses: what cannot be told lets nobody in.
package signin

import (
	"context"

	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
)

// Refused is a no of a hook that people may read. Any other error of one goes
// to the log only.
type Refused struct{ Msg string }

func (r *Refused) Error() string { return r.Msg }

// Hooks are what an edition decides. Each gets the database, as commands on
// the server ask too, before or without a start.
type Hooks struct {
	// Access is nil if the user may use the server now, by whatever session,
	// token, schedule or sign-in. The answer for a session or token is kept
	// for half a minute at most; server.Host.UserChanged has a new one count at
	// once.
	Access func(ctx context.Context, db *storage.DB, userID string) error
	// FactorDone is true if the second factor of this session was asked for
	// elsewhere. It is asked only where one is required and the user has none here.
	FactorDone func(ctx context.Context, db *storage.DB, sessionID string) (bool, error)
	// Confirm is nil if proof, which the caller got in this session, stands in
	// for their password. A code is asked for as with the password. Wrong
	// proofs are not counted: make them long, random and short-lived.
	Confirm func(ctx context.Context, db *storage.DB, userID, sessionID, proof string) error
	// UserChange is nil if the user may get the role to, or be deleted if that
	// is empty. It reads in the transaction of the change.
	UserChange func(ctx context.Context, w *storage.WriteReader, userID string, to user.Role) error
}

var hooks Hooks

// Use sets the hooks of this program: once, before anything else.
func Use(h Hooks) { hooks = h }

// Access asks Hooks.Access.
func Access(ctx context.Context, db *storage.DB, userID string) error {
	if hooks.Access == nil {
		return nil
	}
	return hooks.Access(ctx, db, userID)
}

// FactorDone asks Hooks.FactorDone; without it no session has that.
func FactorDone(ctx context.Context, db *storage.DB, sessionID string) (bool, error) {
	if hooks.FactorDone == nil {
		return false, nil
	}
	return hooks.FactorDone(ctx, db, sessionID)
}

// Confirms reports whether there are proofs other than the password.
func Confirms() bool { return hooks.Confirm != nil }

// Confirm asks Hooks.Confirm; without it no proof is good.
func Confirm(ctx context.Context, db *storage.DB, userID, sessionID, proof string) error {
	if hooks.Confirm == nil {
		return &Refused{Msg: "this takes the password"}
	}
	return hooks.Confirm(ctx, db, userID, sessionID, proof)
}

// UserChanges reports whether there is a Hooks.UserChange.
func UserChanges() bool { return hooks.UserChange != nil }

// UserChange asks Hooks.UserChange. Ask UserChanges first.
func UserChange(ctx context.Context, w *storage.WriteReader, userID string, to user.Role) error {
	return hooks.UserChange(ctx, w, userID, to)
}
