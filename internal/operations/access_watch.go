package operations

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/storage"
)

// A terminal or a file transfer runs for minutes to days after the
// operation that authorized it. Its handle therefore checks again, while
// it is in use, that the caller may still do this on the host, and ends
// the context its agent streams are bound to once they may not.
const (
	accessRecheckInterval = 15 * time.Second
	accessRecheckTimeout  = 10 * time.Second
	// accessUnknownFor is how long the check may fail to give an answer
	// (the database is down) before that counts as a no.
	accessUnknownFor = 5 * time.Minute
)

// ErrAccessEnded ends a stream whose caller signed out or lost the
// permission it was opened with.
var ErrAccessEnded = errors.New("access ended: signed out, or the permission was withdrawn")

// hostAccess is one caller's access to one host, for as long as a handle
// uses it.
type hostAccess struct {
	check func(context.Context) error
	every time.Duration
}

// newHostAccess is the access call c was just granted on its host.
func (s *Service) newHostAccess(c *Call) *hostAccess {
	caller, action, host := *c.Caller, c.Spec.Action, *c.Host
	every := s.accessRecheck
	if every <= 0 {
		every = accessRecheckInterval
	}
	return &hostAccess{every: every, check: func(ctx context.Context) error {
		return s.mayStillUse(ctx, &caller, action, &host)
	}}
}

// mayStillUse is nil while caller, as they are now, may do action on
// host, as it is now. Only an *authz.Denied is a no.
func (s *Service) mayStillUse(ctx context.Context, caller *Caller, action authz.Action, host *storage.Host) error {
	p := caller.Principal
	if p.Grant != nil {
		return nil // a signed URL: no user behind it, and one file only
	}
	if s.refresh != nil {
		cur, err := s.refresh(ctx, &p)
		if err != nil {
			return err
		}
		p = *cur
	}
	p.BindScopes(caller.Origin == OriginREST)
	now, err := s.db.Hosts().GetByID(ctx, host.ID)
	if errors.Is(err, storage.ErrNotFound) {
		return &authz.Denied{Kind: authz.ErrNotFound, Msg: "the host is gone"}
	}
	if err != nil {
		return fmt.Errorf("host lookup: %w", err)
	}
	return s.authz.Authorize(ctx, &p, action, authz.Resource{
		ProjectID: host.ProjectID,
		Hosts:     []authz.Host{{ID: now.ID, ProjectID: now.ProjectID, AgentID: now.AgentID}},
	})
}

// WatchAccess returns a context that also ends, with the cause
// ErrAccessEnded, when the access is over. The handle's streams are
// opened with it, so they end then too. The caller calls stop when it is
// done with them.
func (a *hostAccess) WatchAccess(parent context.Context) (ctx context.Context, stop func()) {
	ctx, cancel := context.WithCancelCause(parent)
	go func() {
		t := time.NewTicker(a.every)
		defer t.Stop()
		lastYes := time.Now()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
			err := a.checkOnce(ctx)
			if ctx.Err() != nil {
				return
			}
			var no *authz.Denied
			switch {
			case err == nil:
				lastYes = time.Now()
				continue
			case !errors.As(err, &no) && time.Since(lastYes) < accessUnknownFor:
				log.L.WarnContext(ctx, "access.recheck_failed", "error", err.Error())
				continue
			}
			cancel(ErrAccessEnded)
			return
		}
	}()
	return ctx, func() { cancel(nil) }
}

// AccessEnded reports whether ctx, or the context of WatchAccess it comes
// from, ended because the access was over.
func AccessEnded(ctx context.Context) bool {
	return errors.Is(context.Cause(ctx), ErrAccessEnded)
}

func (a *hostAccess) checkOnce(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, accessRecheckTimeout)
	defer cancel()
	return a.check(ctx)
}
