package storage_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
)

var loginThrottleTestPolicy = storage.LoginThrottlePolicy{
	Window:       60 * time.Second,
	MaxFailures:  5,
	FreeFailures: 10,
	BaseLock:     30 * time.Second,
	MaxLock:      15 * time.Minute,
	ForgetAfter:  24 * time.Hour,
}

func TestLoginThrottleRepo_AddressWindow(t *testing.T) {
	db := storage.OpenTestDB(t, ":memory:")
	repo := db.LoginThrottle()
	ctx := context.Background()
	now := time.Unix(1_700_000_000, 0)

	if ok, err := repo.Allow(ctx, "10.0.0.1", "alice", now, loginThrottleTestPolicy); err != nil || !ok {
		t.Fatalf("Allow fresh: ok=%v err=%v", ok, err)
	}
	for i := 0; i < loginThrottleTestPolicy.MaxFailures; i++ {
		if err := repo.RecordFailure(ctx, "10.0.0.1", "alice", now, loginThrottleTestPolicy); err != nil {
			t.Fatalf("RecordFailure %d: %v", i, err)
		}
	}
	if ok, err := repo.Allow(ctx, "10.0.0.1", "alice", now, loginThrottleTestPolicy); err != nil || ok {
		t.Fatalf("Allow at limit: ok=%v err=%v, want false", ok, err)
	}
	if ok, err := repo.Allow(ctx, "10.0.0.2", "alice", now, loginThrottleTestPolicy); err != nil || !ok {
		t.Fatalf("Allow other address: ok=%v err=%v, want true", ok, err)
	}
	if ok, err := repo.Allow(ctx, "10.0.0.1", "bob", now, loginThrottleTestPolicy); err != nil || !ok {
		t.Fatalf("Allow other username: ok=%v err=%v, want true", ok, err)
	}
	later := now.Add(loginThrottleTestPolicy.Window + time.Second)
	if ok, err := repo.Allow(ctx, "10.0.0.1", "alice", later, loginThrottleTestPolicy); err != nil || !ok {
		t.Fatalf("Allow after window: ok=%v err=%v, want true", ok, err)
	}

	if err := repo.RecordSuccess(ctx, "10.0.0.1", "alice"); err != nil {
		t.Fatalf("RecordSuccess: %v", err)
	}
	if ok, err := repo.Allow(ctx, "10.0.0.1", "alice", now, loginThrottleTestPolicy); err != nil || !ok {
		t.Fatalf("Allow after success: ok=%v err=%v, want true", ok, err)
	}
}

func TestLoginThrottleRepo_UsernameBackoff(t *testing.T) {
	db := storage.OpenTestDB(t, ":memory:")
	repo := db.LoginThrottle()
	ctx := context.Background()
	now := time.Unix(1_700_000_000, 0)

	// Ten failures from rotating addresses are free: no username lock yet.
	for i := 0; i < loginThrottleTestPolicy.FreeFailures; i++ {
		ip := fmt.Sprintf("10.0.%d.%d", i/10, i%10)
		if err := repo.RecordFailure(ctx, ip, "alice", now, loginThrottleTestPolicy); err != nil {
			t.Fatalf("RecordFailure %d: %v", i, err)
		}
	}
	if ok, err := repo.Allow(ctx, "10.0.9.9", "alice", now, loginThrottleTestPolicy); err != nil || !ok {
		t.Fatalf("Allow after free failures: ok=%v err=%v, want true", ok, err)
	}

	// The next failure locks alice for 30s regardless of the address.
	if err := repo.RecordFailure(ctx, "10.0.9.9", "alice", now, loginThrottleTestPolicy); err != nil {
		t.Fatalf("RecordFailure lock: %v", err)
	}
	if ok, err := repo.Allow(ctx, "10.0.9.10", "alice", now, loginThrottleTestPolicy); err != nil || ok {
		t.Fatalf("Allow during 30s lock: ok=%v err=%v, want false", ok, err)
	}
	if ok, err := repo.Allow(ctx, "10.0.9.10", "alice", now.Add(29*time.Second), loginThrottleTestPolicy); err != nil || ok {
		t.Fatalf("Allow 1s before unlock: ok=%v err=%v, want false", ok, err)
	}
	if ok, err := repo.Allow(ctx, "10.0.9.10", "alice", now.Add(30*time.Second), loginThrottleTestPolicy); err != nil || !ok {
		t.Fatalf("Allow at unlock: ok=%v err=%v, want true", ok, err)
	}

	// Another failure doubles the lock to 60s.
	later := now.Add(30 * time.Second)
	if err := repo.RecordFailure(ctx, "10.0.9.10", "alice", later, loginThrottleTestPolicy); err != nil {
		t.Fatalf("RecordFailure double: %v", err)
	}
	if ok, err := repo.Allow(ctx, "10.0.9.11", "alice", later.Add(60*time.Second-time.Millisecond), loginThrottleTestPolicy); err != nil || ok {
		t.Fatalf("Allow before 60s lock ends: ok=%v err=%v, want false", ok, err)
	}
	if ok, err := repo.Allow(ctx, "10.0.9.11", "alice", later.Add(60*time.Second), loginThrottleTestPolicy); err != nil || !ok {
		t.Fatalf("Allow after 60s lock: ok=%v err=%v, want true", ok, err)
	}

	// A stale streak is forgotten; the next failure starts over without a lock.
	stale := later.Add(loginThrottleTestPolicy.ForgetAfter + time.Second)
	if err := repo.RecordFailure(ctx, "10.0.9.12", "alice", stale, loginThrottleTestPolicy); err != nil {
		t.Fatalf("RecordFailure after forget: %v", err)
	}
	if ok, err := repo.Allow(ctx, "10.0.9.13", "alice", stale, loginThrottleTestPolicy); err != nil || !ok {
		t.Fatalf("Allow after streak forgotten: ok=%v err=%v, want true", ok, err)
	}
}

func TestLoginThrottleRepo_BackoffCaps(t *testing.T) {
	got := loginThrottleTestPolicy.UserLockFor(1)
	if got != 30*time.Second {
		t.Fatalf("UserLockFor(1) = %v, want 30s", got)
	}
	if got := loginThrottleTestPolicy.UserLockFor(2); got != 60*time.Second {
		t.Fatalf("UserLockFor(2) = %v, want 60s", got)
	}
	if got := loginThrottleTestPolicy.UserLockFor(100); got != 15*time.Minute {
		t.Fatalf("UserLockFor(100) = %v, want 15m", got)
	}
}

func TestLoginThrottleRepo_PrunesExpiredRows(t *testing.T) {
	db := storage.OpenTestDB(t, ":memory:")
	repo := db.LoginThrottle()
	ctx := context.Background()
	now := time.Unix(1_700_000_000, 0)

	if err := repo.RecordFailure(ctx, "10.0.0.1", "old-user", now, loginThrottleTestPolicy); err != nil {
		t.Fatalf("RecordFailure old-user: %v", err)
	}
	if err := repo.RecordFailure(ctx, "10.0.0.1", "old-user", now, loginThrottleTestPolicy); err != nil {
		t.Fatalf("RecordFailure old-user 2: %v", err)
	}
	later := now.Add(loginThrottleTestPolicy.ForgetAfter + time.Second)
	if err := repo.RecordFailure(ctx, "10.0.0.2", "new-user", later, loginThrottleTestPolicy); err != nil {
		t.Fatalf("RecordFailure new-user: %v", err)
	}
	var failures, users int
	if err := db.DB.QueryRow(`SELECT COUNT(*) FROM login_throttle_failures`).Scan(&failures); err != nil {
		t.Fatalf("count failures: %v", err)
	}
	if failures != 1 {
		t.Fatalf("login_throttle_failures rows = %d, want 1", failures)
	}
	if err := db.DB.QueryRow(`SELECT COUNT(*) FROM login_throttle_users`).Scan(&users); err != nil {
		t.Fatalf("count users: %v", err)
	}
	if users != 1 {
		t.Fatalf("login_throttle_users rows = %d, want 1", users)
	}
}
