package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Resumable job states. Values match the CHECK constraint in
// migrations/000037_resumable_jobs.up.sql.
const (
	ResumableStateRunning = "running"
	ResumableStatePaused  = "paused"
	// ResumableStateWaiting parks a job whose agent is offline. It is
	// an active state (the runner still owns it and CancelActiveForHost
	// still cancels it) but it is not due until the agent connects or
	// the slow safety re-check horizon in next_run_at elapses.
	ResumableStateWaiting   = "waiting"
	ResumableStateDone      = "done"
	ResumableStateFailed    = "failed"
	ResumableStateCancelled = "cancelled"
)

// activeResumableStates is the SQL list literal shared by every query
// that selects jobs the runner still drives. Kept in one place so the
// `waiting` addition stays consistent across the one-active
// uniqueness index, the due scan, and the cancel/update guards.
const activeResumableStates = `'running','paused','waiting'`

// Schedule cadences. Values match the CHECK constraint.
const (
	ScheduleEveryOnce   = "once"
	ScheduleEveryHourly = "hourly"
	ScheduleEveryDaily  = "daily"
	ScheduleEveryWeekly = "weekly"
)

// ErrActiveJobExists is returned by ResumableJobsRepo.Create when a
// running or paused job already exists for the same (agent, plugin,
// method). Handlers map it to 409.
var ErrActiveJobExists = errors.New("storage: an active resumable job already exists for this agent, plugin and method")

// IsActiveResumableState reports whether state is one the runner
// still drives.
func IsActiveResumableState(state string) bool {
	return state == ResumableStateRunning || state == ResumableStatePaused ||
		state == ResumableStateWaiting
}

// ResumableJob is one row of resumable_jobs. Times are unix ms.
type ResumableJob struct {
	ID                  string
	ProjectID           string
	HostID              string
	AgentID             string
	PluginID            string
	Method              string
	RequestJSON         string
	State               string
	Token               string
	ProgressDone        uint64
	ProgressTotal       uint64
	ProgressNote        string
	Segments            int
	ConsecutiveFailures int
	PauseMs             int64
	Error               string
	// Result is the latest cumulative result. Left nil by List /
	// ListActive (which skip the BLOB); populated by Get.
	Result []byte
	// Found is what a scan that is done found, for its task: not stored here.
	Found      *SeverityCounts
	ScheduleID string
	CreatedBy  string
	CreatedAt  int64
	UpdatedAt  int64
	NextRunAt  int64
	FinishedAt int64 // 0 = not finished
}

// ResumableJobFilter narrows List. Zero values are ignored. Limit
// defaults to 50 and is capped at 500.
type ResumableJobFilter struct {
	ProjectID string
	HostID    string
	AgentID   string
	PluginID  string
	Method    string
	State     string
	Limit     int
}

// ResumableJobSchedule is one row of resumable_job_schedules.
type ResumableJobSchedule struct {
	ID          string
	ProjectID   string
	AgentID     string // "" = every eligible agent in the project
	PluginID    string
	Method      string
	RequestJSON string
	PauseMs     int64
	Every       string
	Enabled     bool
	NextRunAt   int64
	LastRunAt   int64 // 0 = never fired
	CreatedBy   string
	CreatedAt   int64
	// DisabledReason says why the runner disabled the schedule (its
	// creator may no longer start its jobs); "" otherwise.
	DisabledReason string
}

// ResumableJobs returns the repo accessor.
func (db *DB) ResumableJobs() *ResumableJobsRepo { return &ResumableJobsRepo{db: db.Pool} }

// ResumableJobsRepo persists resumable jobs and their schedules.
type ResumableJobsRepo struct{ db *Pool }

const resumableJobMetaCols = "id, project_id, host_id, agent_id, plugin_id, method, request_json, state, token, " +
	"progress_done, progress_total, progress_note, segments, consecutive_failures, pause_ms, error, " +
	"schedule_id, created_by, created_at, updated_at, next_run_at, finished_at"

func scanResumableJob(s interface{ Scan(...any) error }, withResult bool) (*ResumableJob, error) {
	var (
		j        ResumableJob
		finished sql.NullInt64
		done     int64
		total    int64
	)
	dest := []any{
		&j.ID, &j.ProjectID, &j.HostID, &j.AgentID, &j.PluginID, &j.Method, &j.RequestJSON, &j.State, &j.Token,
		&done, &total, &j.ProgressNote, &j.Segments, &j.ConsecutiveFailures, &j.PauseMs, &j.Error,
		&j.ScheduleID, &j.CreatedBy, &j.CreatedAt, &j.UpdatedAt, &j.NextRunAt, &finished,
	}
	if withResult {
		dest = append(dest, &j.Result)
	}
	if err := s.Scan(dest...); err != nil {
		return nil, err
	}
	j.ProgressDone = uint64(max(done, 0))
	j.ProgressTotal = uint64(max(total, 0))
	if finished.Valid {
		j.FinishedAt = finished.Int64
	}
	return &j, nil
}

func nullableMs(v int64) any {
	if v == 0 {
		return nil
	}
	return v
}

func clampUint64(v uint64) int64 {
	const maxInt64 = 1<<63 - 1
	if v > maxInt64 {
		return maxInt64
	}
	return int64(v)
}

// Create inserts j. Returns ErrActiveJobExists when j is active and
// another active job exists for the same (agent, plugin, method).
func (r *ResumableJobsRepo) Create(ctx context.Context, j *ResumableJob) error {
	return r.CreateFollowed(ctx, j, nil)
}

// CreateFollowed is Create with the task that follows the job on its host, if
// it is not nil: it gets the job's ID.
func (r *ResumableJobsRepo) CreateFollowed(ctx context.Context, j *ResumableJob, t *BulkTask) error {
	tx, err := checkedTx(ctx, r.db)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := insertJob(ctx, tx, j); err != nil {
		return err
	}
	if t != nil {
		t.ID, t.ProjectID, t.CreatedAt, t.CreatedBy, t.MaxConcurrency = j.ID, j.ProjectID, j.CreatedAt, j.CreatedBy, 1
		h := &BulkTaskHost{HostID: j.HostID, AgentID: j.AgentID, Runner: RunnerJob}
		if err := tx.QueryRowContext(ctx, `SELECT hostname FROM hosts WHERE id = ?`, j.HostID).Scan(&h.Hostname); err != nil {
			return fmt.Errorf("resumable_jobs: host: %w", err)
		}
		if err := insertFollowed(ctx, tx, t, []*BulkTaskHost{h}); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func insertJob(ctx context.Context, tx *sql.Tx, j *ResumableJob) error {
	_, err := tx.ExecContext(ctx, `
		INSERT INTO resumable_jobs (`+resumableJobMetaCols+`, result)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		j.ID, j.ProjectID, j.HostID, j.AgentID, j.PluginID, j.Method, j.RequestJSON, j.State, j.Token,
		clampUint64(j.ProgressDone), clampUint64(j.ProgressTotal), j.ProgressNote, j.Segments, j.ConsecutiveFailures,
		j.PauseMs, j.Error, j.ScheduleID, j.CreatedBy, j.CreatedAt, j.UpdatedAt, j.NextRunAt, nullableMs(j.FinishedAt),
		j.Result,
	)
	// The one-active-job rule is the partial unique index
	// idx_resumable_jobs_one_active, which makes concurrent Creates safe
	// on both backends; SQLite names it by its columns.
	if what, ok := uniqueViolation(err); ok &&
		(what == "idx_resumable_jobs_one_active" || strings.Contains(what, "resumable_jobs.agent_id")) {
		return ErrActiveJobExists
	}
	if err != nil {
		return fmt.Errorf("resumable_jobs: insert: %w", err)
	}
	return nil
}

// Get returns the job (with its latest result) or ErrNotFound.
func (r *ResumableJobsRepo) Get(ctx context.Context, id string) (*ResumableJob, error) {
	row := r.db.QueryRowContext(ctx,
		`SELECT `+resumableJobMetaCols+`, result FROM resumable_jobs WHERE id = ?`, id)
	j, err := scanResumableJob(row, true)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return j, err
}

// List returns jobs on hosts in reach, newest-first, without their result BLOB.
func (r *ResumableJobsRepo) List(ctx context.Context, reach HostReach, f ResumableJobFilter) ([]*ResumableJob, error) {
	where, args := reach.among("resumable_jobs", nil, nil)
	add := func(col, v string) {
		if v != "" {
			where = append(where, col+" = ?")
			args = append(args, v)
		}
	}
	add("project_id", f.ProjectID)
	add("host_id", f.HostID)
	add("agent_id", f.AgentID)
	add("plugin_id", f.PluginID)
	add("method", f.Method)
	add("state", f.State)
	q := `SELECT ` + resumableJobMetaCols + ` FROM resumable_jobs`
	if len(where) > 0 {
		q += " WHERE " + strings.Join(where, " AND ")
	}
	limit := f.Limit
	if limit <= 0 {
		limit = 50
	}
	limit = min(limit, 500)
	q += " ORDER BY created_at DESC, id DESC LIMIT ?"
	args = append(args, limit)
	return r.queryJobs(ctx, q, args...)
}

// ListActive returns every active (running / paused / waiting) job,
// without results.
func (r *ResumableJobsRepo) ListActive(ctx context.Context) ([]*ResumableJob, error) {
	return r.queryJobs(ctx, `SELECT `+resumableJobMetaCols+` FROM resumable_jobs
		WHERE state IN (`+activeResumableStates+`) ORDER BY next_run_at ASC`)
}

// DueJob is the minimal projection the runner's tick needs to decide
// what to dispatch: no request_json, no result BLOB. The heavy request
// payload is re-read under the claim in runSegment via Get.
type DueJob struct {
	ID        string
	AgentID   string
	State     string
	NextRunAt int64
}

// ListDue returns active jobs whose next_run_at <= now, soonest first,
// capped at limit (<= 0 means no cap). It reads only the scheduling
// columns and is backed by idx_resumable_jobs_active_due, so a tick
// with thousands of parked `waiting` rows touches only the due ones.
// limit should be the number of free segment slots.
func (r *ResumableJobsRepo) ListDue(ctx context.Context, now int64, limit int) ([]DueJob, error) {
	q := `SELECT id, agent_id, state, next_run_at FROM resumable_jobs
		WHERE state IN (` + activeResumableStates + `) AND next_run_at <= ?
		ORDER BY next_run_at ASC`
	args := []any{now}
	if limit > 0 {
		q += ` LIMIT ?`
		args = append(args, limit)
	}
	rows, err := r.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []DueJob{}
	for rows.Next() {
		var j DueJob
		if err := rows.Scan(&j.ID, &j.AgentID, &j.State, &j.NextRunAt); err != nil {
			return nil, err
		}
		out = append(out, j)
	}
	return out, rows.Err()
}

// MarkWaiting parks an active job as `waiting` (agent offline) with
// reason recorded and next_run_at set to the safety re-check horizon,
// so the tick stops returning it every second. No-op (returns false)
// when the row is no longer active. Only the state/error/timing columns
// are touched, so no full row load is needed.
func (r *ResumableJobsRepo) MarkWaiting(ctx context.Context, id, reason string, nextRunAt, updatedAt int64) (bool, error) {
	return r.change(ctx, id, `
		UPDATE resumable_jobs SET state = 'waiting', error = ?, updated_at = ?, next_run_at = ?
		 WHERE id = ? AND state IN (`+activeResumableStates+`)`,
		reason, updatedAt, nextRunAt, id)
}

// WakeAgentJobs makes every parked `waiting` job of agentID due now, so
// the next tick dispatches it. Returns how many it woke. Called from
// the agent-connect event.
func (r *ResumableJobsRepo) WakeAgentJobs(ctx context.Context, agentID string, now int64) (int64, error) {
	if agentID == "" {
		return 0, nil
	}
	res, err := r.db.ExecContext(ctx, `
		UPDATE resumable_jobs SET next_run_at = ?, updated_at = ?
		 WHERE agent_id = ? AND state = 'waiting'`, now, now, agentID)
	if err != nil {
		return 0, fmt.Errorf("resumable_jobs: wake agent jobs: %w", err)
	}
	return res.RowsAffected()
}

// DeleteFinishedOlderThan removes terminal (done / failed / cancelled)
// jobs whose finished_at is older than cutoff (unix ms), returning how
// many rows it deleted. Active jobs are never touched. Backs finished-
// job retention.
func (r *ResumableJobsRepo) DeleteFinishedOlderThan(ctx context.Context, cutoffMs int64) (int64, error) {
	res, err := r.db.ExecContext(ctx, `
		DELETE FROM resumable_jobs
		 WHERE state IN ('done','failed','cancelled')
		   AND finished_at IS NOT NULL AND finished_at < ?`, cutoffMs)
	if err != nil {
		return 0, fmt.Errorf("resumable_jobs: delete finished: %w", err)
	}
	return res.RowsAffected()
}

func (r *ResumableJobsRepo) queryJobs(ctx context.Context, q string, args ...any) ([]*ResumableJob, error) {
	rows, err := r.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []*ResumableJob{}
	for rows.Next() {
		j, err := scanResumableJob(rows, false)
		if err != nil {
			return nil, err
		}
		out = append(out, j)
	}
	return out, rows.Err()
}

// UpdateActive writes j only while the stored job is still running or paused.
// It returns false, and writes nothing, if that ended meanwhile, for example
// because the operator cancelled it. Without withResult the stored result
// stays.
func (r *ResumableJobsRepo) UpdateActive(ctx context.Context, j *ResumableJob, withResult bool) (bool, error) {
	q := `UPDATE resumable_jobs SET
		state = ?, token = ?, progress_done = ?, progress_total = ?, progress_note = ?,
		segments = ?, consecutive_failures = ?, error = ?, updated_at = ?, next_run_at = ?, finished_at = ?`
	args := []any{
		j.State, j.Token, clampUint64(j.ProgressDone), clampUint64(j.ProgressTotal), j.ProgressNote,
		j.Segments, j.ConsecutiveFailures, j.Error, j.UpdatedAt, j.NextRunAt, nullableMs(j.FinishedAt),
	}
	if withResult {
		q += `, result = ?`
		args = append(args, j.Result)
	}
	q += ` WHERE id = ? AND state IN (` + activeResumableStates + `)`
	args = append(args, j.ID)
	return r.changeFound(ctx, j.ID, j.Found, q, args...)
}

// Cancel moves an active job to cancelled. Returns ErrNotFound when
// the id is unknown and (false, nil) when it is already terminal.
func (r *ResumableJobsRepo) Cancel(ctx context.Context, id string, at time.Time) (bool, error) {
	ms := at.UnixMilli()
	done, err := r.change(ctx, id, `
		UPDATE resumable_jobs SET state = 'cancelled', updated_at = ?, finished_at = ?
		 WHERE id = ? AND state IN (`+activeResumableStates+`)`, ms, ms, id)
	if err != nil || done {
		return done, err
	}
	if _, err := r.Get(ctx, id); err != nil {
		return false, err
	}
	return false, nil
}

// CancelActiveForHost moves every running / paused job of hostID to
// cancelled with reason recorded in error, and returns the ids it
// cancelled. Used when the host is archived: its agent will not come
// back under that host, so a paused job would otherwise wait forever.
func (r *ResumableJobsRepo) CancelActiveForHost(ctx context.Context, hostID, reason string, at time.Time) ([]string, error) {
	if hostID == "" {
		return nil, nil
	}
	ms := at.UnixMilli()
	active, err := r.queryJobs(ctx, `SELECT `+resumableJobMetaCols+` FROM resumable_jobs
		WHERE host_id = ? AND state IN (`+activeResumableStates+`)`, hostID)
	if err != nil {
		return nil, fmt.Errorf("resumable_jobs: cancel for host: %w", err)
	}
	ids := []string{}
	for _, j := range active {
		done, err := r.change(ctx, j.ID, `
			UPDATE resumable_jobs SET state = 'cancelled', error = ?, updated_at = ?, finished_at = ?
			 WHERE id = ? AND state IN (`+activeResumableStates+`)`, reason, ms, ms, j.ID)
		if err != nil {
			return ids, err
		}
		if done {
			ids = append(ids, j.ID)
		}
	}
	return ids, nil
}

// --- schedules ---

const scheduleCols = "id, project_id, agent_id, plugin_id, method, request_json, pause_ms, every, enabled, " +
	"next_run_at, last_run_at, created_by, created_at, disabled_reason"

func scanSchedule(s interface{ Scan(...any) error }) (*ResumableJobSchedule, error) {
	var (
		sc      ResumableJobSchedule
		enabled int
		last    sql.NullInt64
	)
	if err := s.Scan(&sc.ID, &sc.ProjectID, &sc.AgentID, &sc.PluginID, &sc.Method, &sc.RequestJSON,
		&sc.PauseMs, &sc.Every, &enabled, &sc.NextRunAt, &last, &sc.CreatedBy, &sc.CreatedAt, &sc.DisabledReason); err != nil {
		return nil, err
	}
	sc.Enabled = enabled != 0
	if last.Valid {
		sc.LastRunAt = last.Int64
	}
	return &sc, nil
}

// CreateSchedule inserts sc.
func (r *ResumableJobsRepo) CreateSchedule(ctx context.Context, sc *ResumableJobSchedule) error {
	_, err := checkedExec(ctx, r.db, `INSERT INTO resumable_job_schedules (`+scheduleCols+`)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		sc.ID, sc.ProjectID, sc.AgentID, sc.PluginID, sc.Method, sc.RequestJSON, sc.PauseMs, sc.Every,
		boolToInt(sc.Enabled), sc.NextRunAt, nullableMs(sc.LastRunAt), sc.CreatedBy, sc.CreatedAt, sc.DisabledReason)
	if err != nil {
		return fmt.Errorf("resumable_job_schedules: insert: %w", err)
	}
	return nil
}

// GetSchedule returns the schedule or ErrNotFound.
func (r *ResumableJobsRepo) GetSchedule(ctx context.Context, id string) (*ResumableJobSchedule, error) {
	sc, err := scanSchedule(r.db.QueryRowContext(ctx,
		`SELECT `+scheduleCols+` FROM resumable_job_schedules WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return sc, err
}

// ListSchedules returns a project's schedules newest-first. agentID
// narrows to one agent's schedules plus the project-wide ones when
// non-empty. Who reaches only some hosts gets the schedules of these.
func (r *ResumableJobsRepo) ListSchedules(ctx context.Context, reach HostReach, projectID, agentID string) ([]*ResumableJobSchedule, error) {
	reached, args := reach.where("resumable_job_schedules.project_id", "(SELECT h.id FROM hosts h WHERE h.agent_id = resumable_job_schedules.agent_id)")
	q := `SELECT ` + scheduleCols + ` FROM resumable_job_schedules WHERE project_id = ?` + reached
	args = append([]any{projectID}, args...)
	if agentID != "" {
		q += ` AND (agent_id = ? OR agent_id = '')`
		args = append(args, agentID)
	}
	q += ` ORDER BY created_at DESC, id DESC`
	return r.querySchedules(ctx, q, args...)
}

// DueSchedules returns enabled schedules whose next_run_at <= now.
func (r *ResumableJobsRepo) DueSchedules(ctx context.Context, now time.Time) ([]*ResumableJobSchedule, error) {
	return r.querySchedules(ctx, `SELECT `+scheduleCols+` FROM resumable_job_schedules
		WHERE enabled = 1 AND next_run_at <= ? ORDER BY next_run_at ASC`, now.UnixMilli())
}

func (r *ResumableJobsRepo) querySchedules(ctx context.Context, q string, args ...any) ([]*ResumableJobSchedule, error) {
	rows, err := r.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []*ResumableJobSchedule{}
	for rows.Next() {
		sc, err := scanSchedule(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, sc)
	}
	return out, rows.Err()
}

// MarkScheduleFired records a firing: last_run_at = firedAt, the next
// due time, and whether the schedule stays enabled (a "once"
// schedule disables itself).
func (r *ResumableJobsRepo) MarkScheduleFired(ctx context.Context, id string, firedAt time.Time, next int64, enabled bool) error {
	_, err := r.db.ExecContext(ctx, `UPDATE resumable_job_schedules
		SET last_run_at = ?, next_run_at = ?, enabled = ? WHERE id = ?`,
		firedAt.UnixMilli(), next, boolToInt(enabled), id)
	if err != nil {
		return fmt.Errorf("resumable_job_schedules: mark fired: %w", err)
	}
	return nil
}

// DisableSchedule stops a schedule from firing and records why.
func (r *ResumableJobsRepo) DisableSchedule(ctx context.Context, id, reason string) error {
	_, err := r.db.ExecContext(ctx, `UPDATE resumable_job_schedules
		SET enabled = 0, disabled_reason = ? WHERE id = ?`, reason, id)
	if err != nil {
		return fmt.Errorf("resumable_job_schedules: disable: %w", err)
	}
	return nil
}

// DeleteSchedule removes the schedule. Returns ErrNotFound when no
// row in projectID has that id. Jobs it already started keep running.
func (r *ResumableJobsRepo) DeleteSchedule(ctx context.Context, projectID, id string) error {
	res, err := r.db.ExecContext(ctx,
		`DELETE FROM resumable_job_schedules WHERE id = ? AND project_id = ?`, id, projectID)
	if err != nil {
		return fmt.Errorf("resumable_job_schedules: delete: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}
