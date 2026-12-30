package storage

import (
	"context"
	"database/sql"
	"fmt"
)

// Readings of a host that wait for a place on the server: queued rows of
// bulk_tasks with one host each.

// BulkTaskWaitsError is why Create stored nothing: with OneWaiting, the task ID
// waits to do the same on the host since CreatedAt.
type BulkTaskWaitsError struct {
	ID        string
	CreatedAt int64
}

func (e *BulkTaskWaitsError) Error() string { return "bulk_tasks: " + e.ID + " waits for the same" }

// ActiveRead is a reading that waits or goes on as a task.
type ActiveRead struct {
	TaskID, Read string
	// Waits: no place was free yet. SinceMs is since when it does, or since
	// when it goes on.
	Waits   bool
	SinceMs int64
}

// ActiveReads are the unfinished tasks of a kind on a host, by what they read.
func (r *BulkTasksRepo) ActiveReads(ctx context.Context, kind, hostID string) (map[string]ActiveRead, error) {
	return activeReads(ctx, r.db, kind, hostID)
}

func activeReads(ctx context.Context, db queryer, kind, hostID string) (map[string]ActiveRead, error) {
	rows, err := db.QueryContext(ctx, `SELECT t.id, t.title, h.state, t.created_at, COALESCE(h.started_at, 0)
		FROM bulk_task_hosts h JOIN bulk_tasks t ON t.id = h.task_id
		WHERE h.state IN (`+activeBulkStates+`) AND h.host_id = ? AND t.kind = ? ORDER BY t.created_at`, hostID, kind)
	if err != nil {
		return nil, fmt.Errorf("bulk_tasks: active reads: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]ActiveRead{}
	for rows.Next() {
		var (
			a             ActiveRead
			title, state  string
			asked, starts int64
		)
		if err := rows.Scan(&a.TaskID, &title, &state, &asked, &starts); err != nil {
			return nil, err
		}
		if a.Read, err = openText(title); err != nil {
			continue // Its turn ends it: the runner cannot read it either.
		}
		a.Waits, a.SinceMs = state == BulkQueued, starts
		if a.Waits {
			a.SinceMs = asked
		}
		if was, ok := out[a.Read]; !ok || !was.Waits { // the one that waits, if there are both
			out[a.Read] = a
		}
	}
	return out, rows.Err()
}

// checkOneWaiting refuses t while the same waits for its host. Write
// transactions are serialised, so of two at once the second sees the first.
func checkOneWaiting(ctx context.Context, tx *sql.Tx, t *BulkTask, hosts []*BulkTaskHost) error {
	if !t.OneWaiting {
		return nil
	}
	reads, err := activeReads(ctx, tx, t.Kind, hosts[0].HostID)
	if same, ok := reads[t.Title]; err == nil && ok && same.Waits {
		return &BulkTaskWaitsError{ID: same.TaskID, CreatedAt: same.SinceMs}
	}
	return err
}

// QueuedTask is a task of one host that waits for its turn.
type QueuedTask struct {
	ID, ProjectID, AgentID string
	CreatedAt              int64
}

// QueuedInTurn lists the queued tasks of a kind, each with one host, in the
// order of their turns: first those of who has the fewest that run, on all
// replicas, then the oldest. So nobody holds up the others.
func (r *BulkTasksRepo) QueuedInTurn(ctx context.Context, kind string) ([]QueuedTask, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT t.id, t.project_id, h.agent_id, t.created_at
		FROM bulk_task_hosts h JOIN bulk_tasks t ON t.id = h.task_id
		LEFT JOIN (SELECT o.created_by, COUNT(*) AS n FROM bulk_task_hosts r JOIN bulk_tasks o ON o.id = r.task_id
			WHERE r.state = 'running' AND r.state IN (`+activeBulkStates+`) AND o.kind = ? GROUP BY o.created_by) busy ON busy.created_by = t.created_by
		WHERE h.state = 'queued' AND h.state IN (`+activeBulkStates+`) AND t.kind = ?
		ORDER BY COALESCE(busy.n, 0), t.created_at, t.id`, kind, kind)
	if err != nil {
		return nil, fmt.Errorf("bulk_tasks: queued in turn: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []QueuedTask
	for rows.Next() {
		var q QueuedTask
		if err := rows.Scan(&q.ID, &q.ProjectID, &q.AgentID, &q.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, q)
	}
	return out, rows.Err()
}
