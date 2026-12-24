package api

import (
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/resumable"
	"github.com/WangYihang/Platypus/internal/storage"
)

// Resumable plugin jobs: work too long for one call runs in segments, see
// internal/resumable. These routes start, list and cancel jobs and manage
// their schedules.

// ResumableJobsHandler serves the resumable-job routes.
type ResumableJobsHandler struct {
	db     *storage.DB
	runner *resumable.Runner
	// ops is built by RegisterV1ResumableJobRoutes.
	ops *operations.Service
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
	PluginID string          `json:"plugin_id" example:"com.example.disk-monitor"`
	Method   string          `json:"method" example:"scan"`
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
	State        string            `json:"state" enums:"running,waiting,paused,done,failed,cancelled"`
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
	// The latest cumulative result, only when one job is asked for.
	Result json.RawMessage `json:"result,omitempty" swaggertype:"object"`
}

// CreateResumableScheduleRequest is the body of POST
// .../resumable-job-schedules. agent_id "" targets every approved
// host of the project at fire time. every is once | hourly | daily |
// weekly; first_run_at_ms = 0 means "now".
type CreateResumableScheduleRequest struct {
	AgentID      string          `json:"agent_id"`
	PluginID     string          `json:"plugin_id" example:"com.example.disk-monitor"`
	Method       string          `json:"method" example:"scan"`
	Request      json.RawMessage `json:"request,omitempty" swaggertype:"object"`
	PauseMs      int64           `json:"pause_ms,omitempty"`
	Every        string          `json:"every" enums:"once,hourly,daily,weekly" example:"daily"`
	FirstRunAtMs int64           `json:"first_run_at_ms,omitempty"`
}

// ResumableScheduleResponse is one schedule.
type ResumableScheduleResponse struct {
	ID        string `json:"id"`
	ProjectID string `json:"project_id"`
	// Empty for every approved host of the project.
	AgentID  string          `json:"agent_id"`
	PluginID string          `json:"plugin_id"`
	Method   string          `json:"method"`
	Request  json.RawMessage `json:"request" swaggertype:"object"`
	PauseMs  int64           `json:"pause_ms"`
	Every    string          `json:"every" enums:"once,hourly,daily,weekly"`
	Enabled  bool            `json:"enabled"`
	// DisabledReason says why the server disabled the schedule (its
	// creator may no longer start its jobs).
	DisabledReason string `json:"disabled_reason,omitempty"`
	NextRunAtMs    int64  `json:"next_run_at_ms"`
	LastRunAtMs    int64  `json:"last_run_at_ms,omitempty"`
	CreatedBy      string `json:"created_by,omitempty"`
	CreatedAtMs    int64  `json:"created_at_ms"`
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
		Enabled: s.Enabled, DisabledReason: s.DisabledReason, NextRunAtMs: s.NextRunAt, LastRunAtMs: s.LastRunAt,
		CreatedBy: s.CreatedBy, CreatedAtMs: s.CreatedAt,
	}
}

// StartJob handles POST /projects/:pid/resumable-jobs.
//
// @Summary     Start a resumable plugin job
// @Description Starts a server-driven, segmented plugin job on one agent. The server
// @Description invokes the plugin repeatedly, passing the continuation token the
// @Description previous segment returned, until a segment returns no continuation.
// @Description At most one running/paused job may exist per (agent, plugin, method).
// @Description Needs rpc:invoke, and for a method of a system plugin the permission of
// @Description the matching operation too (docs/permissions.md).
// @ID          start_resumable_job
// @Tags        resumable-jobs
// @Accept      json
// @Produce     json
// @Param       pid  path string                   true "Project ID"
// @Param       body body StartResumableJobRequest true "Job"
// @Success     201 {object} ResumableJobResponse
// @Failure     400 {object} errorJSON
// @Failure     403 {object} deniedJSON "agent not in project, a missing permission, or a method that cannot run as a job"
// @Failure     404 {object} errorJSON "no such project"
// @Failure     409 {object} activeJobJSON "an active job already exists, or the agent needs an upgrade (code needs_agent_upgrade)"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/resumable-jobs [post]
func (h *ResumableJobsHandler) StartJob(c *gin.Context) {
	var req StartResumableJobRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		badRequest(c, "invalid body: %s", err)
		return
	}
	res, err := h.ops.StartResumableJob.Do(c.Request.Context(), restCaller(c), &operations.StartResumableJobRequest{
		Project: c.Param("pid"), AgentID: req.AgentID, PluginID: req.PluginID, Method: req.Method,
		Request: req.Request, PauseMs: req.PauseMs,
	})
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusCreated, toResumableJobResponse(res.Job, false))
}

// ListJobs handles GET /projects/:pid/resumable-jobs.
//
// @Summary     List resumable plugin jobs
// @Description Newest first, without results. Optional filters: agent_id, host_id,
// @Description plugin_id, method, state; limit defaults to 50 (max 500). Without
// @Description inventory:history the request of a job that runs a command is shortened.
// @ID          list_resumable_jobs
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
// @Failure     404 {object} errorJSON "no such project"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/resumable-jobs [get]
func (h *ResumableJobsHandler) ListJobs(c *gin.Context) {
	limit, _ := strconv.Atoi(c.Query("limit"))
	res, err := h.ops.ListResumableJobs.Do(c.Request.Context(), restCaller(c), &operations.ListResumableJobsRequest{
		Project: c.Param("pid"), AgentID: c.Query("agent_id"), HostID: c.Query("host_id"),
		PluginID: c.Query("plugin_id"), Method: c.Query("method"), State: c.Query("state"), Limit: limit,
	})
	if err != nil {
		writeError(c, err)
		return
	}
	out := make([]ResumableJobResponse, 0, len(res.Jobs))
	for _, j := range res.Jobs {
		out = append(out, toResumableJobResponse(j, false))
	}
	c.JSON(http.StatusOK, gin.H{"jobs": out})
}

func restJobRequest(c *gin.Context) *operations.ResumableJobRequest {
	return &operations.ResumableJobRequest{Project: c.Param("pid"), JobID: c.Param("jid")}
}

// GetJob handles GET /projects/:pid/resumable-jobs/:jid.
//
// @Summary     Get a resumable plugin job with its latest result
// @Description Without inventory:history the request of a job that runs a command is
// @Description shortened.
// @ID          get_resumable_job
// @Tags        resumable-jobs
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       jid path string true "Job ID" example(c0f4a9d2-3b61-4e87-9a5d-72e8b1f63c04)
// @Success     200 {object} ResumableJobResponse
// @Failure     404 {object} errorJSON
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/resumable-jobs/{jid} [get]
func (h *ResumableJobsHandler) GetJob(c *gin.Context) {
	res, err := h.ops.GetResumableJob.Do(c.Request.Context(), restCaller(c), restJobRequest(c))
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, toResumableJobResponse(res.Job, true))
}

// CancelJob handles POST /projects/:pid/resumable-jobs/:jid/cancel.
//
// @Summary     Cancel a resumable plugin job
// @Description Stops a running or paused job and aborts its in-flight segment. The
// @Description latest result is kept. Cancelling a finished job returns 409.
// @ID          cancel_resumable_job
// @Tags        resumable-jobs
// @Produce     json
// @Param       pid path string true "Project ID"
// @Param       jid path string true "Job ID" example(c0f4a9d2-3b61-4e87-9a5d-72e8b1f63c04)
// @Success     200 {object} ResumableJobResponse
// @Failure     404 {object} errorJSON
// @Failure     409 {object} errorJSON "job already finished"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/resumable-jobs/{jid}/cancel [post]
func (h *ResumableJobsHandler) CancelJob(c *gin.Context) {
	res, err := h.ops.CancelResumableJob.Do(c.Request.Context(), restCaller(c), restJobRequest(c))
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, toResumableJobResponse(res.Job, false))
}

// CreateSchedule handles POST /projects/:pid/resumable-job-schedules.
//
// @Summary     Schedule a resumable plugin job
// @Description Starts a fresh job (a new round) when due: once, hourly, daily or
// @Description weekly, for one agent or (agent_id "") every approved host in the
// @Description project. A firing is skipped for an agent whose previous job is
// @Description still active. Needs what starting the job needs.
// @ID          create_resumable_schedule
// @Tags        resumable-jobs
// @Accept      json
// @Produce     json
// @Param       pid  path string                          true "Project ID"
// @Param       body body CreateResumableScheduleRequest  true "Schedule"
// @Success     201 {object} ResumableScheduleResponse
// @Failure     400 {object} errorJSON
// @Failure     403 {object} deniedJSON "agent not in project, a missing permission, or a method that cannot run as a job"
// @Failure     404 {object} errorJSON "no such project"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/resumable-job-schedules [post]
func (h *ResumableJobsHandler) CreateSchedule(c *gin.Context) {
	var req CreateResumableScheduleRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		badRequest(c, "invalid body: %s", err)
		return
	}
	res, err := h.ops.CreateResumableSchedule.Do(c.Request.Context(), restCaller(c), &operations.CreateResumableScheduleRequest{
		Project: c.Param("pid"), AgentID: req.AgentID, PluginID: req.PluginID, Method: req.Method,
		Request: req.Request, PauseMs: req.PauseMs, Every: req.Every, FirstRunAtMs: req.FirstRunAtMs,
	})
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusCreated, toResumableScheduleResponse(res.Schedule))
}

// ListSchedules handles GET /projects/:pid/resumable-job-schedules.
//
// @Summary     List resumable-job schedules
// @Description Optional agent_id narrows to that agent's schedules plus the
// @Description project-wide ones. Without inventory:history the request of a schedule
// @Description that runs a command is shortened.
// @ID          list_resumable_schedules
// @Tags        resumable-jobs
// @Produce     json
// @Param       pid      path  string true  "Project ID"
// @Param       agent_id query string false "Agent ID"
// @Success     200 {object} map[string][]ResumableScheduleResponse
// @Failure     404 {object} errorJSON "no such project"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/resumable-job-schedules [get]
func (h *ResumableJobsHandler) ListSchedules(c *gin.Context) {
	res, err := h.ops.ListResumableSchedules.Do(c.Request.Context(), restCaller(c), &operations.ListResumableSchedulesRequest{
		Project: c.Param("pid"), AgentID: c.Query("agent_id"),
	})
	if err != nil {
		writeError(c, err)
		return
	}
	out := make([]ResumableScheduleResponse, 0, len(res.Schedules))
	for _, s := range res.Schedules {
		out = append(out, toResumableScheduleResponse(s))
	}
	c.JSON(http.StatusOK, gin.H{"schedules": out})
}

// DeleteSchedule handles DELETE /projects/:pid/resumable-job-schedules/:sid.
//
// @Summary     Delete a resumable-job schedule
// @Description Jobs the schedule already started keep running.
// @ID          delete_resumable_schedule
// @Tags        resumable-jobs
// @Param       pid path string true "Project ID"
// @Param       sid path string true "Schedule ID"
// @Success     204
// @Failure     404 {object} errorJSON
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/resumable-job-schedules/{sid} [delete]
func (h *ResumableJobsHandler) DeleteSchedule(c *gin.Context) {
	_, err := h.ops.DeleteResumableSchedule.Do(c.Request.Context(), restCaller(c), &operations.ResumableScheduleRequest{
		Project: c.Param("pid"), ScheduleID: c.Param("sid"),
	})
	if err != nil {
		writeError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

// RegisterV1ResumableJobRoutes mounts the resumable-job routes.
// Authentication only: the operations authorize (hosts:read to read
// jobs and schedules, rpc:invoke to start, cancel and schedule them)
// and draw a start from the caller's RPC budget.
func RegisterV1ResumableJobRoutes(engine *gin.Engine, h *ResumableJobsHandler, rbac *RBAC) {
	h.ops = operations.New(operations.Deps{DB: h.db, Limiter: rbac.RPCThrottle(), Resumable: h.runner})
	g := engine.Group("/api/v1/projects/:pid")
	g.Use(rbac.RequireAuth())
	g.GET("/resumable-jobs", h.ListJobs)
	g.GET("/resumable-jobs/:jid", h.GetJob)
	g.GET("/resumable-job-schedules", h.ListSchedules)
	g.POST("/resumable-jobs", h.StartJob)
	g.POST("/resumable-jobs/:jid/cancel", h.CancelJob)
	g.POST("/resumable-job-schedules", h.CreateSchedule)
	g.DELETE("/resumable-job-schedules/:sid", h.DeleteSchedule)
}
