package operations

import (
	"context"
	"time"

	"github.com/WangYihang/Platypus/internal/apierror"
)

// places limits how many calls of a kind run at a time, since each needs
// much memory. Others wait for placeWait.
type places struct {
	taken chan struct{}
	// what they are, in the plural.
	what string
}

var placeWait = 10 * time.Second

func newPlaces(n int, what string) places {
	return places{taken: make(chan struct{}, n), what: what}
}

// wait waits for a place until ctx is done.
func (p places) wait(ctx context.Context) (done func(), err error) {
	select {
	case p.taken <- struct{}{}:
		return func() { <-p.taken }, nil
	case <-ctx.Done():
		return nil, &Error{Kind: apierror.CodeTimeout, Msg: "gave up waiting for other " + p.what, Err: ctx.Err()}
	}
}

// take waits for a place; done gives it back.
func (p places) take(ctx context.Context) (done func(), err error) {
	busy := time.NewTimer(placeWait)
	defer busy.Stop()
	select {
	case p.taken <- struct{}{}:
		return func() { <-p.taken }, nil
	case <-busy.C:
		return nil, Errorf(apierror.CodeUnavailable, "the server is busy with other %s, try again in a moment", p.what)
	case <-ctx.Done():
		return nil, &Error{Kind: apierror.CodeTimeout, Msg: "gave up waiting for other " + p.what, Err: ctx.Err()}
	}
}
