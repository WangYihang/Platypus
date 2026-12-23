package inventory

import (
	"context"
	"slices"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
)

// When a log has more than a collection takes, what is left is read once
// more without the failed logins: there can be any number of those, and
// the successful ones, sudo and su among them must not wait. The gap
// stays until the failed ones are read too.

const (
	// authOthersShare is when in the budget that must be done.
	authOthersShare = 0.65
	// withoutFailed is the field of the request.
	withoutFailed = "without_failed"
)

func isFailedLogin(e *storage.AuthEvent) bool { return e.Kind == storage.AuthKindLoginFailed }

// readOthers reads what gap left out, except failed logins. Only sshd's
// log mixes the two: btmp has nothing else, and wtmp has none. An error
// leaves the gap as it is, unless the collection was cancelled.
func (c *authCollector) readOthers(ctx context.Context, s *storage.AuthSourceState, gap *storage.AuthGap, share float64) error {
	if s.Source != storage.AuthSourceLog {
		return nil
	}
	if gap.OthersCursor == "" {
		gap.OthersCursor = gap.Cursor
	}
	req := map[string]any{withoutFailed: true}
	p, err := c.read(ctx, req, gap.OthersCursor, time.Duration(share*float64(c.limits.budget)))
	switch {
	case err != nil:
		c.warn("could not read the logins between failed ones: " + err.Error())
		return ctx.Err()
	case p.stopped != "" && !p.lost:
		gap.OthersCursor = p.cursor
	default:
		gap.OthersCursor = ""
	}
	return nil
}

// goOnWithOthers does the same for earlier gaps, the newest first, before
// any of them is filled.
func (c *authCollector) goOnWithOthers(ctx context.Context) error {
	s := c.states[storage.AuthSourceLog]
	gaps := slices.Clone(s.Gaps)
	for i := range gaps {
		if gaps[i].OthersCursor == "" || gaps[i].ToUnix <= s.PrunedBeforeUnix || time.Since(c.start) > c.limits.budget {
			continue
		}
		if err := c.readOthers(ctx, s, &gaps[i], 1); err != nil {
			return err
		}
		s.Gaps = gaps
		if err := c.save(ctx, s); err != nil {
			return err
		}
	}
	return nil
}
