package plugin

import (
	"context"
	"errors"
	"time"
)

// errStreamComputes ends a stream method that never comes back to its stream.
var errStreamComputes = errors.New("plugin: the stream computed for max_invocation_ms without moving data")

// streamClock applies max_invocation_ms to a stream, whose one wasm call
// lasts as long as its peer: it stands while the plugin waits in a host
// function that moves the stream's data, and starts anew when that moved some.
type streamClock struct {
	timer *time.Timer
	limit time.Duration
	left  time.Duration // when it last started
	since time.Time
}

func newStreamClock(limit time.Duration, expired func()) *streamClock {
	return &streamClock{timer: time.AfterFunc(limit, expired), limit: limit, left: limit, since: time.Now()}
}

// pause and resume accept nil: the clock of a stream without a wasm call (tests).
func (c *streamClock) pause() {
	if c != nil {
		c.timer.Stop()
		c.left -= time.Since(c.since)
	}
}

// resume takes what moved says when the host function returns. Without
// new data the clock goes on: a plugin that ignores the end of its stream
// must not live on it.
func (c *streamClock) resume(moved *bool) {
	if c == nil {
		return
	}
	if *moved {
		c.left = c.limit
	}
	c.since = time.Now()
	c.timer.Reset(c.left)
}

// callStream is call for a stream method, on the instance's active stream.
// It lasts until the method returns or ctx ends, see streamClock.
func (i *instance) callStream(ctx context.Context, method string, input []byte) ([]byte, error) {
	limit := i.plugin.Timeout
	i.plugin.Timeout = 0 // extism's own limit, for the whole call
	defer func() { i.plugin.Timeout = limit }()

	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	clock := newStreamClock(limit, func() { cancel(errStreamComputes) })
	defer clock.timer.Stop()
	i.pctx.activeStream().clock = clock

	out, err := i.call(ctx, method, input)
	if err != nil && context.Cause(ctx) == errStreamComputes {
		err = errStreamComputes
	}
	return out, err
}
