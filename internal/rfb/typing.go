package rfb

import (
	"context"
	"errors"

	"golang.org/x/time/rate"
)

// Windows and QEMU mix up or lose keys that come all at once, as those of a pasted
// text do. Nobody types this fast; each press and each release counts.
const (
	keysEachSecond = 100
	keysAtOnce     = 20
)

// GuestAtOnce is how many messages of input a guest may send in one piece, with
// which they hold their turn: their keys have to wait, and the owner may want to
// end it. A page sends them one by one.
const GuestAtOnce = 8

// ErrManyAtOnce ends the page of a guest who sends more.
var ErrManyAtOnce = errors.New("a guest sent too much input at once")

// Typing slows the keys on their way to a desktop.
type Typing struct{ limit *rate.Limiter }

// NewTyping is for one session.
func NewTyping() Typing { return Typing{rate.NewLimiter(keysEachSecond, keysAtOnce)} }

// Wait returns when the next key may go: at once, unless many came before it.
func (t Typing) Wait() { _ = t.limit.Wait(context.Background()) }
