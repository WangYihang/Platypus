package api

import (
	"fmt"
	"testing"
	"time"
)

// loginThrottle's Allow / Record contract is the authoritative
// behaviour for /api/v1/auth/login's rate-limit gate. These tests
// pin the spec at the helper level so the (slower) integration test
// in handler_auth_v1_login_throttle_test.go can stay focused on the
// HTTP path.

func TestLoginThrottle_AllowsWithinBudget(t *testing.T) {
	lt := newLoginThrottle()
	for i := 0; i < loginRateMaxFailures; i++ {
		if !lt.Allow("1.2.3.4", "alice") {
			t.Fatalf("Allow returned false on attempt %d before any failures recorded", i)
		}
		lt.Record("1.2.3.4", "alice", false)
	}
	// Sixth attempt: budget exhausted, must be refused.
	if lt.Allow("1.2.3.4", "alice") {
		t.Fatalf("Allow returned true after %d recorded failures; expected throttle to fire",
			loginRateMaxFailures)
	}
}

func TestLoginThrottle_DifferentKeysIndependent(t *testing.T) {
	lt := newLoginThrottle()
	for i := 0; i < loginRateMaxFailures; i++ {
		_ = lt.Allow("1.2.3.4", "alice")
		lt.Record("1.2.3.4", "alice", false)
	}
	// Same IP, different user → fresh budget.
	if !lt.Allow("1.2.3.4", "bob") {
		t.Errorf("alice's failures locked out bob on the same IP")
	}
	// Same user, different IP → fresh budget.
	if !lt.Allow("9.9.9.9", "alice") {
		t.Errorf("alice's failures from one IP locked her out everywhere")
	}
}

func TestLoginThrottle_SuccessClearsBudget(t *testing.T) {
	lt := newLoginThrottle()
	for i := 0; i < loginRateMaxFailures; i++ {
		_ = lt.Allow("1.2.3.4", "alice")
		lt.Record("1.2.3.4", "alice", false)
	}
	if lt.Allow("1.2.3.4", "alice") {
		t.Fatal("expected to be throttled after 5 failures")
	}
	// A successful auth (e.g. user finally typed the right password
	// from a different session) clears the budget so they aren't
	// punished by the unrelated wave of guesses.
	lt.Record("1.2.3.4", "alice", true)
	if !lt.Allow("1.2.3.4", "alice") {
		t.Error("Record(success) didn't clear the rate-limit budget")
	}
}

func TestLoginThrottle_WindowSlides(t *testing.T) {
	// Drive `now` manually so we can fast-forward past the window
	// without sleeping.
	t0 := time.Date(2026, 4, 27, 0, 0, 0, 0, time.UTC)
	lt := newLoginThrottle()
	now := t0
	lt.now = func() time.Time { return now }

	for i := 0; i < loginRateMaxFailures; i++ {
		_ = lt.Allow("1.2.3.4", "alice")
		lt.Record("1.2.3.4", "alice", false)
	}
	if lt.Allow("1.2.3.4", "alice") {
		t.Fatal("expected throttled at budget")
	}

	// Advance past the window; old failures should age out.
	now = t0.Add(loginRateWindow + time.Second)
	if !lt.Allow("1.2.3.4", "alice") {
		t.Error("Allow still false after window slid past all recorded failures")
	}
}

// Failures for one username add up whatever address they come from:
// past the free failures the username backs off, so rotating client
// addresses does not buy unlimited guesses.
func TestLoginThrottle_UsernameBackoffIgnoresIP(t *testing.T) {
	t0 := time.Date(2026, 4, 27, 0, 0, 0, 0, time.UTC)
	now := t0
	lt := newLoginThrottle()
	lt.now = func() time.Time { return now }
	for i := 0; i < userFreeFailures; i++ {
		ip := fmt.Sprintf("10.0.0.%d", i)
		if !lt.Allow(ip, "alice") {
			t.Fatalf("attempt %d refused before the free failures were used", i)
		}
		lt.Record(ip, "alice", false)
	}
	if !lt.Allow("10.9.9.9", "alice") {
		t.Fatal("the last free failure already locked the username")
	}
	lt.Record("10.9.9.9", "alice", false)
	if lt.Allow("10.9.9.10", "alice") {
		t.Fatal("a fresh address got through the username's backoff")
	}
	if !lt.Allow("10.9.9.10", "bob") {
		t.Error("alice's backoff locked out bob")
	}
	now = now.Add(userBaseLock + time.Second)
	if !lt.Allow("10.9.9.10", "alice") {
		t.Error("still locked after the first backoff elapsed")
	}
}

// The backoff doubles per failure but never exceeds userMaxLock, and
// attempts refused while locked do not extend it: an attacker cannot
// lock a user out for longer than userMaxLock at a time.
func TestLoginThrottle_UsernameBackoffCapped(t *testing.T) {
	if got := userLockFor(1); got != userBaseLock {
		t.Errorf("first lock = %v, want %v", got, userBaseLock)
	}
	if got := userLockFor(2); got != 2*userBaseLock {
		t.Errorf("second lock = %v, want %v", got, 2*userBaseLock)
	}
	if got := userLockFor(1000); got != userMaxLock {
		t.Errorf("lock after many failures = %v, want the cap %v", got, userMaxLock)
	}

	t0 := time.Date(2026, 4, 27, 0, 0, 0, 0, time.UTC)
	now := t0
	lt := newLoginThrottle()
	lt.now = func() time.Time { return now }
	for i := 0; i < userFreeFailures+40; i++ {
		ip := fmt.Sprintf("10.1.%d.%d", i/250, i%250)
		if lt.Allow(ip, "alice") {
			lt.Record(ip, "alice", false)
		}
		now = now.Add(userMaxLock + time.Second) // wait out every lock
	}
	// Refused attempts during a lock change nothing.
	for i := 0; i < 100; i++ {
		_ = lt.Allow("10.2.0.1", "alice")
	}
	now = now.Add(userMaxLock + time.Second)
	if !lt.Allow("10.2.0.2", "alice") {
		t.Fatal("locked longer than userMaxLock")
	}
	// A successful sign-in ends the streak.
	lt.Record("10.2.0.2", "alice", true)
	lt.Record("10.2.0.3", "alice", false)
	if !lt.Allow("10.2.0.4", "alice") {
		t.Error("a success did not reset the username's streak")
	}
}

// A streak is forgotten a day after its last failure.
func TestLoginThrottle_UsernameStreakForgotten(t *testing.T) {
	t0 := time.Date(2026, 4, 27, 0, 0, 0, 0, time.UTC)
	now := t0
	lt := newLoginThrottle()
	lt.now = func() time.Time { return now }
	for i := 0; i <= userFreeFailures; i++ {
		lt.Record(fmt.Sprintf("10.0.0.%d", i), "alice", false)
	}
	if lt.Allow("10.3.0.1", "alice") {
		t.Fatal("expected a lock")
	}
	now = now.Add(userForgetAfter + time.Minute)
	if !lt.Allow("10.3.0.1", "alice") {
		t.Fatal("still locked after the streak should be forgotten")
	}
	lt.Record("10.3.0.1", "alice", false)
	if !lt.Allow("10.3.0.2", "alice") {
		t.Error("an old streak carried over into a new one")
	}
}

// Trying again after RetryAfter works, and a moment earlier does not:
// for the window of an address and for the lock of a username.
func TestLoginThrottle_RetryAfter(t *testing.T) {
	now := time.Date(2026, 4, 27, 0, 0, 0, 0, time.UTC)
	lt := newLoginThrottle()
	lt.now = func() time.Time { return now }
	check := func(ip string, want time.Duration) {
		t.Helper()
		if lt.Allow(ip, "alice") {
			t.Fatal("not throttled")
		}
		wait := lt.RetryAfter(ip, "alice")
		if wait != want {
			t.Fatalf("wait = %s, want %s", wait, want)
		}
		now = now.Add(wait - 1)
		if lt.Allow(ip, "alice") {
			t.Error("allowed before the wait was over")
		}
		now = now.Add(1)
		if !lt.Allow(ip, "alice") || lt.RetryAfter(ip, "alice") != 0 {
			t.Error("still throttled after the wait")
		}
	}
	for range loginRateMaxFailures {
		lt.Record("1.2.3.4", "alice", false)
		now = now.Add(time.Second)
	}
	check("1.2.3.4", loginRateWindow-loginRateMaxFailures*time.Second)
	for i := range userFreeFailures - loginRateMaxFailures + 1 {
		lt.Record(fmt.Sprintf("10.0.0.%d", i), "alice", false)
	}
	check("9.9.9.9", userBaseLock)
}
