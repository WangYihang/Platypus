package operations

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"
)

func TestLater(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var l Later
		var did []int
		hold := make(chan struct{})
		ctx, cancel := context.WithCancel(t.Context())
		do := func(n int, err error) {
			l.Do(ctx, "test", func(ctx context.Context) error {
				if n == 0 {
					<-hold
				}
				if did = append(did, n); n == 1 {
					panic("one")
				}
				return errors.Join(err, ctx.Err())
			})
		}
		for n := range laterMost {
			do(n, errors.New("only logged"))
		}
		if len(did) != 0 {
			t.Fatal("a caller waited")
		}
		if do(-1, nil); len(did) != 1 {
			t.Error("not done at once when too much waits")
		}
		cancel()

		short, stop := context.WithTimeout(context.Background(), time.Second)
		defer stop()
		if l.Wait(short); l.left() != laterMost {
			t.Errorf("%d left", l.left())
		}
		close(hold)
		l.Wait(t.Context())
		if len(did) != laterMost+1 || did[1] != 0 || did[laterMost] != laterMost-1 {
			t.Errorf("did %d, not all or not in order", len(did))
		}
		(*Later)(nil).Do(t.Context(), "test", func(context.Context) error { did = nil; return nil })
		if did != nil {
			t.Error("nil does not do it at once")
		}
	})
}
