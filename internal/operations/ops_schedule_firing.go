package operations

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/resumable"
	"github.com/WangYihang/Platypus/internal/storage"
)

// ScheduledStart is the runner's way to start a firing schedule's jobs
// (resumable.Runner.SetScheduledStart): each one runs the
// start_resumable_job operation as the schedule's creator, so it is
// authorized again (membership, rpc:invoke, the agent in the project),
// rate limited only if the Service has a limiter, and audited with
// origin "schedule". A refusal comes back wrapping
// resumable.ErrFiringDenied; the runner then skips the firing and
// disables the schedule. The refusal's audit row is the denied one the
// operation writes.
func (s *Service) ScheduledStart(ctx context.Context, sc *storage.ResumableJobSchedule, req resumable.StartRequest) (*storage.ResumableJob, error) {
	caller, err := storedCaller(ctx, s.db, sc.CreatedBy, "", OriginSchedule)
	if err != nil {
		return nil, err
	}
	res, err := s.StartResumableJob.Do(ctx, caller, &StartResumableJobRequest{
		Project: sc.ProjectID, AgentID: req.AgentID, PluginID: req.PluginID, Method: req.Method,
		Request: req.Request, PauseMs: req.Pause.Milliseconds(), ScheduleID: sc.ID,
	})
	if err != nil {
		if denied(err) {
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

// storedCaller is the caller the creator of stored work (a schedule, a
// bulk task) would be if they called now: their current global role and,
// when they used a personal access token, that token as it is now. A
// creator who no longer exists is a principal without a role or
// membership, so authorization refuses it; work without a creator is
// unauthenticated; a token that is gone, revoked, expired or someone
// else's is denied.
func storedCaller(ctx context.Context, db *storage.DB, userID, tokenID string, origin Origin) (*Caller, error) {
	c := &Caller{Principal: authz.Principal{UserID: userID}, Origin: origin}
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
	c.Token, c.TokenID, c.Scopes = true, tokenID, pat.Scopes
	c.ScopeMode = authz.TokenScopeMode(pat.Scopes, pat.ScopesEnforced)
	c.BindScopes(origin == OriginREST)
	return c, nil
}
