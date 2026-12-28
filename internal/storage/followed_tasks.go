package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// Followed tasks: rows of bulk_tasks written by the code that does the work.
// They are stored running, so the runner of bulk tasks never claims them.

// RunnerJob is the Runner of a host whose work a resumable job does. The task
// has the ID of the job and follows it: both change in one transaction.
const RunnerJob = "job"

// FollowedJob is how far a job is, as the Result of its task's host.
type FollowedJob struct {
	Done  uint64 `json:"done"`
	Total uint64 `json:"total"`
	// Waiting: the agent is offline, and the job goes on when it is back.
	Waiting bool `json:"waiting,omitempty"`
	// Found is what a scan that is done found, by severity.
	Found *SeverityCounts `json:"found,omitempty"`
}

// foundIn counts the problems in the result of a scan or an audit, nil if it
// cannot be read.
func foundIn(result []byte) *SeverityCounts {
	type problem struct{ Severity string }
	var said struct{ Findings, Leaks []problem }
	if json.Unmarshal(result, &said) != nil {
		return nil
	}
	var c SeverityCounts
	for _, p := range append(said.Findings, said.Leaks...) {
		if n := c.of(p.Severity); n != nil {
			*n++
		}
	}
	return &c
}

// Follow stores t with hosts on which work goes on already: h.Runner does it,
// until h.DeadlineAt at most. Settle ends each.
func (r *BulkTasksRepo) Follow(ctx context.Context, t *BulkTask, hosts []*BulkTaskHost) error {
	return r.inTx(ctx, "follow", func(tx *sql.Tx) error { return insertFollowed(ctx, tx, t, hosts) })
}

func insertFollowed(ctx context.Context, tx *sql.Tx, t *BulkTask, hosts []*BulkTaskHost) error {
	var sealed [3]string
	for i, text := range []string{t.Title, t.Request} {
		var err error
		if sealed[i], err = sealText(text); err != nil {
			return err
		}
	}
	if err := checkOneRetry(ctx, tx, t); err != nil {
		return err
	}
	if err := insertBulkTask(ctx, tx, t, sealed); err != nil {
		return err
	}
	rows := make([][]any, len(hosts))
	for i, h := range hosts {
		h.TaskID, h.Seq, h.State, h.StartedAt = t.ID, i, BulkRunning, t.CreatedAt
		rows[i] = []any{t.ID, i, h.HostID, h.AgentID, h.Hostname, h.State, h.Runner, h.StartedAt, nullableMs(h.DeadlineAt)}
	}
	_, err := insertRows(ctx, tx, "bulk_task_hosts", "task_id, seq, host_id, agent_id, hostname, state, runner, started_at, deadline_at", "", rows)
	return err
}

// followJob brings the task of a job, if it has one, in line with it. found is
// what the job found; without it, it is counted in the job's result.
func followJob(ctx context.Context, tx execer, id string, found *SeverityCounts) error {
	var (
		state, why  string
		done, total int64
		ended       sql.NullInt64
		result      []byte
		h           = BulkTaskHost{State: BulkCancelled, Code: BulkCodeCancelled, Error: "the job is gone"}
	)
	err := tx.QueryRowContext(ctx, `SELECT state, error, progress_done, progress_total, finished_at, result FROM resumable_jobs WHERE id = ?`, id).
		Scan(&state, &why, &done, &total, &ended, &result)
	switch {
	case errors.Is(err, sql.ErrNoRows):
	case err != nil:
		return err
	case IsActiveResumableState(state):
		h.State, h.Code, h.Error = BulkRunning, "", ""
	case state == ResumableStateCancelled:
		h.Error = why
	case state == ResumableStateDone && why == "":
		h.State, h.Code, h.Error = BulkSucceeded, "", ""
		if found == nil {
			found = foundIn(result)
		}
	default: // also when it is done, but its result could not be stored
		h.State, h.Code, h.Error = BulkFailed, "", why
	}
	far, _ := json.Marshal(FollowedJob{Done: uint64(max(done, 0)), Total: uint64(max(total, 0)), Waiting: state == ResumableStateWaiting, Found: found})
	if h.State != BulkRunning && !ended.Valid {
		ended = sql.NullInt64{Int64: time.Now().UnixMilli(), Valid: true}
	}
	res, err := tx.ExecContext(ctx, `UPDATE bulk_task_hosts SET state = ?, code = ?, error = ?, result = ?, finished_at = ?
		WHERE task_id = ? AND runner = '`+RunnerJob+`' AND state = 'running'`, h.State, h.Code, h.Error, string(far), ended, id)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 || h.State == BulkRunning {
		return err
	}
	var cancelled sql.NullInt64
	if h.State == BulkCancelled {
		cancelled = ended
	}
	_, err = tx.ExecContext(ctx, `UPDATE bulk_tasks SET finished_at = ?, cancelled_at = ? WHERE id = ?`, ended, cancelled, id)
	return err
}

// FollowEndedJobs ends the tasks whose job ended without them, as under an
// older version of the server, and returns them.
func (r *BulkTasksRepo) FollowEndedJobs(ctx context.Context) ([]string, error) {
	ids, err := r.strings(ctx, `SELECT h.task_id FROM bulk_task_hosts h LEFT JOIN resumable_jobs j ON j.id = h.task_id
		WHERE h.state IN (`+activeBulkStates+`) AND h.runner = '`+RunnerJob+`' AND (j.id IS NULL OR j.state NOT IN (`+activeResumableStates+`))`)
	if err != nil || len(ids) == 0 {
		return nil, err
	}
	return ids, r.inTx(ctx, "follow ended jobs", func(tx *sql.Tx) error {
		for _, id := range ids {
			if err := followJob(ctx, tx, id, nil); err != nil {
				return err
			}
		}
		return nil
	})
}

// change runs q on the job id and has its task follow, if it changed the job.
func (r *ResumableJobsRepo) change(ctx context.Context, id, q string, args ...any) (changed bool, err error) {
	return r.changeFound(ctx, id, nil, q, args...)
}

func (r *ResumableJobsRepo) changeFound(ctx context.Context, id string, found *SeverityCounts, q string, args ...any) (changed bool, err error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return false, fmt.Errorf("resumable_jobs: change: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	n, err := execCount(ctx, tx, q, args...)
	if err == nil && n > 0 {
		err = followJob(ctx, tx, id, found)
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		return false, fmt.Errorf("resumable_jobs: change: %w", err)
	}
	return n == 1, nil
}
