package operations

import (
	"context"
	"errors"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/storage"
)

// need is an action and what it applies to.
type need struct {
	action authz.Action
	res    authz.Resource
}

// refusedWrite is the answer to a caller whose write came too late.
type refusedWrite struct{ err *Error }

func (r *refusedWrite) Error() string { return r.err.Error() }
func (r *refusedWrite) Unwrap() error { return r.err }

// checkWrites makes the writes of c that give access, or go on after it, ask
// again in their transaction whether its session or token lives and its user
// still has the right: either may have ended since authorize.
func (s *Service) checkWrites(ctx context.Context, c *Call) context.Context {
	if c.Caller.TokenID == "" {
		return ctx // the server itself, or somebody who signs in
	}
	return s.checkRights(ctx, c)
}

// checkRights is checkWrites also for a caller without a session: who made an
// account link, when somebody uses it.
func (s *Service) checkRights(ctx context.Context, c *Call) context.Context {
	return storage.WithWriteCheck(ctx, func(ctx context.Context, w *storage.WriteReader) error {
		if err := holdToken(ctx, w, c.Caller.TokenID); err != nil || c.rightsUsed {
			return err
		}
		for _, n := range append([]need{{c.neededAction(), c.Resource}}, c.alsoNeeds...) {
			err := s.authz.StillMay(ctx, w, c.Caller.Principal, n.action, n.res)
			if _, denied := errors.AsType[*authz.Denied](err); denied {
				var e *Error
				errors.As(fromAuthz(err), &e)
				return &refusedWrite{e}
			}
			if err != nil {
				return err
			}
		}
		return nil
	})
}

// mayAct asks what checkWrites asks, right before a call acts on an agent: the
// database cannot take that back. Every operation that does so calls it, itself
// or through callAgent, fanOut or openPluginMgmtTo.
func (s *Service) mayAct(ctx context.Context) error {
	if s.db == nil {
		return nil
	}
	return storage.AskWriteCheck(ctx, s.db)
}

func holdToken(ctx context.Context, w *storage.WriteReader, id string) error {
	if id == "" {
		return nil
	}
	err := w.HoldToken(ctx, id)
	if errors.Is(err, storage.ErrSignedOut) {
		return &refusedWrite{&Error{Kind: apierror.CodeUnauthenticated, Msg: "you were signed out", Err: err}}
	}
	return err
}

// neededAction is what authorize asked for: that of the bulk task, if the call
// is about one.
func (c *Call) neededAction() authz.Action {
	if c.taskAction != "" {
		return c.taskAction
	}
	return c.Spec.Action
}
