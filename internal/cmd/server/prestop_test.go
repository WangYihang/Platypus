package server

import (
	"testing"
	"time"
)

func TestRunPreStopSleepsForDelay(t *testing.T) {
	var got time.Duration
	old := sleep
	sleep = func(d time.Duration) { got = d }
	t.Cleanup(func() { sleep = old })

	if code := runPreStop(preStopCmd{Delay: 7 * time.Second}); code != 0 {
		t.Fatalf("exit code = %d, want 0", code)
	}
	if got != 7*time.Second {
		t.Fatalf("slept %v, want 7s", got)
	}
	got = 0
	if code := runPreStop(preStopCmd{}); code != 0 || got != 0 {
		t.Fatalf("zero delay: code %d slept %v", code, got)
	}
}
