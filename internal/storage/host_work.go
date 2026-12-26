package storage

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"slices"
	"time"
)

// Kinds of work on a host.
const (
	WorkTerminal = "terminal"
	// WorkSharedTerminal: a guest may type in the terminal of somebody else.
	WorkSharedTerminal = "shared_terminal"
	WorkDesktop        = "desktop"
	// WorkSharedDesktop is the same at a desktop.
	WorkSharedDesktop = "shared_desktop"
	WorkDownload      = "download"
	WorkUpload        = "upload"
	WorkCommand       = "command"
	WorkSSH           = "ssh"
	WorkTunnel        = "tunnel"
	WorkTask          = "task"
)

// HostWork is something a user does on a host now.
type HostWork struct {
	ID        string
	ProjectID string
	HostID    string
	UserID    string
	Kind      string
	// HostUser is as whom it is done on the host, "" for the agent's own.
	HostUser    string
	StartedAtMs int64

	// ReplicaID is the replica that holds it. Of Get only.
	ReplicaID string
	// Of List only.
	Username string
	// TaskID and TaskKind are those of a bulk task. Automatic: a schedule
	// or a new host began it, not a person.
	TaskID, TaskKind string
	Automatic        bool
}

// HostWorkRepo stores what no other table knows of, and lists all of it.
type HostWorkRepo struct {
	db        *Pool
	replicaID string
}

func (db *DB) HostWork() *HostWorkRepo { return &HostWorkRepo{db: db.Pool, replicaID: db.ReplicaID} }

// Begin stores w, which this replica holds until End.
func (r *HostWorkRepo) Begin(ctx context.Context, w *HostWork) error {
	_, err := r.db.ExecContext(ctx, `
		INSERT INTO host_work (id, project_id, host_id, user_id, kind, host_user, replica_id, started_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		w.ID, w.ProjectID, w.HostID, w.UserID, w.Kind, w.HostUser, r.replicaID, w.StartedAtMs)
	return err
}

// Get returns the work of this ID on a host in reach, or ErrNotFound.
func (r *HostWorkRepo) Get(ctx context.Context, reach HostReach, id string) (*HostWork, error) {
	w := &HostWork{ID: id}
	in, args := reach.ofRows("host_work")
	err := r.db.QueryRowContext(ctx, `SELECT project_id, host_id, user_id, kind, host_user, started_at, replica_id FROM host_work WHERE id = ?`+in, append([]any{id}, args...)...).
		Scan(&w.ProjectID, &w.HostID, &w.UserID, &w.Kind, &w.HostUser, &w.StartedAtMs, &w.ReplicaID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return w, err
}

// OthersInSessions returns the hosts of a project where somebody else than the
// user has a terminal, a desktop or SSH open.
func (r *HostWorkRepo) OthersInSessions(ctx context.Context, projectID, userID string) (map[string]bool, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT DISTINCT host_id FROM host_work
		 WHERE project_id = ? AND user_id <> ? AND kind IN ('`+WorkTerminal+`', '`+WorkDesktop+`', '`+WorkSSH+`')`, projectID, userID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	hosts := map[string]bool{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		hosts[id] = true
	}
	return hosts, rows.Err()
}

// End forgets the work; it need not be there.
func (r *HostWorkRepo) End(ctx context.Context, id string) error {
	_, err := r.deleteWhere(ctx, `id = ?`, id)
	return err
}

// List returns at most limit of what is done in a project, on one host if
// hostID is set, the oldest first. An upload in parts counts while something
// came since activeSince.
func (r *HostWorkRepo) List(ctx context.Context, reach HostReach, projectID, hostID string, activeSince time.Time, limit int) ([]*HostWork, error) {
	args := []any{projectID, hostID, hostID}
	reached, reachArgs := reach.ofRows("w")
	out, err := r.list(ctx, `
		SELECT w.id, w.kind, w.task_id, w.task_kind, w.automatic, w.host_user, w.host_id, w.user_id, COALESCE(u.username, ''), w.started_at
		  FROM (
			SELECT id, kind, '' AS task_id, '' AS task_kind, 0 AS automatic, host_user, project_id, host_id, user_id, started_at
			  FROM host_work
			UNION ALL
			SELECT id, '`+WorkTunnel+`', '', '', 0, '', project_id, host_id, user_id, connected_at
			  FROM tunnels WHERE connected_at > 0
			UNION ALL
			SELECT t.id || ':' || h.seq, '`+WorkTask+`', t.id, t.kind, CASE WHEN t.scheduled + t.new_hosts > 0 THEN 1 ELSE 0 END, t.host_user,
			       t.project_id, h.host_id, t.created_by, COALESCE(h.started_at, t.created_at)
			  FROM bulk_task_hosts h JOIN bulk_tasks t ON t.id = h.task_id
			 WHERE h.state = '`+BulkRunning+`'
		  ) w LEFT JOIN users u ON u.id = w.user_id
		 WHERE w.project_id = ? AND (w.host_id = ? OR ? = '')`+reached+`
		 ORDER BY w.started_at, w.id LIMIT ?`,
		func(rows *sql.Rows, w *HostWork) error {
			var automatic int
			err := rows.Scan(&w.ID, &w.Kind, &w.TaskID, &w.TaskKind, &automatic, &w.HostUser, &w.HostID, &w.UserID, &w.Username, &w.StartedAtMs)
			w.Automatic = automatic != 0
			return err
		}, slices.Concat(args, reachArgs, []any{limit})...)
	if err != nil {
		return nil, err
	}
	// Beside the others: the time of a transfer has another type.
	reached, reachArgs = reach.ofRows("f")
	uploads, err := r.list(ctx, `
		SELECT f.id, f.host_id, f.user_id, COALESCE(u.username, ''), f.started_at
		  FROM file_uploads p JOIN file_transfers f ON f.id = p.transfer_id LEFT JOIN users u ON u.id = f.user_id
		 WHERE p.last_active_at_ms > ? AND f.project_id = ? AND (f.host_id = ? OR ? = '')`+reached+`
		 ORDER BY f.started_at, f.id LIMIT ?`,
		func(rows *sql.Rows, w *HostWork) error {
			var started time.Time
			w.Kind = WorkUpload
			err := rows.Scan(&w.ID, &w.HostID, &w.UserID, &w.Username, &started)
			w.StartedAtMs = started.UnixMilli()
			return err
		}, slices.Concat([]any{activeSince.UnixMilli()}, args, reachArgs, []any{limit})...)
	if err != nil {
		return nil, err
	}
	out = append(out, uploads...)
	slices.SortStableFunc(out, func(a, b *HostWork) int { return cmp.Compare(a.StartedAtMs, b.StartedAtMs) })
	return out[:min(len(out), limit)], nil
}

func (r *HostWorkRepo) list(ctx context.Context, q string, scan func(*sql.Rows, *HostWork) error, args ...any) ([]*HostWork, error) {
	rows, err := r.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []*HostWork{}
	for rows.Next() {
		w := &HostWork{}
		if err := scan(rows, w); err != nil {
			return nil, err
		}
		out = append(out, w)
	}
	return out, rows.Err()
}

// DeleteHeld forgets what a previous run of this server held.
func (r *HostWorkRepo) DeleteHeld(ctx context.Context) (int64, error) {
	return r.deleteWhere(ctx, `1 = 1`)
}

// DeleteReclaimable is DeleteHeld with several replicas: only what this
// replica held, and those without a heartbeat after liveSince.
func (r *HostWorkRepo) DeleteReclaimable(ctx context.Context, liveSince time.Time) (int64, error) {
	return r.deleteWhere(ctx, reclaimableOwnerClause, r.replicaID, liveSince.UTC())
}

// DeleteOfDeadReplicas forgets what replicas without a heartbeat after
// liveSince held.
func (r *HostWorkRepo) DeleteOfDeadReplicas(ctx context.Context, liveSince time.Time) (int64, error) {
	return r.deleteWhere(ctx, deadOwnerClause, liveSince.UTC())
}

func (r *HostWorkRepo) deleteWhere(ctx context.Context, where string, args ...any) (int64, error) {
	//nolint:gosec // G202: constant fragments, values bound
	res, err := r.db.ExecContext(ctx, `DELETE FROM host_work WHERE `+where, args...)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}
