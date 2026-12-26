package storage

import (
	"context"
	"testing"
	"time"
)

func TestLoginThrottleRows(t *testing.T) {
	db := openTestDB(t, ":memory:")
	ctx := context.Background()
	r := db.LoginThrottle()
	now := time.Date(2026, 4, 27, 0, 0, 0, 0, time.UTC)
	fail := func(ttl time.Duration) func(*LoginFailures) {
		return func(f *LoginFailures) {
			f.Failures++
			f.Recent = append(f.Recent, now)
			f.LockedUntil = now.Add(time.Second)
			f.Expires = now.Add(ttl)
		}
	}
	for range 2 {
		if _, _, err := r.Update(ctx, now, true, map[string]func(*LoginFailures){"a": fail(time.Minute), "b": fail(time.Hour)}); err != nil {
			t.Fatal(err)
		}
	}
	get := func(id string, at time.Time) LoginFailures {
		t.Helper()
		f, err := r.Get(ctx, at, "none", id)
		if err != nil {
			t.Fatal(err)
		}
		return f[1]
	}
	if f := get("a", now); f.Failures != 2 || len(f.Recent) != 2 || !f.Recent[1].Equal(now) || !f.LockedUntil.Equal(now.Add(time.Second)) {
		t.Errorf("row = %+v", f)
	}
	if f := get("a", now.Add(time.Minute)); f.Failures != 0 || len(f.Recent) != 0 {
		t.Errorf("expired row = %+v, want an empty one", f)
	}
	// Without adding, only the row that exists changes.
	added, skipped, err := r.Update(ctx, now, false, map[string]func(*LoginFailures){"a": fail(time.Minute), "c": fail(time.Minute)})
	if n, cerr := r.Count(ctx); err != nil || cerr != nil || added != 0 || skipped != 1 || n != 2 {
		t.Errorf("added %d, skipped %d, %d rows (%v, %v); want 0, 1, 2", added, skipped, n, err, cerr)
	}
	if err := r.DeleteExpired(ctx, now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if a, b := get("a", now), get("b", now); a.Failures != 0 || b.Failures != 2 {
		t.Errorf("after DeleteExpired: a = %d, b = %d failures, want 0 and 2", a.Failures, b.Failures)
	}
	for _, by := range []time.Duration{-time.Millisecond, 0} {
		if err := r.Forget(ctx, map[string]time.Time{"a": get("b", now).Expires, "b": get("b", now).Expires.Add(by)}); err != nil {
			t.Fatal(err)
		}
		if b := get("b", now); (b.Failures == 0) != (by == 0) {
			t.Errorf("after Forget %v from its end: %d failures", by, b.Failures)
		}
	}
}
