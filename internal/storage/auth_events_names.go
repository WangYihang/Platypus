package storage

import "time"

// authConnection is how long sshd waits for somebody to log in
// (LoginGraceTime), unless it is told otherwise.
const authConnection = int64(2 * time.Minute / time.Microsecond)

// attemptReason is why the line of sshd that e is stands for an attempt to log in
// that failed: one with a name without an account, or a connection that ended before
// the login. "" for other events. A host that takes only keys has no other line of these.
func (e *AuthEvent) attemptReason() string {
	switch {
	case e.Kind == AuthKindInvalidUser:
		return "invalid user"
	case e.Kind == AuthKindDisconnect && e.Reason == "not authenticated":
		return e.Reason
	}
	return ""
}

// failedByPair are the failed logins of events, by pairKey.
func failedByPair(events []*AuthEvent) map[string][]*AuthEvent {
	failed := map[string][]*AuthEvent{}
	for _, e := range events {
		if e.Kind == AuthKindLoginFailed {
			failed[e.pairKey()] = append(failed[e.pairKey()], e)
		}
	}
	return failed
}

// countAttempts makes a failed login of each event with an attemptReason, unless a
// password failed in the same connection, here or in collected: that counts then.
func (n *nearEvents) countAttempts(events []*AuthEvent, collected map[string][]*AuthEvent) {
	stored := failedByPair(n.stored)
	for _, e := range events {
		reason := e.attemptReason()
		if reason == "" {
			continue
		}
		attempt := *e
		attempt.Kind = AuthKindLoginFailed
		if key := attempt.pairKey(); !triedPassword(e, collected[key]) && !triedPassword(e, stored[key]) {
			no := false
			e.Kind, e.Success, e.Reason = AuthKindLoginFailed, &no, reason
		}
	}
}

// triedPassword tells whether one of failed is of the connection of e.
func triedPassword(e *AuthEvent, failed []*AuthEvent) bool {
	for _, f := range failed {
		if apart := max(f.TsUs-e.TsUs, e.TsUs-f.TsUs); f.Source == e.Source && apart <= authConnection &&
			(f.PID == e.PID || f.PID == 0 || e.PID == 0) {
			return true
		}
	}
	return false
}
