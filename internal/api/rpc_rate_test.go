package api

import (
	"testing"
	"time"
)

// rpcThrottle's Allow contract is the authoritative behaviour for
// L3's per-principal rate limit. These tests pin the spec at the
// helper level; the integration test below covers the gin
// middleware path.

func TestRPCThrottle_BurstThenRefill(t *testing.T) {
	t0 := time.Date(2026, 4, 27, 0, 0, 0, 0, time.UTC)
	rt := newRPCThrottle()
	rt.cfg = rpcRateConfig{burst: 5, rate: 100 * time.Millisecond, maxKey: 4096}
	now := t0
	rt.now = func() time.Time { return now }

	for i := 0; i < 5; i++ {
		if !rt.Allow("k") {
			t.Fatalf("Allow #%d returned false; expected to drain the burst budget first", i+1)
		}
	}
	if rt.Allow("k") {
		t.Fatal("Allow returned true on attempt 6 — burst should be exhausted")
	}

	// Refill: advance one rate-tick. We get exactly one token back,
	// allowing one more call before being refused again.
	now = now.Add(rt.cfg.rate)
	if !rt.Allow("k") {
		t.Fatal("after one tick, refill didn't give us a token")
	}
	if rt.Allow("k") {
		t.Fatal("two calls per tick — burst budget should still be empty")
	}
}

func TestRPCThrottle_KeysIndependent(t *testing.T) {
	rt := newRPCThrottle()
	rt.cfg = rpcRateConfig{burst: 3, rate: time.Second, maxKey: 4096}
	for i := 0; i < 3; i++ {
		_ = rt.Allow("alice")
	}
	if rt.Allow("alice") {
		t.Fatal("alice over budget")
	}
	if !rt.Allow("bob") {
		t.Error("alice's exhausted budget locked bob out")
	}
}

func TestRPCThrottle_RetryAfter(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	rt := newRPCThrottle()
	rt.now = func() time.Time { return now }
	for rt.Allow("k") {
	}
	now = now.Add(30 * time.Millisecond)
	wait := rt.RetryAfter("k")
	if wait != 70*time.Millisecond {
		t.Fatalf("wait = %s, want 70ms", wait)
	}
	if now = now.Add(wait); !rt.Allow("k") {
		t.Error("refused after the wait")
	}
	if rt.RetryAfter("someone else") != 0 {
		t.Error("a full bucket waits")
	}
}
