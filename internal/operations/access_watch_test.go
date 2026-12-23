package operations

import (
	"context"
	"errors"
	"testing"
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
