package operations

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/WangYihang/Platypus/internal/authz"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// A check that gives no answer (the database is down) does not end the
// access; a refusal does, and no stream opens afterwards.
func TestHostAccess_Watch(t *testing.T) {
	answers := make(chan error)
	a := &hostAccess{every: time.Millisecond, check: func(ctx context.Context) error {
		select {
		case err := <-answers:
			return err
		case <-ctx.Done():
			return ctx.Err()
		}
	}}
	ctx, stop := a.WatchAccess(context.Background())
	defer stop()

	for _, err := range []error{nil, errors.New("database is down"), nil} {
		answers <- err
	}
	if ctx.Err() != nil {
		t.Fatal("ended without a refusal")
	}
	answers <- &authz.Denied{Kind: authz.ErrForbidden, Msg: "no"}
	waitClosed(t, "the access to end", ctx.Done())
	if !AccessEnded(ctx) {
		t.Errorf("cause = %v, want ErrAccessEnded", context.Cause(ctx))
	}
	const typ = v2pb.StreamType_STREAM_TYPE_FILE_READ
	files := &HostFiles{allowed: map[v2pb.StreamType]bool{typ: true}}
	if _, err := files.OpenContext(ctx, typ, nil, ""); !errors.Is(err, ErrAccessEnded) {
		t.Errorf("a stream opened afterwards: %v, want ErrAccessEnded", err)
	}

	ctx, stop = a.WatchAccess(context.Background())
	stop()
	if ctx.Err() == nil || AccessEnded(ctx) {
		t.Errorf("after stop: %v, cause %v; want an end that is not the access's", ctx.Err(), context.Cause(ctx))
	}
}

// Without an answer the access ends, whatever the check does instead of
// giving one.
func TestHostAccess_EndsWithoutAnswer(t *testing.T) {
	never := make(chan struct{})
	for name, check := range map[string]func(context.Context) error{
		"it fails": func(context.Context) error { return errors.New("database is down") },
		"it takes too long": func(ctx context.Context) error {
			<-ctx.Done()
			return ctx.Err()
		},
		"it hangs and ignores its deadline": func(context.Context) error {
			<-never
			return nil
		},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				never = make(chan struct{})
				defer close(never)
				var bad atomic.Bool
				a := &hostAccess{every: 10 * time.Second, timeout: 5 * time.Second, unknownFor: 30 * time.Second, check: func(ctx context.Context) error {
					if bad.Load() {
						return check(ctx)
					}
					return nil
				}}
				ctx, stop := a.WatchAccess(t.Context())
				defer stop()
				time.Sleep(10*24*time.Hour + time.Second)
				if ctx.Err() != nil {
					t.Fatal("ended while every answer was yes")
				}
				bad.Store(true)
				start := time.Now()
				<-ctx.Done()
				if d := time.Since(start); d < 20*time.Second || d > 30*time.Second || !AccessEnded(ctx) {
					t.Errorf("ended after %s, cause %v; want 30 s after the last yes", d, context.Cause(ctx))
				}
			})
		})
	}
}

// A check that is asked for comes at once, and its reason stays.
func TestHostAccess_ChecksWhenAsked(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		now := make(chan struct{}, 1)
		a := &hostAccess{every: time.Hour, now: now, check: func(context.Context) error { return &accessEnd{TunnelTurnedOff} }}
		ctx, stop := a.WatchAccess(t.Context())
		defer stop()
		start := time.Now()
		now <- struct{}{}
		<-ctx.Done()
		if time.Since(start) != 0 || !AccessEnded(ctx) || AccessEndReason(ctx) != TunnelTurnedOff {
			t.Errorf("ended after %s because %v", time.Since(start), context.Cause(ctx))
		}
	})
}

// Only a yes while the handle is in use counts as a use of the sign-in.
func TestHostAccess_CountsAsUse(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var answer atomic.Pointer[error]
		say := func(err error) { answer.Store(&err) }
		say(nil)
		var used atomic.Int32
		a := &hostAccess{every: 10 * time.Second, check: func(context.Context) error { return *answer.Load() }, used: func(context.Context) { used.Add(1) }}
		step := func(what string, want int32) {
			t.Helper()
			time.Sleep(10*time.Second + time.Millisecond)
			if used := used.Load(); used != want {
				t.Errorf("%s: used %d times, want %d", what, used, want)
			}
		}
		_, stop := a.WatchAccess(t.Context())
		step("open", 1)
		say(errors.New("database is down"))
		step("no answer", 1)
		say(nil)
		stop()
		step("closed", 1)
		ctx, stop := a.WatchAccess(t.Context())
		defer stop()
		say(&authz.Denied{Kind: authz.ErrUnauthenticated, Msg: "revoked"})
		step("revoked", 1)
		if !AccessEnded(ctx) {
			t.Error("still open")
		}
	})
}
