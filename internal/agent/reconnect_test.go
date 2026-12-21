package agent

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/link"
)

// top always draws the largest value, exposing the ceiling.
func top(n int64) int64 { return n - 1 }

func TestBackoffFullJitterCeilings(t *testing.T) {
	b := &Backoff{Base: time.Second, Cap: 10 * time.Second, Rand: top}
	want := []time.Duration{1, 2, 4, 8, 10, 10}
	for i, w := range want {
		if got := b.Next() + time.Nanosecond; got != w*time.Second {
			t.Fatalf("attempt %d: ceiling %s; want %s", i, got, w*time.Second)
		}
	}
	b.Reset()
	if got := b.Next() + time.Nanosecond; got != time.Second {
		t.Fatalf("after Reset: ceiling %s; want 1s", got)
	}
}

func TestBackoffIsRandomBelowCeiling(t *testing.T) {
	b := &Backoff{Base: time.Second, Cap: time.Minute}
	seen := map[time.Duration]bool{}
	for range 200 {
		b.Reset()
		d := b.Next()
		if d < 0 || d >= time.Second {
			t.Fatalf("first delay %s outside [0, 1s)", d)
		}
		seen[d.Truncate(100*time.Millisecond)] = true
	}
	if len(seen) < 5 { // 10 buckets; full jitter spreads over most
		t.Fatalf("delays not spread: %d buckets", len(seen))
	}
}

func TestBackoffDrainNotice(t *testing.T) {
	b := &Backoff{Base: time.Second, Cap: time.Minute, Rand: top}
	for range 5 {
		b.Next() // a run of failures
	}
	b.Drained(3 * time.Second)
	if got := b.Next() + time.Nanosecond; got != 3*time.Second {
		t.Fatalf("after a drain notice: ceiling %s; want 3s", got)
	}
	if got := b.Next() + time.Nanosecond; got != time.Second {
		t.Fatalf("after the drained delay: ceiling %s; want the schedule from 1s", got)
	}
	b.Drained(time.Hour)
	if got := b.Next() + time.Nanosecond; got != maxDrainDelay {
		t.Fatalf("an oversized drain bound: %s; want capped at %s", got, maxDrainDelay)
	}
}

func TestReconnectLoop(t *testing.T) {
	b := &Backoff{Base: time.Millisecond, Cap: 4 * time.Millisecond}
	fatal := errors.New("re-enroll")
	calls := 0
	var notified []error
	err := ReconnectLoop(t.Context(), b, func() (time.Duration, error) {
		calls++
		switch calls {
		case 1:
			return 0, errors.New("dial")
		case 2:
			return StableLinkAfter, nil // a long link, then a clean close
		default:
			return 0, Permanent(fatal)
		}
	}, func(err error, _ time.Duration) { notified = append(notified, err) })
	if !errors.Is(err, fatal) || calls != 3 || len(notified) != 2 {
		t.Fatalf("err=%v calls=%d notified=%v", err, calls, notified)
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := ReconnectLoop(ctx, b, func() (time.Duration, error) { return 0, errors.New("x") }, nil); err != nil {
		t.Fatalf("cancelled loop: %v", err)
	}
}

// The agent takes the server's drain notice; without a handler it
// rejects the stream type, as an older agent does.
func TestServeLinkDrainNotice(t *testing.T) {
	for _, withHandler := range []bool{true, false} {
		a, c := net.Pipe()
		srvCh := make(chan *link.Session, 1)
		go func() { s, _ := link.NewServerSession(a); srvCh <- s }()
		agentSess, err := link.NewClientSession(c)
		if err != nil {
			t.Fatal(err)
		}
		srv := <-srvCh
		got := make(chan time.Duration, 1)
		deps := AgentHandlerDeps{}
		if withHandler {
			deps.OnDrain = func(within time.Duration, reason string) {
				if reason != "shutdown" {
					t.Errorf("reason %q", reason)
				}
				got <- within
			}
		}
		ctx, cancel := context.WithCancel(t.Context())
		go func() { _ = ServeLink(ctx, agentSess, deps) }()
		start := time.Now()
		if err := srv.SendDrain(1500*time.Millisecond, "shutdown", 2*time.Second); err != nil {
			t.Fatal(err)
		}
		if time.Since(start) > time.Second {
			t.Errorf("SendDrain waited %s for the agent", time.Since(start))
		}
		if withHandler {
			if w := <-got; w != 1500*time.Millisecond {
				t.Fatalf("within %s", w)
			}
		}
		cancel()
		_ = srv.Close()
	}
}

// RetryAfter replaces the backoff schedule with its own delay, plus
// up to 10% jitter, and the loop keeps going.
func TestReconnectLoopRetryAfter(t *testing.T) {
	b := &Backoff{Base: time.Millisecond, Cap: time.Millisecond, Rand: func(n int64) int64 { return n - 1 }}
	expired := errors.New("certificate expired")
	calls := 0
	var nexts []time.Duration
	err := ReconnectLoop(t.Context(), b, func() (time.Duration, error) {
		calls++
		if calls == 1 {
			return 0, RetryAfter(expired, 20*time.Millisecond)
		}
		return 0, Permanent(errors.New("stop"))
	}, func(err error, next time.Duration) {
		if !errors.Is(err, expired) {
			t.Errorf("notified %v, want the wrapped error", err)
		}
		nexts = append(nexts, next)
	})
	if err == nil || calls != 2 || len(nexts) != 1 {
		t.Fatalf("err=%v calls=%d nexts=%v", err, calls, nexts)
	}
	if nexts[0] < 20*time.Millisecond || nexts[0] >= 22*time.Millisecond {
		t.Fatalf("next = %s, want 20ms plus under 10%% jitter", nexts[0])
	}
}
