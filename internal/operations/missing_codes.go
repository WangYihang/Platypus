package operations

import (
	"context"
	"errors"
	"maps"
	"sync"
	"time"

	"github.com/WangYihang/Platypus/internal/user"
)

// codesMissing is how many sign-ins in a row may stop where the code is asked
// for. The web page asks that way each time, so one of them says nothing.
const codesMissing = 10

// missingCodes counts them for each user, in this process: a row in the activity
// log for each sign-in with a second factor would be too many. The zero value is
// ready.
type missingCodes struct {
	mu   sync.Mutex
	last map[string]missingCode // by the id of the user
}

type missingCode struct {
	n  int
	at time.Time
}

// maxCodeAge is how long one counts.
const maxCodeAge = 24 * time.Hour

// missed counts one more, and reports whether that makes codesMissing. Then it
// starts again.
func (m *missingCodes) missed(userID string, now time.Time) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.last == nil {
		m.last = map[string]missingCode{}
	}
	maps.DeleteFunc(m.last, func(_ string, l missingCode) bool { return now.Sub(l.at) > maxCodeAge })
	n := m.last[userID].n + 1
	if n >= codesMissing {
		delete(m.last, userID)
		return true
	}
	m.last[userID] = missingCode{n, now}
	return false
}

// signedIn forgets those of a user who gave a code.
func (m *missingCodes) signedIn(userID string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.last, userID)
}

// codeMissed records err, if it asks for a code or a passkey, once that was the
// end of many sign-ins with the right password.
func (s *Service) codeMissed(ctx context.Context, c *Call, u *user.User, err error) {
	refused, ok := errors.AsType[*SecondFactorRefused](err)
	if ok && refused.Reason == CodeMissing && s.missingCodes.missed(u.ID, s.now()) {
		c.noAudit = false // as loginFactor said
		s.signInFailed(ctx, c, u, noCode, "the password was right, but nobody gave a code")
	}
}
