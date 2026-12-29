package operations

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/resumable"
	"github.com/WangYihang/Platypus/internal/schedule"
	"github.com/WangYihang/Platypus/internal/signin"
	"github.com/WangYihang/Platypus/internal/storage"
)

// ScheduledStart starts the jobs of a due schedule
// (resumable.Runner.SetScheduledStart), each as start_resumable_job of the
// schedule's creator, so that it is authorized again and audited with the
// origin "schedule". A refusal wraps resumable.ErrFiringDenied, on which the
// runner disables the schedule.
func (s *Service) ScheduledStart(ctx context.Context, sc *storage.ResumableJobSchedule, req resumable.StartRequest) (*storage.ResumableJob, error) {
	caller, err := storedCaller(ctx, s.db, sc.CreatedBy, "", OriginSchedule)
	if err != nil {
		return nil, err
	}
	// A schedule for all hosts is for those its creator sees now. Asked here, so
	// that no activity row names another.
	if sc.AgentID != "" {
		return s.scheduledStart(ctx, caller, sc, req)
	}
	if may, err := s.accessInProject(ctx, caller, authz.RPCInvoke, sc.ProjectID); err == nil {
		seen, err := s.db.Hosts().Reached(ctx, may.Hosts, req.HostID)
		if err != nil {
			return nil, err
		}
		if !seen[req.HostID] {
			return nil, resumable.ErrHostHidden
		}
	}
	return s.scheduledStart(ctx, caller, sc, req)
}

func (s *Service) scheduledStart(ctx context.Context, caller *Caller, sc *storage.ResumableJobSchedule, req resumable.StartRequest) (*storage.ResumableJob, error) {
	res, err := s.StartResumableJob.Do(ctx, caller, &StartResumableJobRequest{
		Project: sc.ProjectID, AgentID: req.AgentID, PluginID: req.PluginID, Method: req.Method,
		Request: req.Request, PauseMs: req.Pause.Milliseconds(), ScheduleID: sc.ID,
	})
	if err != nil {
		// Arguments that are refused now are refused at the next firing too.
		_, badArgument := errors.AsType[*core.PluginArgumentError](err)
		if denied(err) || badArgument {
			return nil, fmt.Errorf("%w: %s", resumable.ErrFiringDenied, err.Error())
		}
		return nil, err
	}
	return res.Job, nil
}

// denied reports a refusal by authorization (not a rate limit or a
// failed lookup).
func denied(err error) bool {
	if !Refused(err) {
		return false
	}
	switch KindOf(err) {
	case apierror.CodeForbidden, apierror.CodeUnauthenticated, apierror.CodeNotFound:
		return true
	}
	return false
}

// storedCaller is the creator of a schedule or bulk task as a caller now: with
// the current role and, if they used a token, that token as it is now. A
// creator who is gone has no role and is refused; work without a creator is
// unauthenticated; a creator without access and a token that is gone, revoked,
// expired or another's are denied.
func storedCaller(ctx context.Context, db *storage.DB, userID, tokenID string, origin Origin) (*Caller, error) {
	c := &Caller{UserID: userID, Origin: origin}
	if userID == "" {
		return c, nil
	}
	u, err := db.Users().GetByID(ctx, userID)
	switch {
	case errors.Is(err, storage.ErrNotFound):
		return c, nil
	case err != nil:
		return nil, fmt.Errorf("creator lookup: %w", err)
	}
	err = signin.Access(ctx, db, userID)
	if no, ok := errors.AsType[*signin.Refused](err); ok {
		return nil, &authz.Denied{Kind: authz.ErrForbidden, Msg: no.Msg}
	}
	if err != nil {
		return nil, fmt.Errorf("creator access: %w", err)
	}
	c.Username, c.Role = u.Username, u.Role
	if tokenID == "" {
		return c, nil
	}
	pat, err := db.AuthTokens().GetPAT(ctx, tokenID)
	if err != nil && !errors.Is(err, storage.ErrNotFound) {
		return nil, fmt.Errorf("creator token lookup: %w", err)
	}
	if err != nil || pat.Revoked || pat.UserID != userID || (!pat.ExpiresAt.IsZero() && !time.Now().Before(pat.ExpiresAt)) {
		return nil, &authz.Denied{Kind: authz.ErrForbidden, Msg: "the access token is revoked or expired"}
	}
	c.SetToken(tokenID, pat.Scopes, pat.Projects)
	return c, nil
}

// accessToken is the ID of the access token that c uses, for storedCaller later;
// "" for somebody who is signed in, as what they start outlives the sign-in.
func (c *Caller) accessToken() string {
	if c.Token {
		return c.TokenID
	}
	return ""
}

// nextRun checks a schedule that a user chose and returns it with when it is
// due next, 0 for never.
func nextRun(wanted storage.Schedule, now time.Time) (storage.Schedule, int64, error) {
	s, err := schedule.Normalize(wanted)
	if err != nil {
		return s, 0, Errorf(apierror.CodeInvalidArgument, "%v", err)
	}
	next, err := schedule.Next(s, now)
	if err != nil {
		return s, 0, Errorf(apierror.CodeInvalidArgument, "%v", err)
	}
	if next.IsZero() {
		return s, 0, nil
	}
	return s, next.UnixMilli(), nil
}
