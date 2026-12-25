package rfb

import (
	"context"

	"golang.org/x/time/rate"
)

// Windows and QEMU mix up or lose keys that come all at once, as those of a pasted
// text do. Nobody types this fast; each press and each release counts.
const (
	keysEachSecond = 100
	keysAtOnce     = 20
)

// Typing slows the keys on their way to a desktop.
type Typing struct{ limit *rate.Limiter }

// NewTyping is for one session.
func NewTyping() Typing { return Typing{rate.NewLimiter(keysEachSecond, keysAtOnce)} }

// Wait returns when the next key may go: at once, unless many came before it.
func (t Typing) Wait() { _ = t.limit.Wait(context.Background()) }
