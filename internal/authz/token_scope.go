package authz

import (
	"fmt"
)

// CheckScope is the principal-only part of Authorize: a personal
// access token must carry the action among its scopes. Checked before
// any resource lookup so a token without the scope learns nothing
// about resources.
func CheckScope(p *Principal, action Action) error {
	if action == Public {
		return nil
	}
	if !p.authenticated() {
		return deny(ErrUnauthenticated, "unauthenticated")
	}
	if p.Agent != nil {
		if !agentAction(action) {
			return deny(ErrForbidden, "agents may not %s", action)
		}
		return nil
	}
	if agentAction(action) {
		return deny(ErrForbidden, "only agents may %s", action)
	}
	if p.Token && p.Limits == nil {
		return deny(ErrForbidden, "the limits of the token are not known")
	}
	if err := mustSetUp(p, action); err != nil {
		return err
	}
	if err := takesSession(p, action); err != nil {
		return err
	}
	if p.Grant != nil {
		if action != p.Grant.Action {
			return deny(ErrForbidden, "grant does not cover this request")
		}
		return nil
	}
	if scoped(action) && p.lacks(string(action)) {
		return &Denied{Kind: ErrForbidden, Msg: fmt.Sprintf("token lacks scope %s", action), Permission: action}
	}
	return nil
}

// takesSession refuses a token what only its signed-in owner may do.
func takesSession(p *Principal, action Action) error {
	if !p.Token && p.Grant == nil {
		return nil
	}
	switch action {
	case ChangeAccount:
		return denyAccount()
	case ManageSecondFactor:
		return denySecondFactor()
	case BackUpServer:
		return deny(ErrSessionRequired, "an access token cannot back up the server from here: sign in to do this")
	}
	return nil
}

func denySecondFactor() error {
	return deny(ErrSessionRequired, "an access token cannot change second factors or who must have one: sign in to do this")
}

// MustSetUpText is what a principal with MustSetUp reads.
const MustSetUpText = "this server requires a second factor: set one up on your account page first"

// mustSetUp refuses everything but setting up and signing out to a principal
// with MustSetUp.
func mustSetUp(p *Principal, action Action) error {
	if !p.MustSetUp || action == ManageSecondFactor || action == SignOut {
		return nil
	}
	return deny(ErrMustSetUp, "%s", MustSetUpText)
}

// ownAction reports whether action needs no permission beyond being a
// verified principal.
func ownAction(action Action) bool {
	switch action {
	case Authenticated, ChangeAccount, ManageSecondFactor, SignOut:
		return true
	}
	return false
}

// scoped reports whether action is a permission a token's scopes
// limit: every one but the pseudo-actions that need no permission.
func scoped(action Action) bool {
	return action != Public && action != BackUpServer && !ownAction(action)
}
