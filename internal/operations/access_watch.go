package operations

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/storage"
)

// A terminal, a file transfer or a tunnel runs for minutes to days after
// the operation that authorized it. Its handle therefore checks again,
// while it is in use, that the caller may still do this on the host, and
// ends the context its agent streams are bound to once they may not.
const (
	accessRecheckInterval = 15 * time.Second
	accessRecheckTimeout  = 10 * time.Second
	// accessUnknownFor is how long the check may give no answer (the
	// database is down, the check hangs) before that counts as a no.
	accessUnknownFor = 5 * time.Minute
)

// ErrAccessEnded ends a stream whose caller signed out or lost the
// permission it was opened with.
var ErrAccessEnded = errors.New("access ended: signed out, or the permission was withdrawn")

// accessEnd ends a stream for a reason (Tunnel…) that a check found.
type accessEnd struct{ reason string }

func (e *accessEnd) Error() string { return "access ended: " + e.reason }
func (e *accessEnd) Unwrap() error { return ErrAccessEnded }

// endReason is why err, the answer of a check, ends the access, or "".
func endReason(err error) string {
	var end *accessEnd
	var no *authz.Denied
	switch {
	case errors.As(err, &end):
		return end.reason
	case errors.As(err, &no), errors.Is(err, ErrAccessEnded):
		return TunnelAccessEnded
	}
	return ""
}

// hostAccess is one caller's access to one host, or to the backup of the
// server, for as long as a handle uses it.
type hostAccess struct {
	// check says no with an *authz.Denied or an error that is an
	// ErrAccessEnded, which is then the cause. Another error is no answer.
	check func(context.Context) error
	every time.Duration
	// timeout and unknownFor are accessRecheckTimeout and
	// accessUnknownFor unless set.
	timeout, unknownFor time.Duration
	// now, if set, asks for a check before the next is due.
	now <-chan struct{}
	// tunnels, if set and now is not, asks for one when a right may have ended.
	tunnels *Tunnels
	// used, if set, is told of each yes while the handle is in use.
	used func(context.Context)
	// work, if set, lists the handle as work on the host until its context ends.
	work func(context.Context)
	// WorkID is the ID of that work, and listed what the list has of it.
	WorkID string
	listed *storage.HostWork
}

// newHostAccess is the access call c was just granted on its host, for work of
// this kind (storage.Work…), or "" for what nobody needs to see.
func (s *Service) newHostAccess(c *Call, work string) *hostAccess {
	caller, action, host, as, w := *c.Caller, c.Spec.Action, *c.Host, c.As, c.work(work)
	return &hostAccess{every: s.recheckEvery(), tunnels: s.tunnels, WorkID: w.ID, listed: w, work: func(ctx context.Context) { s.noteWork(ctx, w) }, check: func(ctx context.Context) error {
		now, err := s.mayStillUse(ctx, &caller, action, &host)
		if err == nil && now != as {
			return ErrAccessEnded // the role has another user of the host
		}
		return err
	}}
}

// newUsedAccess is one that counts as a use of the caller's sign-in while it is
// watched: that of a terminal or a desktop, where somebody works.
func (s *Service) newUsedAccess(c *Call, work string) *hostAccess {
	a, p := s.newHostAccess(c, work), c.Caller.Principal
	if s.keepSignedIn != nil && c.Caller.Grant == nil {
		a.used = func(ctx context.Context) {
			ctx, cancel := context.WithTimeout(ctx, accessRecheckTimeout)
			defer cancel()
			if err := s.keepSignedIn(ctx, &p); err != nil && ctx.Err() == nil {
				log.L.WarnContext(ctx, "access.keep_signed_in_failed", "error", err.Error())
			}
		}
	}
	return a
}

func (s *Service) recheckEvery() time.Duration {
	if s.accessRecheck <= 0 {
		return accessRecheckInterval
	}
	return s.accessRecheck
}

// mayStillUse is nil while caller, as they are now, may do action on
// host, as it is now, and says as whom. Only an *authz.Denied or an *accessEnd
// is a no.
func (s *Service) mayStillUse(ctx context.Context, caller *Caller, action authz.Action, host *storage.Host) (authz.HostUser, error) {
	if caller.Grant != nil {
		return caller.Grant.As, nil // a signed URL: whoever has it may use it, for one file only
	}
	p, err := s.principalNow(ctx, caller)
	if err != nil {
		return authz.HostUser{}, err
	}
	now, err := s.db.Hosts().GetByID(ctx, host.ID)
	if errors.Is(err, storage.ErrNotFound) {
		return authz.HostUser{}, &accessEnd{TunnelEndedByUser} // deleted with its project
	}
	if err != nil {
		return authz.HostUser{}, fmt.Errorf("host lookup: %w", err)
	}
	may, err := s.authz.Authorize(ctx, p, action, authz.Resource{
		ProjectID: host.ProjectID,
		Hosts:     []authz.Host{{ID: now.ID, ProjectID: now.ProjectID, AgentID: now.AgentID}},
	})
	var no *authz.Denied
	if errors.As(err, &no) {
		// A project goes with its hosts and its roles, perhaps since the look above.
		if _, gone := s.db.Hosts().GetByID(ctx, host.ID); errors.Is(gone, storage.ErrNotFound) {
			err = &accessEnd{TunnelEndedByUser}
		}
	}
	return may.As, err
}

// principalNow is a signed-in caller as they are now.
func (s *Service) principalNow(ctx context.Context, caller *Caller) (*authz.Principal, error) {
	p := caller.Principal
	if s.refresh != nil {
		cur, err := s.refresh(ctx, &p, caller.IP)
		if err != nil {
			return nil, err
		}
		p = *cur
	}
	return &p, nil
}

// WatchAccess returns a context that also ends, with a cause that is an
// ErrAccessEnded, when the access is over. The handle's streams are
// opened with it, so they end then too. The caller calls stop when it is
// done with them.
func (a *hostAccess) WatchAccess(parent context.Context) (ctx context.Context, stop func()) {
	ctx, cancel := context.WithCancelCause(parent)
	unknownFor := cmp.Or(a.unknownFor, accessUnknownFor)
	// Only a yes sets it again. So the access also ends if the check
	// never returns.
	expiry := time.AfterFunc(unknownFor, func() { cancel(ErrAccessEnded) })
	if a.work != nil {
		a.work(ctx)
	}
	now, unwatch := a.now, func() {}
	if now == nil && a.tunnels != nil {
		p := newPoke()
		now, unwatch = p, a.tunnels.watch(p)
	}
	go func() {
		defer expiry.Stop()
		defer unwatch()
		t := time.NewTicker(a.every)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			case <-now:
			}
			asked := time.Now()
			err := a.checkOnce(ctx)
			var no *authz.Denied
			switch {
			case ctx.Err() != nil:
				return
			case err == nil:
				expiry.Reset(unknownFor - time.Since(asked))
				if a.used != nil {
					a.used(ctx)
				}
			case errors.Is(err, ErrAccessEnded):
				cancel(err)
			case errors.As(err, &no):
				cancel(ErrAccessEnded)
			default:
				log.L.WarnContext(ctx, "access.recheck_failed", "error", err.Error())
			}
		}
	}()
	return ctx, func() { cancel(nil) }
}

// AccessEnded reports whether ctx, or the context of WatchAccess it comes
// from, ended because the access was over.
func AccessEnded(ctx context.Context) bool {
	return errors.Is(context.Cause(ctx), ErrAccessEnded)
}

// AccessEndReason is why the access of such a context was over, or "".
func AccessEndReason(ctx context.Context) string { return endReason(context.Cause(ctx)) }

// EndReason checks now, and is why the access is over, or "".
func (a *hostAccess) EndReason(ctx context.Context) string { return endReason(a.checkOnce(ctx)) }

func (a *hostAccess) checkOnce(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, cmp.Or(a.timeout, accessRecheckTimeout))
	defer cancel()
	return a.check(ctx)
}
