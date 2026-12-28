package storage

import "time"

// authConnection is how long sshd waits for somebody to log in
// (LoginGraceTime), unless it is told otherwise.
const authConnection = int64(2 * time.Minute / time.Microsecond)

// countNames makes a failed login of each line of sshd about a name without an
// account, unless a password failed in the same connection: that line counts then.
// A host that takes only keys has no other line of such an attempt.
func (n *nearEvents) countNames(events []*AuthEvent) {
	failed := map[string][]*AuthEvent{}
	add := func(e *AuthEvent) {
		if e.Kind == AuthKindLoginFailed {
			failed[e.pairKey()] = append(failed[e.pairKey()], e)
		}
	}
	for _, e := range n.stored {
		add(e)
	}
	for _, e := range events {
		add(e)
	}
	for _, e := range events {
		if e.Kind != AuthKindInvalidUser {
			continue
		}
		attempt := *e
		attempt.Kind = AuthKindLoginFailed
		if !triedPassword(e, failed[attempt.pairKey()]) {
			no := false
			e.Kind, e.Success, e.Reason = AuthKindLoginFailed, &no, "invalid user"
		}
	}
}

// triedPassword tells whether one of failed is of the connection of e.
func triedPassword(e *AuthEvent, failed []*AuthEvent) bool {
	for _, f := range failed {
		if after := f.TsUs - e.TsUs; f.Source == e.Source && after >= 0 && after <= authConnection &&
			(f.PID == e.PID || f.PID == 0 || e.PID == 0) {
			return true
		}
	}
	return false
}
