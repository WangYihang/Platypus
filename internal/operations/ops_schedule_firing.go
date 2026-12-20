package operations

import (
	"context"
	"errors"
	"fmt"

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
	caller, err := s.scheduleCaller(ctx, sc.CreatedBy)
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
	case KindForbidden, KindUnauthenticated, KindNotFound:
		return true
	}
	return false
}

// scheduleCaller is the caller a schedule's creator would be: their
// current global role, no token. A creator who no longer exists is a
// principal without a role or membership, so authorization refuses it;
// a schedule without a creator is unauthenticated.
func (s *Service) scheduleCaller(ctx context.Context, userID string) (*Caller, error) {
	c := &Caller{Principal: authz.Principal{UserID: userID}, Origin: OriginSchedule}
	if userID == "" {
		return c, nil
	}
	u, err := s.db.Users().GetByID(ctx, userID)
	switch {
	case errors.Is(err, storage.ErrNotFound):
		return c, nil
	case err != nil:
		return nil, fmt.Errorf("schedule creator lookup: %w", err)
	}
	c.Username, c.Role = u.Username, u.Role
	return c, nil
}
