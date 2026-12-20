package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"google.golang.org/protobuf/encoding/protojson"

	"github.com/WangYihang/Platypus/internal/resumable"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// --- Resumable plugin jobs (#404) ---
//
// A resumable job runs plugin work that cannot finish in one
// invocation as server-driven segments (see internal/resumable for
// the protocol and the runner). These endpoints start / list / get /
// cancel jobs and manage their optional schedules. Reads need the
// viewer role; anything that makes agents do work needs operator,
// same as the bulk plugin_call endpoint.

// maxResumablePause caps the operator-chosen pause between segments.
const maxResumablePause = time.Hour

// ResumableJobsHandler serves the resumable-job routes.
type ResumableJobsHandler struct {
	db     *storage.DB
	runner *resumable.Runner
}

// NewResumableJobsHandler builds the handler.
func NewResumableJobsHandler(db *storage.DB, runner *resumable.Runner) *ResumableJobsHandler {
	return &ResumableJobsHandler{db: db, runner: runner}
}

// StartResumableJobRequest is the body of POST .../resumable-jobs.
// request is the plugin request as a JSON object (omit for {}); the
// runner adds the continuation token itself. pause_ms = 0 uses the
// server default (5 s).
type StartResumableJobRequest struct {
	AgentID  string          `json:"agent_id"`
	PluginID string          `json:"plugin_id"`
	Method   string          `json:"method"`
	Request  json.RawMessage `json:"request,omitempty" swaggertype:"object"`
	PauseMs  int64           `json:"pause_ms,omitempty"`
}

// ResumableProgress is the latest progress a segment reported.
type ResumableProgress struct {
	Done  uint64 `json:"done"`
	Total uint64 `json:"total"`
	Note  string `json:"note,omitempty"`
}

// ResumableJobResponse is one job. result (the latest cumulative
// result, verbatim JSON) is only included by the single-job GET; a
// non-JSON result is returned as a JSON string.
type ResumableJobResponse struct {
	ID           string            `json:"id"`
	ProjectID    string            `json:"project_id"`
	HostID       string            `json:"host_id"`
	AgentID      string            `json:"agent_id"`
	PluginID     string            `json:"plugin_id"`
	Method       string            `json:"method"`
	Request      json.RawMessage   `json:"request" swaggertype:"object"`
	State        string            `json:"state"`
	Progress     ResumableProgress `json:"progress"`
	Segments     int               `json:"segments"`
	Error        string            `json:"error,omitempty"`
	PauseMs      int64             `json:"pause_ms"`
	ScheduleID   string            `json:"schedule_id,omitempty"`
	CreatedBy    string            `json:"created_by,omitempty"`
	CreatedAtMs  int64             `json:"created_at_ms"`
	UpdatedAtMs  int64             `json:"updated_at_ms"`
	NextRunAtMs  int64             `json:"next_run_at_ms"`
	FinishedAtMs int64             `json:"finished_at_ms,omitempty"`
	Result       json.RawMessage   `json:"result,omitempty" swaggertype:"object"`
}

// CreateResumableScheduleRequest is the body of POST
// .../resumable-job-schedules. agent_id "" targets every approved
// host of the project at fire time. every is once | hourly | daily |
// weekly; first_run_at_ms = 0 means "now".
type CreateResumableScheduleRequest struct {
	AgentID      string          `json:"agent_id"`
	PluginID     string          `json:"plugin_id"`
	Method       string          `json:"method"`
	Request      json.RawMessage `json:"request,omitempty" swaggertype:"object"`
	PauseMs      int64           `json:"pause_ms,omitempty"`
	Every        string          `json:"every"`
	FirstRunAtMs int64           `json:"first_run_at_ms,omitempty"`
}

// ResumableScheduleResponse is one schedule.
type ResumableScheduleResponse struct {
	ID          string          `json:"id"`
	ProjectID   string          `json:"project_id"`
	AgentID     string          `json:"agent_id"`
	PluginID    string          `json:"plugin_id"`
	Method      string          `json:"method"`
	Request     json.RawMessage `json:"request" swaggertype:"object"`
	PauseMs     int64           `json:"pause_ms"`
	Every       string          `json:"every"`
	Enabled     bool            `json:"enabled"`
	NextRunAtMs int64           `json:"next_run_at_ms"`
	LastRunAtMs int64           `json:"last_run_at_ms,omitempty"`
	CreatedBy   string          `json:"created_by,omitempty"`
	CreatedAtMs int64           `json:"created_at_ms"`
}

func rawJSONOrString(b []byte) json.RawMessage {
	if len(b) == 0 {
		return nil
	}
	if json.Valid(b) {
		return json.RawMessage(b)
	}
	s, _ := json.Marshal(string(b))
	return s
}

func toResumableJobResponse(j *storage.ResumableJob, withResult bool) ResumableJobResponse {
	out := ResumableJobResponse{
		ID: j.ID, ProjectID: j.ProjectID, HostID: j.HostID, AgentID: j.AgentID,
		PluginID: j.PluginID, Method: j.Method, Request: rawJSONOrString([]byte(j.RequestJSON)),
		State:    j.State,
		Progress: ResumableProgress{Done: j.ProgressDone, Total: j.ProgressTotal, Note: j.ProgressNote},
		Segments: j.Segments, Error: j.Error, PauseMs: j.PauseMs, ScheduleID: j.ScheduleID,
		CreatedBy: j.CreatedBy, CreatedAtMs: j.CreatedAt, UpdatedAtMs: j.UpdatedAt,
		NextRunAtMs: j.NextRunAt, FinishedAtMs: j.FinishedAt,
	}
	if withResult {
		out.Result = rawJSONOrString(j.Result)
	}
	return out
}

func toResumableScheduleResponse(s *storage.ResumableJobSchedule) ResumableScheduleResponse {
	return ResumableScheduleResponse{
		ID: s.ID, ProjectID: s.ProjectID, AgentID: s.AgentID, PluginID: s.PluginID, Method: s.Method,
		Request: rawJSONOrString([]byte(s.RequestJSON)), PauseMs: s.PauseMs, Every: s.Every,
		Enabled: s.Enabled, NextRunAtMs: s.NextRunAt, LastRunAtMs: s.LastRunAt,
		CreatedBy: s.CreatedBy, CreatedAtMs: s.CreatedAt,
	}
}

func validPause(ms int64) bool {
	return ms >= 0 && time.Duration(ms)*time.Millisecond <= maxResumablePause
}

func principalUserID(c *gin.Context) string {
	if p, ok := PrincipalFromContext(c); ok {
		return p.UserID
	}
	return ""
}

// hostForAgentInProject resolves agentID to its host in :pid, writing
// a 403 (as the bulk agent operations do) when it is not there.
func (h *ResumableJobsHandler) hostForAgentInProject(c *gin.Context, agentID string) (*storage.Host, bool) {
	host, err := h.db.Hosts().GetByAgentID(c.Request.Context(), agentID)
	if errors.Is(err, storage.ErrNotFound) || (err == nil && host.ProjectID != c.Param("pid")) {
		c.JSON(http.StatusForbidden, gin.H{"error": "agent " + agentID + " not in project"})
		return nil, false
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "agent lookup"})
		return nil, false
	}
	return host, true
}

// StartJob handles POST /projects/:pid/resumable-jobs.
//
// @Summary     Start a resumable plugin job
// @Description Starts a server-driven, segmented plugin job on one agent. The server
// @Description invokes the plugin repeatedly, passing the continuation token the
// @Description previous segment returned, until a segment returns no continuation.
// @Description At most one running/paused job may exist per (agent, plugin, method).
// @Tags        resumable-jobs
// @Accept      json
// @Produce     json
// @Param       pid  path string                   true "Project ID"
// @Param       body body StartResumableJobRequest true "Job"
// @Success     201 {object} ResumableJobResponse
// @Failure     400 {object} map[string]string
// @Failure     403 {object} map[string]string "agent not in project"
// @Failure     409 {object} map[string]string "an active job already exists, or the agent needs an upgrade (code needs_agent_upgrade)"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/resumable-jobs [post]
func (h *ResumableJobsHandler) StartJob(c *gin.Context) {
	var req StartResumableJobRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid body: " + err.Error()})
		return
	}
	if req.AgentID == "" || req.PluginID == "" || req.Method == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "agent_id, plugin_id and method are required"})
		return
	}
	if !validPause(req.PauseMs) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "pause_ms must be between 0 and 3600000"})
		return
	}
	host, ok := h.hostForAgentInProject(c, req.AgentID)
	if !ok {
		return
	}
	job, err := h.runner.Start(c.Request.Context(), resumable.StartRequest{
		ProjectID: c.Param("pid"), HostID: host.ID, AgentID: req.AgentID,
		PluginID: req.PluginID, Method: req.Method, Request: req.Request,
		Pause: time.Duration(req.PauseMs) * time.Millisecond, CreatedBy: principalUserID(c),
	})
	if errors.Is(err, storage.ErrActiveJobExists) {
		resp := gin.H{"error": err.Error()}
		if active := h.activeJobID(c.Request.Context(), req.AgentID, req.PluginID, req.Method); active != "" {
			resp["active_job_id"] = active
		}
		c.JSON(http.StatusConflict, resp)
		return
	}
	if errors.Is(err, resumable.ErrNeedsAgentUpgrade) {
		// #406: the agent predates the continuation protocol; a job
		// would fail on its first typed segment.
		c.JSON(http.StatusConflict, gin.H{"error": err.Error(), "code": "needs_agent_upgrade"})
		return
	}
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	RecordActivity(c, ActivityInput{
		Category: storage.CategoryAgent, Action: "resumable_job.start",
		TargetType: "agent", TargetID: req.AgentID, TargetLabel: host.Hostname, Outcome: "success",
		Meta: map[string]any{"job_id": job.ID, "plugin_id": req.PluginID, "method": req.Method},
	})
	c.JSON(http.StatusCreated, toResumableJobResponse(job, false))
}

func (h *ResumableJobsHandler) activeJobID(ctx context.Context, agentID, pluginID, method string) string {
	jobs, err := h.db.ResumableJobs().List(ctx, storage.ResumableJobFilter{
		AgentID: agentID, PluginID: pluginID, Method: method, Limit: 20,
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

// ListJobs handles GET /projects/:pid/resumable-jobs.
//
// @Summary     List resumable plugin jobs
// @Description Newest first, without results. Optional filters: agent_id, host_id,
// @Description plugin_id, method, state; limit defaults to 50 (max 500).
// @Tags        resumable-jobs
// @Produce     json
// @Param       pid       path  string true  "Project ID"
// @Param       agent_id  query string false "Agent ID"
// @Param       host_id   query string false "Host ID"
// @Param       plugin_id query string false "Plugin ID"
// @Param       method    query string false "Plugin method"
// @Param       state     query string false "running | paused | done | failed | cancelled"
// @Param       limit     query int    false "Max rows"
// @Success     200 {object} map[string][]ResumableJobResponse
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/resumable-jobs [get]
func (h *ResumableJobsHandler) ListJobs(c *gin.Context) {
	limit, _ := strconv.Atoi(c.Query("limit"))
	jobs, err := h.db.ResumableJobs().List(c.Request.Context(), storage.ResumableJobFilter{
		ProjectID: c.Param("pid"), AgentID: c.Query("agent_id"), HostID: c.Query("host_id"),
		PluginID: c.Query("plugin_id"), Method: c.Query("method"), State: c.Query("state"), Limit: limit,
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "list jobs"})
		return
	}
	out := make([]ResumableJobResponse, 0, len(jobs))
	for _, j := range jobs {
		out = append(out, toResumableJobResponse(j, false))
	}
	c.JSON(http.StatusOK, gin.H{"jobs": out})
}

func (h *ResumableJobsHandler) loadJob(c *gin.Context) (*storage.ResumableJob, bool) {
	job, err := h.db.ResumableJobs().Get(c.Request.Context(), c.Param("jid"))
	if errors.Is(err, storage.ErrNotFound) || (err == nil && job.ProjectID != c.Param("pid")) {
		c.JSON(http.StatusNotFound, gin.H{"error": "job not found"})
		return nil, false
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load job"})
		return nil, false
	}
	return job, true
}

// GetJob handles GET /projects/:pid/resumable-jobs/:jid.
//
// @Summary     Get a resumable plugin job with its latest result
// @Tags        resumable-jobs
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       jid path string true "Job ID"
// @Success     200 {object} ResumableJobResponse
// @Failure     404 {object} map[string]string
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/resumable-jobs/{jid} [get]
func (h *ResumableJobsHandler) GetJob(c *gin.Context) {
	job, ok := h.loadJob(c)
	if !ok {
		return
	}
	c.JSON(http.StatusOK, toResumableJobResponse(job, true))
}

// CancelJob handles POST /projects/:pid/resumable-jobs/:jid/cancel.
//
// @Summary     Cancel a resumable plugin job
// @Description Stops a running or paused job and aborts its in-flight segment. The
// @Description latest result is kept. Cancelling a finished job returns 409.
// @Tags        resumable-jobs
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       jid path string true "Job ID"
// @Success     200 {object} ResumableJobResponse
// @Failure     404 {object} map[string]string
// @Failure     409 {object} map[string]string "job already finished"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/resumable-jobs/{jid}/cancel [post]
func (h *ResumableJobsHandler) CancelJob(c *gin.Context) {
	job, ok := h.loadJob(c)
	if !ok {
		return
	}
	cancelled, err := h.runner.Cancel(c.Request.Context(), job.ID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "cancel job"})
		return
	}
	if !cancelled {
		c.JSON(http.StatusConflict, gin.H{"error": "job already " + job.State})
		return
	}
	RecordActivity(c, ActivityInput{
		Category: storage.CategoryAgent, Action: "resumable_job.cancel",
		TargetType: "agent", TargetID: job.AgentID, TargetLabel: job.AgentID, Outcome: "success",
		Meta: map[string]any{"job_id": job.ID, "plugin_id": job.PluginID, "method": job.Method},
	})
	if fresh, err := h.db.ResumableJobs().Get(c.Request.Context(), job.ID); err == nil {
		job = fresh
	}
	c.JSON(http.StatusOK, toResumableJobResponse(job, false))
}

// CreateSchedule handles POST /projects/:pid/resumable-job-schedules.
//
// @Summary     Schedule a resumable plugin job
// @Description Starts a fresh job (a new round) when due: once, hourly, daily or
// @Description weekly, for one agent or (agent_id "") every approved host in the
// @Description project. A firing is skipped for an agent whose previous job is
// @Description still active.
// @Tags        resumable-jobs
// @Accept      json
// @Produce     json
// @Param       pid  path string                          true "Project ID"
// @Param       body body CreateResumableScheduleRequest  true "Schedule"
// @Success     201 {object} ResumableScheduleResponse
// @Failure     400 {object} map[string]string
// @Failure     403 {object} map[string]string "agent not in project"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/resumable-job-schedules [post]
func (h *ResumableJobsHandler) CreateSchedule(c *gin.Context) {
	var req CreateResumableScheduleRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid body: " + err.Error()})
		return
	}
	if req.PluginID == "" || req.Method == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "plugin_id and method are required"})
		return
	}
	if !resumable.ValidEvery(req.Every) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "every must be once, hourly, daily or weekly"})
		return
	}
	if !validPause(req.PauseMs) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "pause_ms must be between 0 and 3600000"})
		return
	}
	if req.AgentID != "" {
		if _, ok := h.hostForAgentInProject(c, req.AgentID); !ok {
			return
		}
	}
	norm, err := h.runner.ValidateRequest(req.PluginID, req.Method, req.Request)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	now := time.Now().UnixMilli()
	first := req.FirstRunAtMs
	if first <= 0 {
		first = now
	}
	pause := req.PauseMs
	if pause == 0 {
		pause = h.runner.Config().DefaultPause.Milliseconds()
	}
	sc := &storage.ResumableJobSchedule{
		ID: uuid.NewString(), ProjectID: c.Param("pid"), AgentID: req.AgentID,
		PluginID: req.PluginID, Method: req.Method, RequestJSON: string(norm), PauseMs: pause,
		Every: req.Every, Enabled: true, NextRunAt: first, CreatedBy: principalUserID(c), CreatedAt: now,
	}
	if err := h.db.ResumableJobs().CreateSchedule(c.Request.Context(), sc); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "create schedule"})
		return
	}
	RecordActivity(c, ActivityInput{
		Category: storage.CategoryAgent, Action: "resumable_schedule.create",
		TargetType: "resumable_schedule", TargetID: sc.ID, TargetLabel: sc.PluginID + "/" + sc.Method,
		Outcome: "success",
		Meta:    map[string]any{"agent_id": sc.AgentID, "every": sc.Every},
	})
	c.JSON(http.StatusCreated, toResumableScheduleResponse(sc))
}

// ListSchedules handles GET /projects/:pid/resumable-job-schedules.
//
// @Summary     List resumable-job schedules
// @Description Optional agent_id narrows to that agent's schedules plus the
// @Description project-wide ones.
// @Tags        resumable-jobs
// @Produce     json
// @Param       pid      path  string true  "Project ID"
// @Param       agent_id query string false "Agent ID"
// @Success     200 {object} map[string][]ResumableScheduleResponse
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/resumable-job-schedules [get]
func (h *ResumableJobsHandler) ListSchedules(c *gin.Context) {
	list, err := h.db.ResumableJobs().ListSchedules(c.Request.Context(), c.Param("pid"), c.Query("agent_id"))
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "list schedules"})
		return
	}
	out := make([]ResumableScheduleResponse, 0, len(list))
	for _, s := range list {
		out = append(out, toResumableScheduleResponse(s))
	}
	c.JSON(http.StatusOK, gin.H{"schedules": out})
}

// DeleteSchedule handles DELETE /projects/:pid/resumable-job-schedules/:sid.
//
// @Summary     Delete a resumable-job schedule
// @Description Jobs the schedule already started keep running.
// @Tags        resumable-jobs
// @Param       pid path string true "Project ID"
// @Param       sid path string true "Schedule ID"
// @Success     204
// @Failure     404 {object} map[string]string
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/resumable-job-schedules/{sid} [delete]
func (h *ResumableJobsHandler) DeleteSchedule(c *gin.Context) {
	err := h.db.ResumableJobs().DeleteSchedule(c.Request.Context(), c.Param("pid"), c.Param("sid"))
	if errors.Is(err, storage.ErrNotFound) {
		c.JSON(http.StatusNotFound, gin.H{"error": "schedule not found"})
		return
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "delete schedule"})
		return
	}
	RecordActivity(c, ActivityInput{
		Category: storage.CategoryAgent, Action: "resumable_schedule.delete",
		TargetType: "resumable_schedule", TargetID: c.Param("sid"), TargetLabel: c.Param("sid"),
		Outcome: "success",
	})
	c.Status(http.StatusNoContent)
}

// RegisterV1ResumableJobRoutes mounts the resumable-job routes.
func RegisterV1ResumableJobRoutes(engine *gin.Engine, h *ResumableJobsHandler, rbac *RBAC) {
	viewer := engine.Group("/api/v1/projects/:pid")
	viewer.Use(rbac.RequireAuth(), rbac.RequireProjectRole("pid", user.RoleViewer))
	{
		viewer.GET("/resumable-jobs", h.ListJobs)
		viewer.GET("/resumable-jobs/:jid", h.GetJob)
		viewer.GET("/resumable-job-schedules", h.ListSchedules)
	}
	operator := engine.Group("/api/v1/projects/:pid")
	operator.Use(rbac.RequireAuth(), rbac.RequireProjectRole("pid", user.RoleOperator))
	{
		operator.POST("/resumable-jobs", rbac.RequireRPCRateLimit(), h.StartJob)
		operator.POST("/resumable-jobs/:jid/cancel", h.CancelJob)
		operator.POST("/resumable-job-schedules", h.CreateSchedule)
		operator.DELETE("/resumable-job-schedules/:sid", h.DeleteSchedule)
	}
}

// ConfigAuditCompletionHook persists a finished resumable config_audit
// job into host_config_audits, exactly like a one-shot POST
// .../config-audit does (including the partial-audit merge), so the
// existing Config tab shows segmented audits without changes.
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
		audit, leaks := buildConfigAuditRows(job.ProjectID, job.HostID, &resp)
		if len(req.GetAuditorIds()) > 0 || len(req.GetCategories()) > 0 {
			prev, prevLeaks, err := db.ConfigAudits().LatestForHost(ctx, job.HostID)
			switch {
			case err == nil:
				audit, leaks = mergePartialAudit(audit, leaks, prev, prevLeaks, &resp)
			case !errors.Is(err, storage.ErrNotFound):
				return err
			}
		}
		return db.ConfigAudits().Save(ctx, audit, leaks)
	}
}
