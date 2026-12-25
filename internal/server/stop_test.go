package server

import (
	"context"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/WangYihang/Platypus/internal/drain"
)

// Whatever hangs, with or without a look at its context, the stop ends in time
// and each step has had its turn.
func TestAStopEndsInTime(t *testing.T) {
	const grace = 20 * time.Second
	slow := func(ctx context.Context) { <-ctx.Done() }
	for name, hang := range map[string]func(context.Context){
		"slow":  slow,
		"stuck": func(context.Context) { time.Sleep(time.Hour) },
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				start := time.Now()
				var mu sync.Mutex
				had := map[string]time.Duration{}
				turn := func(name string) func(context.Context) {
					return func(ctx context.Context) {
						end, _ := ctx.Deadline()
						mu.Lock()
						had[name] = time.Until(end)
						mu.Unlock()
						hang(ctx)
					}
				}
				state := drain.New()
				defer state.Track()()
				defer state.TrackLink()()
				stopping{
					grace: grace, flush: turn("activities first"),
					drain: func(ctx context.Context) {
						state.Shutdown(ctx, drain.Plan{
							Grace: grace, Begin: hang, Ended: turn("sessions"),
							Handover: func(ctx context.Context, _ time.Time) { hang(ctx) },
						})
					},
					steps: []func(context.Context){turn("recordings"), turn("usage")},
					log:   turn("activities"),
				}.run(start)
				if took := time.Since(start); took > grace+stopRest {
					t.Errorf("it took %s", took)
				}
				mu.Lock()
				defer mu.Unlock()
				for _, name := range []string{"activities first", "sessions", "recordings", "usage", "activities"} {
					if had[name] < 2*time.Second {
						t.Errorf("%s had %s", name, had[name])
					}
				}
				time.Sleep(time.Hour) // what is stuck has to end with the test
			})
		})
	}
}

// A server that comes to a step late, as it got no time, goes on at once.
func TestALateStopSkipsWhatIsLeft(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		slow := func(ctx context.Context) { <-ctx.Done() }
		stopping{flush: slow, drain: slow, steps: []func(context.Context){slow}, log: slow}.run(start.Add(-time.Minute))
		if took := time.Since(start); took != 0 {
			t.Errorf("it took %s", took)
		}
	})
}
