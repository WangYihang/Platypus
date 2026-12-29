package storage

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"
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
	// workRead is not listed: it is what the server does for somebody.
	workRead = "read"
	// workAct and the action, such as "act:stop": what the server does to a
	// container or a service of the host. Not listed either.
	workAct   = "act:"
	notListed = `kind <> '` + workRead + `' AND kind NOT LIKE '` + workAct + `%'`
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

	// Kept: a terminal that goes on without a browser. DetachedAtMs is since
	// when it has none, or 0.
	Kept         bool
	DetachedAtMs int64
	// Of a kept terminal, for who opened it. ContainerID and Container are
	// where the shell runs, if not on the host itself.
	Shell, ContainerID, Container string
	// Title is that of its window. SignIn is the session that had it last.
	Title, SignIn string
	// Host is the name of the host. Of Kept only.
	Host string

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
		INSERT INTO host_work (id, project_id, host_id, user_id, kind, host_user, replica_id, started_at, kept, container_id, container)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		w.ID, w.ProjectID, w.HostID, w.UserID, w.Kind, w.HostUser, r.replicaID, w.StartedAtMs, boolToInt(w.Kept), w.ContainerID, w.Container)
	return err
}

// readID is the same for each who asks, so there is one at a time.
func readID(hostID, read string) string { return workRead + ":" + hostID + ":" + read }

// BeginRead stores that the server reads something from a host, until End of
// the returned ID. The ID is empty when it does so already, since then.
func (r *HostWorkRepo) BeginRead(ctx context.Context, host *Host, userID, read string, now time.Time) (id string, since time.Time, err error) {
	return r.beginOnce(ctx, host, userID, readID(host.ID, read), workRead, now)
}

func actID(hostID, target string) string { return workAct + hostID + ":" + target }

// BeginAct is BeginRead for what is done to a target on a host, whatever is
// done to it.
func (r *HostWorkRepo) BeginAct(ctx context.Context, host *Host, userID, target, action string, now time.Time) (id string, since time.Time, err error) {
	return r.beginOnce(ctx, host, userID, actID(host.ID, target), workAct+action, now)
}

func (r *HostWorkRepo) beginOnce(ctx context.Context, host *Host, userID, id, kind string, now time.Time) (string, time.Time, error) {
	for range 3 { // the other may end between the two
		res, err := r.db.ExecContext(ctx, `
			INSERT INTO host_work (id, project_id, host_id, user_id, kind, replica_id, started_at)
			VALUES (?, ?, ?, ?, ?, ?, ?) ON CONFLICT (id) DO NOTHING`,
			id, host.ProjectID, host.ID, userID, kind, r.replicaID, now.UnixMilli())
		if err != nil {
			return "", time.Time{}, err
		}
		if n, err := res.RowsAffected(); err != nil || n == 1 {
			return id, now, err
		}
		var ms int64
		err = r.db.QueryRowContext(ctx, `SELECT started_at FROM host_work WHERE id = ?`, id).Scan(&ms)
		if !errors.Is(err, sql.ErrNoRows) {
			return "", time.UnixMilli(ms), err
		}
	}
	return "", now, nil
}

// HostAct is what the server does to a target on a host now.
type HostAct struct {
	Target, Action string
	Since          time.Time
}

// OnHost returns what is being read from a host and since when, and what is
// being done to its containers and services, the oldest first.
func (r *HostWorkRepo) OnHost(ctx context.Context, hostID string) (map[string]time.Time, []HostAct, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT id, kind, started_at FROM host_work
		 WHERE host_id = ? AND NOT (`+notListed+`) ORDER BY started_at, id`, hostID)
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = rows.Close() }()
	reads, acts := map[string]time.Time{}, []HostAct(nil)
	for rows.Next() {
		var id, kind string
		var ms int64
		if err := rows.Scan(&id, &kind, &ms); err != nil {
			return nil, nil, err
		}
		if kind == workRead {
			reads[strings.TrimPrefix(id, readID(hostID, ""))] = time.UnixMilli(ms)
			continue
		}
		acts = append(acts, HostAct{Target: strings.TrimPrefix(id, actID(hostID, "")), Action: strings.TrimPrefix(kind, workAct), Since: time.UnixMilli(ms)})
	}
	return reads, acts, rows.Err()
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

// SetKept writes which shell of a kept terminal started, the session that had it
// last, and since when no browser has it.
func (r *HostWorkRepo) SetKept(ctx context.Context, id, shell, signIn string, detachedAtMs int64) error {
	_, err := r.db.ExecContext(ctx, `UPDATE host_work SET shell = ?, sign_in = ?, detached_at = ? WHERE id = ?`, shell, signIn, detachedAtMs, id)
	return err
}

// SetTitle writes the title of the window of a kept terminal.
func (r *HostWorkRepo) SetTitle(ctx context.Context, id, title string) error {
	_, err := r.db.ExecContext(ctx, `UPDATE host_work SET title = ? WHERE id = ?`, title, id)
	return err
}

// Kept returns the kept terminals of a user, the oldest first.
func (r *HostWorkRepo) Kept(ctx context.Context, reach HostReach, userID string) ([]*HostWork, error) {
	reached, args := reach.ofRows("w")
	return r.list(ctx, `
		SELECT w.id, w.project_id, w.host_id, h.hostname, w.host_user, w.started_at, w.detached_at, w.shell, w.title, w.sign_in, w.container_id, w.container
		  FROM host_work w JOIN hosts h ON h.id = w.host_id WHERE w.kept = 1 AND w.user_id = ?`+reached+` ORDER BY w.started_at, w.id`,
		func(rows *sql.Rows, w *HostWork) error {
			w.Kind, w.UserID, w.Kept = WorkTerminal, userID, true
			return rows.Scan(&w.ID, &w.ProjectID, &w.HostID, &w.Host, &w.HostUser, &w.StartedAtMs, &w.DetachedAtMs, &w.Shell, &w.Title, &w.SignIn, &w.ContainerID, &w.Container)
		}, append([]any{userID}, args...)...)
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
		SELECT w.id, w.kind, w.task_id, w.task_kind, w.automatic, w.host_user, w.detached_at, w.host_id, w.user_id, COALESCE(u.username, ''), w.started_at
		  FROM (
			SELECT id, kind, '' AS task_id, '' AS task_kind, 0 AS automatic, host_user, detached_at, project_id, host_id, user_id, started_at
			  FROM host_work WHERE `+notListed+`
			UNION ALL
			SELECT id, '`+WorkTunnel+`', '', '', 0, '', 0, project_id, host_id, user_id, connected_at
			  FROM tunnels WHERE connected_at > 0
			UNION ALL
			SELECT t.id || ':' || h.seq, '`+WorkTask+`', t.id, t.kind, CASE WHEN t.scheduled + t.new_hosts > 0 THEN 1 ELSE 0 END, t.host_user, 0,
			       t.project_id, h.host_id, t.created_by, COALESCE(h.started_at, t.created_at)
			  FROM bulk_task_hosts h JOIN bulk_tasks t ON t.id = h.task_id
			 WHERE h.state = '`+BulkRunning+`'
		  ) w LEFT JOIN users u ON u.id = w.user_id
		 WHERE w.project_id = ? AND (w.host_id = ? OR ? = '')`+reached+`
		 ORDER BY w.started_at, w.id LIMIT ?`,
		func(rows *sql.Rows, w *HostWork) error {
			var automatic int
			err := rows.Scan(&w.ID, &w.Kind, &w.TaskID, &w.TaskKind, &automatic, &w.HostUser, &w.DetachedAtMs, &w.HostID, &w.UserID, &w.Username, &w.StartedAtMs)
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
