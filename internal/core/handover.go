package core

import (
	"context"
	"sync"
	"time"

	"github.com/WangYihang/Platypus/internal/link"
)

// HandoverOptions tune AgentLinkService.Handover.
type HandoverOptions struct {
	// Spread staggers the start of the hand-overs over this long, so
	// the agents do not all reconnect at once.
	Spread time.Duration
	// IdleBy is when the streams still open on a link (an RPC, a
	// terminal, a transfer) stop being waited for; the link then closes
	// anyway. Zero waits for ctx only.
	IdleBy time.Time
	// ReconnectWithin is sent to the agents: they reconnect after a
	// random delay below it (STREAM_TYPE_LINK_DRAIN).
	ReconnectWithin time.Duration
	// Moving, when set, hears the agents about to move before any of
	// their links refuses a stream, so other replicas can wait for them
	// to reconnect instead of failing a request.
	Moving func(agentIDs []string)
}

// announceLead is the head start the Moving announcement gets over the
// first refused stream, so the other replicas already know to wait for
// the agents when the draining one first answers "not here".
const announceLead = 250 * time.Millisecond

// drainAckWait bounds how long a hand-over waits for the agent to take
// the drain notice before closing the link.
const drainAckWait = time.Second

// Handover moves this server's agent links away (#438): for each link
// (staggered over Spread) it refuses new streams, waits for the open
// ones to finish (until IdleBy), tells the agent to reconnect after a
// random delay and closes the link. Behind a load balancer the agent
// lands on another replica. It returns when every link is closed or
// ctx ends.
func (s *AgentLinkService) Handover(ctx context.Context, o HandoverOptions) {
	links := s.All()
	if len(links) == 0 {
		return
	}
	lead := time.Duration(0)
	if o.Moving != nil {
		ids := make([]string, 0, len(links))
		for id := range links {
			ids = append(ids, id)
		}
		o.Moving(ids)
		lead = announceLead
	}
	idleCtx, cancel := ctx, context.CancelFunc(func() {})
	if !o.IdleBy.IsZero() {
		idleCtx, cancel = context.WithDeadline(ctx, o.IdleBy)
	}
	defer cancel()
	step := o.Spread / time.Duration(len(links))
	var wg sync.WaitGroup
	i := 0
	for _, sess := range links {
		delay := lead + step*time.Duration(i)
		i++
		wg.Add(1)
		go func() {
			defer wg.Done()
			handoverOne(ctx, idleCtx, sess, delay, o.ReconnectWithin)
		}()
	}
	wg.Wait()
}

func handoverOne(ctx, idleCtx context.Context, sess *link.Session, delay, reconnectWithin time.Duration) {
	if delay > 0 {
		t := time.NewTimer(delay)
		select {
		case <-ctx.Done():
		case <-t.C:
		}
		t.Stop()
	}
	sess.BeginMove()
	_ = sess.WaitIdle(idleCtx)
	if ctx.Err() == nil {
		_ = sess.SendDrain(reconnectWithin, "shutdown", drainAckWait)
	}
	// Closing runs the link handler's deferred Unregister, which drops
	// the presence row.
	_ = sess.Close()
}
