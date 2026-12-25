package server

import (
	"context"
	"os"
	"sync"
	"time"

	"github.com/WangYihang/Platypus/internal/drain"
	"github.com/WangYihang/Platypus/internal/log"
)

// A stop takes the grace and stopRest at most, whatever hangs: soon after, the
// process manager kills the server (Compose 40 s after the signal). Each step
// leaves time for those behind it. What it does not get done the next start
// puts right, as after a crash.
const (
	stopRest = 15 * time.Second
	// logFirst is for the rows that wait at the beginning: nobody else has them,
	// and the end of hundreds of links leaves little processor time.
	logFirst = 2 * time.Second
	// afterDrain is for all behind the drain, which closes the sessions.
	afterDrain = 5 * time.Second
	// afterSteps is for the activity log. Its writer works all the time, so it
	// needs this only for what is still waiting.
	afterSteps = 3 * time.Second
	// afterLog is to name the rows that are lost.
	afterLog = time.Second
	// stopForced is when the process ends without them, stopFlushed when the
	// telemetry has to be sent.
	stopForced  = 2 * time.Second
	stopFlushed = 1500 * time.Millisecond
)

// stopping is what a server does when it stops.
type stopping struct {
	grace time.Duration
	flush func(context.Context) // writes what waits for the activity log
	drain func(context.Context)
	steps []func(context.Context) // side by side
	log   func(context.Context)   // writes the activity log
}

// run returns by the grace and stopRest after start.
func (s stopping) run(start time.Time) {
	end := start.Add(s.grace + stopRest)
	step := func(leave time.Duration, do func(context.Context)) {
		ctx, cancel := context.WithDeadline(context.Background(), end.Add(-leave))
		defer cancel()
		drain.Within(ctx, do)
	}
	step(s.grace+stopRest-logFirst, s.flush)
	step(afterDrain, s.drain)
	step(afterSteps, func(ctx context.Context) {
		var wg sync.WaitGroup
		for _, do := range s.steps {
			wg.Go(func() { do(ctx) })
		}
		wg.Wait()
	})
	step(0, func(ctx context.Context) {
		ctx, cancel := context.WithDeadline(ctx, end.Add(-afterLog))
		defer cancel()
		s.log(ctx)
	})
}

// forceStop ends the process stopForced after the time of a stop is up, unless
// through is called before: when nothing is left to do.
func forceStop(start time.Time, grace time.Duration) (through func() bool) {
	return time.AfterFunc(time.Until(start.Add(grace+stopRest+stopForced)), func() {
		ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
		defer cancel()
		drain.Within(ctx, func(context.Context) {
			log.L.Error("shutdown_forced", "after", time.Since(start).Round(time.Millisecond).String(),
				"hint", "the next start closes what is left open")
		})
		os.Exit(1)
	}).Stop
}
