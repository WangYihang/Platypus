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
	// kept are further places that only these calls take, nil for none.
	kept chan struct{}
	// what they are, in the plural.
	what string
}

var placeWait = 10 * time.Second

func newPlaces(n int, what string) places {
	return places{taken: make(chan struct{}, n), what: what}
}

// newDetached returns the places of one server for readings and for actions on
// services and containers: all in total, of which readings take maxReads at
// most. So a start or a restart finds one however many hosts are read. Nobody
// ever holds one place and waits for a second.
func newDetached(all, maxReads int) (reading, acting places) {
	reading = newPlaces(maxReads, "readings and actions")
	acting = reading
	acting.kept = make(chan struct{}, all-maxReads)
	return reading, acting
}

func giveBack(taken chan struct{}) func() { return func() { <-taken } }

// free takes a place if one is free; done is nil if not. The kept ones go
// first, as they are of no use to others.
func (p places) free() (done func()) {
	select {
	case p.kept <- struct{}{}:
		return giveBack(p.kept)
	default:
	}
	select {
	case p.taken <- struct{}{}:
		return giveBack(p.taken)
	default:
		return nil
	}
}

// wait waits for a place until ctx is done.
func (p places) wait(ctx context.Context) (done func(), err error) {
	return p.waitFor(ctx, nil)
}

// take waits for a place for placeWait; done gives it back.
func (p places) take(ctx context.Context) (done func(), err error) {
	busy := time.NewTimer(placeWait)
	defer busy.Stop()
	return p.waitFor(ctx, busy.C)
}

func (p places) waitFor(ctx context.Context, busy <-chan time.Time) (done func(), err error) {
	if done := p.free(); done != nil {
		return done, nil
	}
	select {
	case p.kept <- struct{}{}:
		return giveBack(p.kept), nil
	case p.taken <- struct{}{}:
		return giveBack(p.taken), nil
	case <-busy:
		return nil, Errorf(apierror.CodeUnavailable, "the server is busy with other %s, try again in a moment", p.what)
	case <-ctx.Done():
		return nil, &Error{Kind: apierror.CodeTimeout, Msg: "gave up waiting for other " + p.what, Err: ctx.Err()}
	}
}
