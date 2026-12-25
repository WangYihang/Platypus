package operations

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"google.golang.org/protobuf/encoding/protojson"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/resumable"
	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// Resumable plugin jobs and their schedules. Reading needs hosts:read.
// Starting, cancelling and scheduling need rpc:invoke, as agents run plugin
// methods, and starting and scheduling also what the method needs
// (plugin_calls.go). Job, schedule and agent must be of the project.

// ResumableRunner drives resumable jobs (*resumable.Runner).
type ResumableRunner interface {
	Start(ctx context.Context, req resumable.StartRequest) (*storage.ResumableJob, error)
	Cancel(ctx context.Context, id string) (bool, error)
	ValidateRequest(pluginID, method string, req []byte) ([]byte, error)
	Config() resumable.Config
}

// MaxResumablePause caps the caller-chosen pause between segments.
const MaxResumablePause = time.Hour

// ListResumableJobsRequest lists a project's jobs, newest first,
// without results. Empty filters match everything; Limit defaults to
// 50 (max 500).
type ListResumableJobsRequest struct {
	Project  string `json:"project"`
	AgentID  string `json:"agent_id,omitempty"`
	HostID   string `json:"host_id,omitempty"`
	PluginID string `json:"plugin_id,omitempty"`
	Method   string `json:"method,omitempty"`
	State    string `json:"state,omitempty"`
	Limit    int    `json:"limit,omitempty"`
}

func (r *ListResumableJobsRequest) scope() Scope { return Scope{Project: r.Project} }

// ResumableJobs are job rows.
type ResumableJobs struct {
	Jobs []*storage.ResumableJob
}

// ResumableJobRequest names one job of a project.
type ResumableJobRequest struct {
	Project string `json:"project"`
	JobID   string `json:"job_id"`
}

func (r *ResumableJobRequest) scope() Scope {
	return Scope{Project: r.Project, Object: &ObjectRef{Kind: ObjectJob, ID: r.JobID}}
}

// ResumableJob is one job row, with its latest result.
type ResumableJob struct {
	Job *storage.ResumableJob
}

// StartResumableJobRequest starts a job on one agent of the project.
// Request is the plugin request as a JSON object (nil for {}); Pause
// 0 uses the server default.
type StartResumableJobRequest struct {
	Project  string          `json:"project"`
	AgentID  string          `json:"agent_id"`
	PluginID string          `json:"plugin_id"`
	Method   string          `json:"method"`
	Request  json.RawMessage `json:"request,omitempty"`
	PauseMs  int64           `json:"pause_ms,omitempty"`
	// ScheduleID is the schedule a firing starts the job for
	// (ScheduledStart).
	ScheduleID string `json:"-"`
}

func (r *StartResumableJobRequest) scope() Scope {
	return Scope{Project: r.Project, Plugin: jobPluginRef(r.PluginID, r.Method, []byte(r.Request))}
}

// jobPluginRef is the plugin call of a job; nil while a request does not
// name one, which the operation refuses.
func jobPluginRef(pluginID, method string, request []byte) *PluginRef {
	if pluginID == "" || method == "" {
		return nil
	}
	return &PluginRef{PluginID: pluginID, Method: method, Payload: request, Job: true}
}

// ActiveJobError is the conflict of a start while the agent already
// runs a job of the same plugin method: JobID names that job when it
// could be found.
type ActiveJobError struct {
	JobID string
}

func (e *ActiveJobError) Error() string { return storage.ErrActiveJobExists.Error() }
func (e *ActiveJobError) Unwrap() error { return storage.ErrActiveJobExists }

// ListResumableSchedulesRequest lists a project's schedules; AgentID
// narrows to that agent's plus the project-wide ones.
type ListResumableSchedulesRequest struct {
	Project string `json:"project"`
	AgentID string `json:"agent_id,omitempty"`
}

func (r *ListResumableSchedulesRequest) scope() Scope { return Scope{Project: r.Project} }

// ResumableSchedules are schedule rows.
type ResumableSchedules struct {
	Schedules []*storage.ResumableJobSchedule
}

// CreateResumableScheduleRequest schedules jobs: Every is once,
// hourly, daily or weekly; AgentID "" targets every approved host of
// the project at fire time; FirstRunAtMs 0 means now.
type CreateResumableScheduleRequest struct {
	Project      string          `json:"project"`
	AgentID      string          `json:"agent_id,omitempty"`
	PluginID     string          `json:"plugin_id"`
	Method       string          `json:"method"`
	Request      json.RawMessage `json:"request,omitempty"`
	PauseMs      int64           `json:"pause_ms,omitempty"`
	Every        string          `json:"every"`
	FirstRunAtMs int64           `json:"first_run_at_ms,omitempty"`
}

func (r *CreateResumableScheduleRequest) scope() Scope {
	return Scope{Project: r.Project, Plugin: jobPluginRef(r.PluginID, r.Method, []byte(r.Request))}
}

// ResumableSchedule is one schedule row.
type ResumableSchedule struct {
	Schedule *storage.ResumableJobSchedule
}

// ResumableScheduleRequest names one schedule of a project.
type ResumableScheduleRequest struct {
	Project    string `json:"project"`
	ScheduleID string `json:"schedule_id"`
}

func (r *ResumableScheduleRequest) scope() Scope {
	return Scope{Project: r.Project, Object: &ObjectRef{Kind: ObjectSchedule, ID: r.ScheduleID}}
}

func resumableAudit(action string) *AuditSpec {
	return &AuditSpec{Category: storage.CategoryAgent, Action: action}
}

func (s *Service) registerResumable() {
	s.ListResumableJobs = define(s, Spec{Name: "list_resumable_jobs", Action: authz.HostsRead, Reach: ReachFiltered}, s.listResumableJobs)
	s.GetResumableJob = define(s, Spec{Name: "get_resumable_job", Action: authz.HostsRead, Reach: ReachHost}, s.getResumableJob)
	s.StartResumableJob = define(s, Spec{
		Name: "start_resumable_job", Action: authz.RPCInvoke, Reach: ReachFiltered, HostUser: HostUserReport, SideEffect: Destructive, RateLimited: true,
		Audit: resumableAudit("resumable_job.start"),
	}, s.startResumableJob)
	s.CancelResumableJob = define(s, Spec{
		Name: "cancel_resumable_job", Action: authz.RPCInvoke, Reach: ReachHost, HostUser: HostUserNoHost, SideEffect: Destructive,
		Audit: resumableAudit("resumable_job.cancel"),
	}, s.cancelResumableJob)
	s.ListResumableSchedules = define(s, Spec{Name: "list_resumable_schedules", Action: authz.HostsRead, Reach: ReachFiltered}, s.listResumableSchedules)
	s.CreateResumableSchedule = define(s, Spec{
		Name: "create_resumable_schedule", Action: authz.RPCInvoke, Reach: ReachFiltered, HostUser: HostUserReport, SideEffect: Additive,
		Audit: resumableAudit("resumable_schedule.create"),
	}, s.createResumableSchedule)
	s.DeleteResumableSchedule = define(s, Spec{
		Name: "delete_resumable_schedule", Action: authz.RPCInvoke, Reach: ReachHost, HostUser: HostUserNoHost, SideEffect: Destructive,
		Audit: resumableAudit("resumable_schedule.delete"),
	}, s.deleteResumableSchedule)
}

func (s *Service) listResumableJobs(ctx context.Context, c *Call, req *ListResumableJobsRequest) (*ResumableJobs, error) {
	jobs, err := s.db.ResumableJobs().List(ctx, c.visible(), storage.ResumableJobFilter{
		ProjectID: c.Resource.ProjectID, AgentID: req.AgentID, HostID: req.HostID,
		PluginID: req.PluginID, Method: req.Method, State: req.State, Limit: req.Limit,
	})
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "list jobs", Err: err}
	}
	return &ResumableJobs{Jobs: jobs}, s.shortenJobs(ctx, c, jobs...)
}

func (s *Service) getResumableJob(ctx context.Context, c *Call, _ *ResumableJobRequest) (*ResumableJob, error) {
	job := c.Object.(*storage.ResumableJob)
	return &ResumableJob{Job: job}, s.shortenJobs(ctx, c, job)
}

// needRunner returns the configured runner.
func (s *Service) needRunner() (ResumableRunner, error) {
	if s.resumable == nil {
		return nil, Errorf(apierror.CodeNotConfigured, "resumable jobs not configured")
	}
	return s.resumable, nil
}

func validPause(ms int64) bool {
	return ms >= 0 && time.Duration(ms)*time.Millisecond <= MaxResumablePause
}

func (s *Service) startResumableJob(ctx context.Context, c *Call, req *StartResumableJobRequest) (*ResumableJob, error) {
	runner, err := s.needRunner()
	if err != nil {
		return nil, err
	}
	if req.AgentID == "" || req.PluginID == "" || req.Method == "" {
		return nil, Errorf(apierror.CodeInvalidArgument, "agent_id, plugin_id and method are required")
	}
	if !validPause(req.PauseMs) {
		return nil, Errorf(apierror.CodeInvalidArgument, "pause_ms must be between 0 and 3600000")
	}
	host, err := s.agentInProject(ctx, c, req.AgentID)
	if err != nil {
		return nil, err
	}
	c.setTarget("agent", req.AgentID, host.Hostname)
	job, err := runner.Start(ctx, resumable.StartRequest{
		ProjectID: c.Resource.ProjectID, HostID: host.ID, AgentID: req.AgentID,
		PluginID: req.PluginID, Method: req.Method, Request: req.Request,
		Pause: time.Duration(req.PauseMs) * time.Millisecond, CreatedBy: c.Caller.UserID, ScheduleID: req.ScheduleID,
	})
	switch {
	case errors.Is(err, storage.ErrActiveJobExists):
		return nil, &Error{Kind: apierror.CodeAlreadyRunning, Msg: err.Error(), Err: &ActiveJobError{JobID: s.activeJobID(ctx, req)}}
	case errors.Is(err, resumable.ErrNeedsAgentUpgrade):
		// #406: the agent predates the continuation protocol; a job
		// would fail on its first typed segment.
		return nil, &Error{Kind: apierror.CodeNeedsAgentUpgrade, Msg: err.Error(), Err: err}
	case err != nil:
		return nil, &Error{Kind: apierror.CodeInvalidArgument, Msg: err.Error(), Err: err}
	}
	c.setMeta("job_id", job.ID)
	if req.ScheduleID != "" {
		c.setMeta("schedule_id", req.ScheduleID)
	}
	return &ResumableJob{Job: job}, nil
}

// agentInProject resolves agentID and has authz check that it belongs
// to the call's project. An unknown agent is refused like one in
// another project ("agent X not in project"), for everyone.
func (s *Service) agentInProject(ctx context.Context, c *Call, agentID string) (*storage.Host, error) {
	res := c.Resource
	res.NameAgent = true
	h, err := s.db.Hosts().GetByAgentID(ctx, agentID)
	h, err = s.reachable(ctx, c, h, err)
	switch {
	case errors.Is(err, storage.ErrNotFound):
		res.Hosts = []authz.Host{{AgentID: agentID}}
	case err != nil:
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "agent lookup", Err: err}
	default:
		res.Hosts = []authz.Host{{ID: h.ID, ProjectID: h.ProjectID, AgentID: h.AgentID}}
	}
	may, err := s.authz.Authorize(ctx, &c.Caller.Principal, c.Spec.Action, res)
	if err != nil {
		return nil, refuse(fromAuthz(err))
	}
	c.Host, c.Resource, c.As, c.reach, c.askedReach = h, res, may.As, may.Hosts, true
	return h, nil
}

// activeJobID names the active job a start collided with, or "".
func (s *Service) activeJobID(ctx context.Context, req *StartResumableJobRequest) string {
	jobs, err := s.db.ResumableJobs().List(ctx, storage.AllHosts(), storage.ResumableJobFilter{
		AgentID: req.AgentID, PluginID: req.PluginID, Method: req.Method, Limit: 20,
	})
	if err != nil {
		return ""
	}
	for _, j := range jobs {
		if storage.IsActiveResumableState(j.State) {
			return j.ID
		}
	}
	return ""
}

func (s *Service) cancelResumableJob(ctx context.Context, c *Call, _ *ResumableJobRequest) (*ResumableJob, error) {
	runner, err := s.needRunner()
	if err != nil {
		return nil, err
	}
	job := c.Object.(*storage.ResumableJob)
	c.setTarget("agent", job.AgentID, job.AgentID)
	cancelled, err := runner.Cancel(ctx, job.ID)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "cancel job", Err: err}
	}
	if !cancelled {
		return nil, Errorf(apierror.CodeConflict, "job already %s", job.State)
	}
	c.setMeta("job_id", job.ID)
	c.setMeta("plugin_id", job.PluginID)
	c.setMeta("method", job.Method)
	if fresh, err := s.db.ResumableJobs().Get(ctx, job.ID); err == nil {
		job = fresh
	}
	return &ResumableJob{Job: job}, s.shortenJobs(ctx, c, job)
}

func (s *Service) listResumableSchedules(ctx context.Context, c *Call, req *ListResumableSchedulesRequest) (*ResumableSchedules, error) {
	list, err := s.db.ResumableJobs().ListSchedules(ctx, c.visible(), c.Resource.ProjectID, req.AgentID)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "list schedules", Err: err}
	}
	return &ResumableSchedules{Schedules: list}, s.shortenSchedules(ctx, c, list)
}

func validateSchedule(req *CreateResumableScheduleRequest) error {
	if req.PluginID == "" || req.Method == "" {
		return Errorf(apierror.CodeInvalidArgument, "plugin_id and method are required")
	}
	if !resumable.ValidEvery(req.Every) {
		return Errorf(apierror.CodeInvalidArgument, "every must be once, hourly, daily or weekly")
	}
	if !validPause(req.PauseMs) {
		return Errorf(apierror.CodeInvalidArgument, "pause_ms must be between 0 and 3600000")
	}
	return nil
}

func (s *Service) createResumableSchedule(ctx context.Context, c *Call, req *CreateResumableScheduleRequest) (*ResumableSchedule, error) {
	runner, err := s.needRunner()
	if err != nil {
		return nil, err
	}
	if err := validateSchedule(req); err != nil {
		return nil, err
	}
	if req.AgentID != "" {
		if _, err := s.agentInProject(ctx, c, req.AgentID); err != nil {
			return nil, err
		}
	} else if c.visible().Limited() { // the schedule is for every host
		return nil, refuse(fromAuthz(authz.NotForChosenHosts()))
	}
	norm, err := runner.ValidateRequest(req.PluginID, req.Method, req.Request)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInvalidArgument, Msg: err.Error(), Err: err}
	}
	now := time.Now().UnixMilli()
	first := req.FirstRunAtMs
	if first <= 0 {
		first = now
	}
	pause := req.PauseMs
	if pause == 0 {
		pause = runner.Config().DefaultPause.Milliseconds()
	}
	sc := &storage.ResumableJobSchedule{
		ID: uuid.NewString(), ProjectID: c.Resource.ProjectID, AgentID: req.AgentID,
		PluginID: req.PluginID, Method: req.Method, RequestJSON: string(norm), PauseMs: pause,
		Every: req.Every, Enabled: true, NextRunAt: first, CreatedBy: c.Caller.UserID, CreatedAt: now,
	}
	if err := s.db.ResumableJobs().CreateSchedule(ctx, sc); err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "create schedule", Err: err}
	}
	c.setTarget("resumable_schedule", sc.ID, sc.PluginID+"/"+sc.Method)
	c.setMeta("agent_id", sc.AgentID)
	c.setMeta("every", sc.Every)
	return &ResumableSchedule{Schedule: sc}, nil
}

func (s *Service) deleteResumableSchedule(ctx context.Context, c *Call, req *ResumableScheduleRequest) (*Done, error) {
	c.setTarget("resumable_schedule", req.ScheduleID, req.ScheduleID)
	err := s.db.ResumableJobs().DeleteSchedule(ctx, c.Resource.ProjectID, req.ScheduleID)
	if errors.Is(err, storage.ErrNotFound) {
		return nil, Errorf(apierror.CodeNotFound, "schedule not found")
	}
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "delete schedule", Err: err}
	}
	return &Done{}, nil
}

// ConfigAuditCompletionHook persists a finished resumable config_audit
// job into host_config_audits exactly like the config_audit operation
// does (including the partial-audit merge), so the Config tab shows
// segmented audits without changes. The job's host and project were
// authorized when it was started.
func ConfigAuditCompletionHook(db *storage.DB) resumable.CompletionHook {
	return func(ctx context.Context, job *storage.ResumableJob) error {
		var resp v2pb.ConfigAuditResponse
		if err := (protojson.UnmarshalOptions{DiscardUnknown: true}).Unmarshal(job.Result, &resp); err != nil {
			return err
		}
		var req v2pb.ConfigAuditRequest
		_ = (protojson.UnmarshalOptions{DiscardUnknown: true}).Unmarshal([]byte(job.RequestJSON), &req)

		// The audit spans the whole job, not just its last segment.
		resp.StartedAtUnix = job.CreatedAt / 1000
		if job.FinishedAt > job.CreatedAt {
			resp.ElapsedMs = uint64(job.FinishedAt - job.CreatedAt)
		}
		audit, leaks := BuildConfigAuditRows(job.ProjectID, job.HostID, &resp)
		if len(req.GetAuditorIds()) > 0 || len(req.GetCategories()) > 0 {
			prev, prevLeaks, err := db.ConfigAudits().LatestForHost(ctx, job.HostID)
			switch {
			case err == nil:
				audit, leaks = MergePartialAudit(audit, leaks, prev, prevLeaks, &resp)
			case !errors.Is(err, storage.ErrNotFound):
				return err
			}
		}
		return db.ConfigAudits().Save(ctx, audit, leaks)
	}
}
