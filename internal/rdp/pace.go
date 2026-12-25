package rdp

import (
	"context"

	"golang.org/x/time/rate"
)

const (
	// workEachSecond, in pixels, is a screen of 1920 x 1080 30 times. A few bytes
	// can fill many pixels, so without it one desktop could keep a processor busy.
	workEachSecond = 64 << 20
	// leastWork is what a message or a bitmap costs, however small.
	leastWork = 1 << 10
)

// pace slows the reading of a desktop that makes more work. Without a limit, it
// does nothing.
type pace struct {
	ctx   context.Context //nolint:containedctx // it lives as long as the session
	limit *rate.Limiter
}

func newPace(ctx context.Context) pace {
	return pace{ctx, rate.NewLimiter(workEachSecond, workEachSecond)}
}

// spend waits until there is time for n pixels, or bytes, and the least.
func (p pace) spend(n int) error {
	if p.limit == nil {
		return nil
	}
	return p.limit.WaitN(p.ctx, n+leastWork)
}
