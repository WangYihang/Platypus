package api

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/operations"
)

// Allow reports whether an attempt would go ahead, without making one.
func (lt *loginThrottle) Allow(ip, username string) bool {
	_, ok := lt.reserve(ip, username)
	if ok {
		lt.settle(ip, username, operations.LoginUnchecked)
	}
	return ok
}

// Record settles an attempt that had been let through.
func (lt *loginThrottle) Record(ip, username string, success bool) {
	outcome := operations.LoginFailed
	if success {
		outcome = operations.LoginSucceeded
	}
	lt.settle(ip, username, outcome)
}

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

// Trying again after the wait works, and a moment earlier does not:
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
		wait, _ := lt.reserve(ip, "alice")
		if wait != want {
			t.Fatalf("wait = %s, want %s", wait, want)
		}
		now = now.Add(wait - 1)
		if lt.Allow(ip, "alice") {
			t.Error("allowed before the wait was over")
		}
		now = now.Add(1)
		if !lt.Allow(ip, "alice") {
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

// Attempts under way count, and giving them back restores the budget.
func TestLoginThrottle_ParallelAttemptsAreReserved(t *testing.T) {
	lt := newLoginThrottle()
	reserve := func(n int, ip func(i int) string) (ok int) {
		for i := range n {
			if _, granted := lt.reserve(ip(i), "alice"); granted {
				ok++
			}
		}
		return ok
	}
	one := func(int) string { return "1.2.3.4" }
	if got := reserve(200, one); got != loginRateMaxFailures {
		t.Fatalf("%d parallel attempts from one address, want %d", got, loginRateMaxFailures)
	}
	for range loginRateMaxFailures {
		lt.settle("1.2.3.4", "alice", operations.LoginUnchecked)
	}
	if got := reserve(200, one); got != loginRateMaxFailures {
		t.Fatalf("%d attempts after the first were given back, want %d", got, loginRateMaxFailures)
	}
	for range loginRateMaxFailures {
		lt.settle("1.2.3.4", "alice", operations.LoginSucceeded)
	}

	many := func(i int) string { return fmt.Sprintf("10.0.%d.%d", i/250, i%250) }
	if got := reserve(200, many); got != userFreeFailures+1 {
		t.Fatalf("%d parallel attempts for one name from many addresses, want %d", got, userFreeFailures+1)
	}
	if len(lt.pending) != userFreeFailures+1 || lt.pendingUsers["alice"] != userFreeFailures+1 {
		t.Errorf("attempts under way = %v", lt.pendingUsers)
	}
	for i := range userFreeFailures + 1 {
		lt.settle(many(i), "alice", operations.LoginFailed)
	}
	if len(lt.pending)+len(lt.pendingAddrs)+len(lt.pendingUsers) != 0 {
		t.Errorf("settled attempts are still counted: %v %v %v", lt.pending, lt.pendingAddrs, lt.pendingUsers)
	}
}

// When a lock ends, a failed attempt does not shut out a successful one
// made at the same moment.
func TestLoginThrottle_ParallelAttemptsAfterLock(t *testing.T) {
	now := time.Date(2026, 4, 27, 0, 0, 0, 0, time.UTC)
	lt := newLoginThrottle()
	lt.now = func() time.Time { return now }
	for i := range userFreeFailures + 1 {
		lt.Record(fmt.Sprintf("10.0.0.%d", i), "alice", false)
	}
	if wait, ok := lt.reserve("192.0.2.1", "alice"); ok || wait != userBaseLock {
		t.Fatalf("locked name: ok=%v, wait %v; want %v", ok, wait, userBaseLock)
	}
	now = now.Add(userBaseLock + time.Second)
	if _, ok := lt.reserve("10.0.0.99", "alice"); !ok {
		t.Fatal("still locked")
	}
	if _, ok := lt.reserve("192.0.2.1", "alice"); !ok {
		t.Fatal("an attempt under way shut out another")
	}
	lt.settle("192.0.2.1", "alice", operations.LoginSucceeded)
	lt.settle("10.0.0.99", "alice", operations.LoginFailed)
	if !lt.Allow("192.0.2.1", "alice") {
		t.Error("the user's success did not end the streak")
	}
}

// One address has a limit over all names; who signed in from there
// before still can, and other addresses are not affected.
func TestLoginThrottle_AddressLimit(t *testing.T) {
	now := time.Date(2026, 4, 27, 0, 0, 0, 0, time.UTC)
	lt := newLoginThrottle()
	lt.now = func() time.Time { return now }
	lt.Record("192.0.2.1", "alice", true)
	checked := 0
	for i := range 200 {
		if name := fmt.Sprintf("u%d", i); lt.Allow("192.0.2.1", name) {
			lt.Record("192.0.2.1", name, false)
			checked++
		}
	}
	if checked != addrMaxFailures {
		t.Fatalf("%d names checked from one address, want %d", checked, addrMaxFailures)
	}
	if !lt.Allow("192.0.2.1", "alice") {
		t.Error("alice, who signed in from this address, is limited too")
	}
	if wait, ok := lt.reserve("192.0.2.1", "new"); ok || wait != loginRateWindow {
		t.Errorf("newcomer: ok=%v, wait %v; want refused for %v", ok, wait, loginRateWindow)
	}
	if !lt.Allow("192.0.2.2", "new") {
		t.Error("another address is locked out")
	}
	now = now.Add(loginRateWindow + time.Second)
	if !lt.Allow("192.0.2.1", "new") {
		t.Error("still refused after the window")
	}
}

func TestAddressBlock(t *testing.T) {
	for in, want := range map[string]string{
		"192.0.2.1":            "192.0.2.1",
		"::ffff:192.0.2.1":     "192.0.2.1",
		"2001:db8:1:2:3::4":    "2001:db8:1:2::/64",
		"2001:db8:1:2:ffff::1": "2001:db8:1:2::/64",
		"fe80::1%eth0":         "fe80::/64",
		"":                     "",
		"unix":                 "unix",
	} {
		if got := addressBlock(in); got != want {
			t.Errorf("addressBlock(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestPasswordGate(t *testing.T) {
	ctx := context.Background()
	g := newPasswordGate(3)
	g.maxWait = 20 * time.Millisecond
	for range 2 {
		if !g.acquire(ctx, "a") {
			t.Fatal("free slot refused")
		}
	}
	if g.acquire(ctx, "a") {
		t.Fatal("one address got every slot")
	}
	if !g.acquire(ctx, "b") {
		t.Fatal("another address got no slot")
	}
	if g.acquire(ctx, "c") {
		t.Fatal("more checks than slots")
	}
	g.maxWait = time.Minute
	got := make(chan bool, 1)
	go func() { got <- g.acquire(ctx, "c") }()
	g.release("a")
	if !<-got {
		t.Fatal("a freed slot did not reach the waiter")
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if g.acquire(canceled, "d") {
		t.Fatal("a caller that is gone got a slot")
	}
	for _, addr := range []string{"a", "b", "c"} {
		g.release(addr)
	}
	if g.free != 3 || len(g.waiting) != 0 || len(g.inUse) != 0 {
		t.Fatalf("after all releases: free=%d waiting=%d inUse=%v", g.free, len(g.waiting), g.inUse)
	}

	// Never more at once than there are slots.
	var mu sync.Mutex
	running, most := 0, 0
	var wg sync.WaitGroup
	for i := range 60 {
		wg.Go(func() {
			addr := fmt.Sprint(i % 7)
			if !g.acquire(ctx, addr) {
				t.Error("refused with time to wait")
				return
			}
			mu.Lock()
			running++
			most = max(most, running)
			mu.Unlock()
			time.Sleep(time.Millisecond)
			mu.Lock()
			running--
			mu.Unlock()
			g.release(addr)
		})
	}
	wg.Wait()
	if most > 3 {
		t.Errorf("%d checks at once, want at most 3", most)
	}
}
