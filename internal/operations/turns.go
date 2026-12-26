package operations

import (
	"context"
	"sync"
	"time"

	"github.com/WangYihang/Platypus/internal/drain"
)

// maxConnectWork is how many connecting agents are checked, how many recorded,
// how many refreshed, and how many collected from, at once. More are not
// faster, as the database has one writer. When all come at once after a
// restart, everybody else would wait behind them for a connection to it.
const maxConnectWork = 8

// maxInstalling is how many hosts get their plugins at once. These are more, as
// the server mostly waits for the host, which checks and stores one after the
// other, and seldom needs the database.
const maxInstalling = 16

// turnMost is how long a turn lasts. A step usually takes well under a
// second. One that takes longer than this mostly waits for a host that
// does not answer, for minutes: it goes on, but no longer holds up others.
// While writers wait for the database, it keeps its turn: then the host is not
// what is slow, and one more would only make their line longer, until what the
// hosts sent is thrown away because it could not be stored in time.
const turnMost = 5 * time.Second

// collectMost is turnMost for the inventories. An answer takes a host 0.1 to
// 1.5 s, and the server nothing. So as long as writers do not wait, many
// hosts are asked at once; when they do, no more than maxConnectWork.
const collectMost = 250 * time.Millisecond

// turns lets a limited number of callers work at once, first come, first
// served.
type turns struct {
	most chan struct{}
	// after is how long one lasts, see turnMost.
	after time.Duration
	// crowded says that writers wait for the database.
	crowded func() bool
}

func newTurns(most int, after time.Duration, crowded func() bool) turns {
	return turns{most: make(chan struct{}, most), after: after, crowded: crowded}
}

// take waits for a turn and runs do. It returns false, without running it,
// when ctx ends or the server stops first.
func (t turns) take(ctx context.Context, do func()) bool {
	select {
	case t.most <- struct{}{}:
	case <-ctx.Done():
		return false
	}
	giveBack := sync.OnceFunc(func() { <-t.most })
	defer giveBack()
	// When the server stops, the contexts of the links end one after another:
	// each that ends gives its turn to a link whose own has not ended yet.
	if ctx.Err() != nil || drain.FromContext(ctx).Draining() {
		return false
	}
	stop := t.giveBackLater(giveBack)
	defer stop()
	do()
	return true
}

// giveBackLater calls giveBack once a turn has lasted long enough and no writers wait,
// unless stop is called first.
func (t turns) giveBackLater(giveBack func()) (stop func()) {
	done := make(chan struct{})
	go func() {
		tick := time.NewTicker(t.after)
		defer tick.Stop()
		for {
			select {
			case <-done:
				return
			case <-tick.C:
				if !t.crowded() {
					giveBack()
					return
				}
			}
		}
	}()
	return sync.OnceFunc(func() { close(done) })
}

// AcceptTurn runs do, which decides about an agent that connects, at its turn.
// It returns false, without running it, when ctx ends first.
func (s *Service) AcceptTurn(ctx context.Context, do func()) bool { return s.accepting.take(ctx, do) }
