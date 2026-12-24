package operations

import (
	"context"
	"errors"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/storage"
)

// refusedWrite is the answer to a caller whose write came too late.
type refusedWrite struct{ err *Error }

func (r *refusedWrite) Error() string { return r.err.Error() }
func (r *refusedWrite) Unwrap() error { return r.err }

// checkWrites makes the writes of c that give access, or go on after it, ask
// again in their transaction whether its session or token lives: it may have
// ended since authorize.
func (s *Service) checkWrites(ctx context.Context, c *Call) context.Context {
	return storage.WithWriteCheck(ctx, func(ctx context.Context, w *storage.WriteReader) error {
		id := c.Caller.TokenID
		if id == "" {
			return nil // the server itself, or somebody who signs in
		}
		err := w.HoldToken(ctx, id)
		if errors.Is(err, storage.ErrSignedOut) {
			return &refusedWrite{&Error{Kind: apierror.CodeUnauthenticated, Msg: "you were signed out", Err: err}}
		}
		return err
	})
}
