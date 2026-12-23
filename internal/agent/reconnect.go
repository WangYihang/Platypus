package agent

import (
	"context"
	"errors"
	"io"
	"math/rand/v2"
	"sync"
	"time"

	"google.golang.org/protobuf/proto"

	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// Reconnect delays (#438). When a server replica drains or dies, all
// its agents lose their link at about the same time. Retrying at once,
// or on a fixed schedule, would land them on the other replicas in one
// burst. The agent instead waits a random delay:
//
//   - after a failure, "full jitter": uniform in [0, min(Cap, Base*2^n))
//     for the n-th failure in a row;
//   - after a drain notice (STREAM_TYPE_LINK_DRAIN), uniform in
//     [0, the bound the server sent), then the failure schedule again.
//
// A link that stayed up for StableAfter resets the failure count.

// Reconnect backoff defaults.
const (
	DefaultReconnectBase = time.Second
	// DefaultReconnectCap: a server that took 30 seconds to start, for the
	// migrations of an upgrade for example, has all its agents back before
	// they count as offline, after a minute.
	DefaultReconnectCap = 20 * time.Second
	StableLinkAfter     = 10 * time.Second
	// maxDrainDelay bounds the delay a server may ask for.
	maxDrainDelay = time.Minute
)

// Backoff computes reconnect delays. Safe for concurrent use: the
// drain notice arrives on a stream goroutine.
type Backoff struct {
	Base, Cap time.Duration
	// Rand returns a uniform value in [0, n); rand.Int64N by default.
	Rand func(n int64) int64
	// Wait waits for d before an attempt, or less if that has a reason now.
	// A timer by default.
	Wait func(ctx context.Context, d time.Duration)

	mu       sync.Mutex
	failures int
	drain    time.Duration
}

// NewBackoff returns a Backoff with the default schedule.
func NewBackoff() *Backoff {
	return &Backoff{Base: DefaultReconnectBase, Cap: DefaultReconnectCap}
}

// Drained records a drain notice: the next delay is drawn below within.
func (b *Backoff) Drained(within time.Duration) {
	b.mu.Lock()
	b.drain = min(max(within, 0), maxDrainDelay)
	b.mu.Unlock()
}

// Reset forgets earlier failures (the link was up long enough).
func (b *Backoff) Reset() {
	b.mu.Lock()
	b.failures = 0
	b.mu.Unlock()
}

// Next returns the delay before the next connection attempt.
func (b *Backoff) Next() time.Duration {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.drain > 0 {
		d := b.drain
		b.drain = 0
		b.failures = 0
		return b.jitter(d)
	}
	ceil := b.Cap
	if b.failures < 30 { // Base<<30 already exceeds any sane cap
		ceil = min(b.Cap, b.Base<<b.failures)
	}
	b.failures++
	return b.jitter(ceil)
}

func (b *Backoff) jitter(ceil time.Duration) time.Duration {
	if ceil <= 0 {
		return 0
	}
	r := b.Rand
	if r == nil {
		r = rand.Int64N
	}
	return time.Duration(r(int64(ceil)))
}

// after returns the delay before the attempt that follows err: the
// error's own (RetryAfter) plus up to 10% jitter, else b.Next().
func (b *Backoff) after(err error) time.Duration {
	var later *RetryAfterError
	if errors.As(err, &later) {
		return later.D + b.jitter(later.D/10)
	}
	return b.Next()
}

func (b *Backoff) wait(ctx context.Context, d time.Duration) {
	if b.Wait != nil {
		b.Wait(ctx, d)
		return
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
	case <-t.C:
	}
}

// ReconnectLoop runs connect until it returns a permanent error (see
// Permanent), which it returns, or ctx ends (it then returns nil: the
// agent was asked to stop), waiting b.Next() between attempts. connect
// reports how long its link was up (zero when it never came up);
// notify, if set, hears each failure and the delay before the retry.
func ReconnectLoop(ctx context.Context, b *Backoff, connect func() (up time.Duration, err error), notify func(err error, next time.Duration)) error {
	for {
		up, err := connect()
		if ctx.Err() != nil {
			return nil
		}
		var perm *PermanentError
		if errors.As(err, &perm) {
			return perm.Err
		}
		if up >= StableLinkAfter {
			b.Reset()
		}
		next := b.after(err)
		if notify != nil {
			if err == nil {
				err = errors.New("link closed")
			}
			notify(err, next)
		}
		if b.wait(ctx, next); ctx.Err() != nil {
			return nil
		}
	}
}

// PermanentError stops ReconnectLoop.
type PermanentError struct{ Err error }

func (e *PermanentError) Error() string { return e.Err.Error() }
func (e *PermanentError) Unwrap() error { return e.Err }

// Permanent wraps err so ReconnectLoop stops with it.
func Permanent(err error) error { return &PermanentError{Err: err} }

// RetryAfterError makes ReconnectLoop wait D, plus up to a tenth of it
// at random, before the next attempt instead of its backoff: for a
// failure that retrying sooner cannot fix.
type RetryAfterError struct {
	Err error
	D   time.Duration
}

func (e *RetryAfterError) Error() string { return e.Err.Error() }
func (e *RetryAfterError) Unwrap() error { return e.Err }

// RetryAfter wraps err so ReconnectLoop retries after d (plus jitter).
func RetryAfter(err error, d time.Duration) error { return &RetryAfterError{Err: err, D: d} }

// ReadLinkDrain decodes a STREAM_TYPE_LINK_DRAIN header's metadata
// and closes the stream (nothing else flows on it).
func ReadLinkDrain(hdr *v2pb.StreamHeader, stream io.Closer) (within time.Duration, reason string, err error) {
	defer func() { _ = stream.Close() }()
	var m v2pb.LinkDrain
	if err := proto.Unmarshal(hdr.GetMetadata(), &m); err != nil {
		return 0, "", err
	}
	return time.Duration(m.GetReconnectWithinMs()) * time.Millisecond, m.GetReason(), nil
}
