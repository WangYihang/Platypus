package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// The runs of scripts, which are bulk tasks.

// LatestOfScripts returns the latest run with a host in reach of each script that has one.
func (r *BulkTasksRepo) LatestOfScripts(ctx context.Context, reach HostReach, scriptIDs []string) (map[string]*BulkTask, error) {
	out := map[string]*BulkTask{}
	if len(scriptIDs) == 0 {
		return out, nil
	}
	in, args := inList(scriptIDs)
	seen, seenArgs := bulkTasksIn(reach, "l", false)
	//nolint:gosec // G202: constant fragments, values bound
	tasks, _, err := queryPage(ctx, r.db, `SELECT `+bulkTaskCols+` FROM bulk_tasks t WHERE script_id IN (`+in+`)
		AND id = (SELECT l.id FROM bulk_tasks l WHERE l.script_id = t.script_id AND l.script_id <> ''`+seen+` ORDER BY l.created_at DESC, l.id DESC LIMIT 1)`,
		append(args, seenArgs...), len(scriptIDs),
		func(s rowScanner) (*BulkTask, error) { return scanBulkTask(s) }, func(*BulkTask) []string { return nil })
	if err != nil {
		return nil, fmt.Errorf("bulk_tasks: latest of scripts: %w", err)
	}
	for _, t := range tasks {
		out[t.ScriptID] = t
	}
	return out, r.count(ctx, reach, tasks)
}

// ScriptRuns reports whether a run of the script has unfinished hosts.
func (r *BulkTasksRepo) ScriptRuns(ctx context.Context, scriptID string) (bool, error) {
	var n int
	err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM bulk_tasks WHERE script_id = ? AND script_id <> '' AND finished_at IS NULL`, scriptID).Scan(&n)
	if err != nil {
		return false, fmt.Errorf("bulk_tasks: script runs: %w", err)
	}
	return n > 0, nil
}

// LastScheduled returns the scheduled run of the script that finished last,
// nil without one.
func (r *BulkTasksRepo) LastScheduled(ctx context.Context, scriptID string) (*BulkTask, error) {
	t, err := scanBulkTask(r.db.QueryRowContext(ctx, `SELECT `+bulkTaskCols+` FROM bulk_tasks
		WHERE script_id = ? AND script_id <> '' AND scheduled = 1 AND finished_at IS NOT NULL ORDER BY created_at DESC, id DESC LIMIT 1`, scriptID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("bulk_tasks: last scheduled: %w", err)
	}
	return t, r.count(ctx, AllHosts(), []*BulkTask{t})
}

// KeepScheduled deletes the finished scheduled runs of a script but the last
// keep of them.
func (r *BulkTasksRepo) KeepScheduled(ctx context.Context, scriptID string, keep int) error {
	if _, err := r.db.ExecContext(ctx, `DELETE FROM bulk_tasks WHERE script_id = ? AND script_id <> '' AND scheduled = 1 AND finished_at IS NOT NULL
		AND id NOT IN (SELECT id FROM bulk_tasks WHERE script_id = ? AND script_id <> '' AND scheduled = 1 ORDER BY created_at DESC, id DESC LIMIT ?)`,
		scriptID, scriptID, keep); err != nil {
		return fmt.Errorf("bulk_tasks: keep scheduled: %w", err)
	}
	return nil
}

// BulkCodeStopped is the code of hosts that were cancelled because others
// failed (BulkTask.StopAfter).
const BulkCodeStopped = "stopped"

// BulkCodeCopiesBlocked: a user of the host is in the way of the folder for the
// old files. That says nothing of the other hosts, so it does not stop them.
const BulkCodeCopiesBlocked = "copies_blocked"

// stopBulkTask cancels what is queued once StopAfter hosts of the task failed,
// or may have.
func stopBulkTask(ctx context.Context, tx *sql.Tx, id string, now time.Time) error {
	_, err := tx.ExecContext(ctx, `UPDATE bulk_task_hosts SET state = '`+BulkCancelled+`', code = '`+BulkCodeStopped+`', error = ?, finished_at = ?
		WHERE task_id = ? AND state = '`+BulkQueued+`' AND EXISTS (SELECT 1 FROM bulk_tasks t WHERE t.id = ? AND t.stop_after > 0
			AND t.stop_after <= (SELECT COUNT(*) FROM bulk_task_hosts f WHERE f.task_id = ? AND f.state IN ('`+BulkFailed+`', '`+BulkUnknown+`')
				AND f.code <> '`+BulkCodeCopiesBlocked+`'))`,
		"not started, because other hosts failed", now.UnixMilli(), id, id, id)
	return err
}
