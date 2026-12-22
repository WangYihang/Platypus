package storage

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
)

// Session mirrors a row in the sessions table. Every agent connection
// creates one row with disconnected_at=NULL; the disconnect handler
// stamps the timestamp. The row stays forever so the UI can show the
// full connection history per host.
type Session struct {
	ID             string
	ProjectID      string
	IngressAddr    string
	HostID         string
	Alias          string
	User           string
	RemoteAddr     string
	Version        string
	Python2        string
	Python3        string
	InterfacesJSON string
	GroupDispatch  bool
	ConnectedAt    time.Time
	DisconnectedAt *time.Time
}

func (db *DB) Sessions() *SessionRepo { return &SessionRepo{db: db.DB, replicaID: db.ReplicaID} }

type SessionRepo struct {
	db        *sql.DB
	replicaID string
}

func (r *SessionRepo) Insert(ctx context.Context, s *Session) error {
	_, err := r.db.ExecContext(ctx, `
		INSERT INTO sessions
		  (id, project_id, ingress_addr, host_id, alias, "user", remote_addr,
		   version, python2, python3, interfaces_json, group_dispatch,
		   connected_at, disconnected_at, replica_id)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, NULL, ?)`,
		s.ID, s.ProjectID, s.IngressAddr, s.HostID,
		nullIfEmpty(s.Alias), nullIfEmpty(s.User), nullIfEmpty(s.RemoteAddr),
		nullIfEmpty(s.Version), nullIfEmpty(s.Python2), nullIfEmpty(s.Python3),
		nullIfEmpty(s.InterfacesJSON), s.GroupDispatch,
		s.ConnectedAt.UTC(), nullIfEmpty(r.replicaID),
	)
	return err
}

func (r *SessionRepo) Get(ctx context.Context, id string) (*Session, error) {
	return r.queryOne(ctx, `WHERE id = ?`, id)
}

// ListForHost returns a page of the host's sessions (live + historical)
// newest first unless opts.Sort says otherwise, plus the cursor of the next
// page ("" on the last).
func (r *SessionRepo) ListForHost(ctx context.Context, hostID string, opts SessionListOpts) ([]*Session, string, error) {
	return r.listPaged(ctx, []string{"host_id = ?"}, []any{hostID}, opts)
}

func (r *SessionRepo) ListLiveForProject(ctx context.Context, projectID string) ([]*Session, error) {
	return r.queryMany(ctx,
		`WHERE project_id = ? AND disconnected_at IS NULL ORDER BY connected_at DESC`,
		projectID)
}

// SessionListOpts narrows ListForProject. Zero-value (all fields nil/0)
// returns every session for the project, newest first.
type SessionListOpts struct {
	// Live, if non-nil, filters to live (true) or closed-only (false)
	// sessions. Skipped when nil.
	Live *bool
	// Since, if non-nil, restricts to sessions whose connected_at is at
	// or after the given timestamp. Used by the dashboard for "last 24h"
	// time-series.
	Since *time.Time
	// Query keeps the sessions with this case-insensitive substring in
	// their id, user, addresses or alias, or in their host's hostname or
	// alias.
	Query string
	// HostID and User, when set, keep one host's sessions and those of
	// one user name.
	HostID, User string
	// Sort is "" (newest first) or "connected_at".
	SortOpts
	PageOpts
}

// ListForProject returns a page of the project's sessions, newest
// first, with optional live, since and search filters, plus an opaque keyset
// cursor for the next page ("" when exhausted). Powers the SessionsPage
// list view and the dashboard time-series chart.
func (r *SessionRepo) ListForProject(ctx context.Context, projectID string, opts SessionListOpts) ([]*Session, string, error) {
	where := []string{"project_id = ?"}
	args := []any{projectID}
	if opts.Live != nil {
		if *opts.Live {
			where = append(where, "disconnected_at IS NULL")
		} else {
			where = append(where, "disconnected_at IS NOT NULL")
		}
	}
	if opts.Since != nil {
		where = append(where, "connected_at >= ?")
		args = append(args, opts.Since.UTC())
	}
	if opts.HostID != "" {
		where = append(where, "host_id = ?")
		args = append(args, opts.HostID)
	}
	if opts.User != "" {
		where = append(where, `"user" = ?`)
		args = append(args, opts.User)
	}
	if opts.Query != "" {
		pat := "%" + escapeLike(strings.ToLower(opts.Query)) + "%"
		where = append(where, sessionSearch)
		for range strings.Count(sessionSearch, "?") {
			args = append(args, pat)
		}
	}
	return r.listPaged(ctx, where, args, opts)
}

// sessionSearch is the predicate of SessionListOpts.Query.
const sessionSearch = `(LOWER(id) LIKE ? ESCAPE '!'
	OR LOWER(COALESCE("user", '')) LIKE ? ESCAPE '!'
	OR LOWER(COALESCE(remote_addr, '')) LIKE ? ESCAPE '!'
	OR LOWER(ingress_addr) LIKE ? ESCAPE '!'
	OR LOWER(COALESCE(alias, '')) LIKE ? ESCAPE '!'
	OR host_id IN (SELECT id FROM hosts WHERE LOWER(COALESCE(hostname, '')) LIKE ? ESCAPE '!'
		OR LOWER(COALESCE(primary_alias, '')) LIKE ? ESCAPE '!'))`

// listPaged is one page of the sessions matching where.
func (r *SessionRepo) listPaged(ctx context.Context, where []string, args []any, opts SessionListOpts) ([]*Session, string, error) {
	by, err := pickOrder(opts.SortOpts, newestFirst("connected_at", "connected_at"))
	if err != nil {
		return nil, "", err
	}
	after, afterArgs, err := by.after(opts.Cursor)
	if err != nil {
		return nil, "", err
	}
	if after != "" {
		where, args = append(where, after), append(args, afterArgs...)
	}
	q := sessionSelect + " WHERE " + strings.Join(where, " AND ") + by.sql()
	return queryPage(ctx, r.db, q, args, opts.Size(), scanSession,
		func(s *Session) []string { return by.cursor(timeKey(s.ConnectedAt), s.ID) })
}

// DeleteClosedOlderThan removes closed (disconnected_at set) session
// rows whose disconnect is older than cutoff, returning how many it
// deleted. Live rows (disconnected_at NULL) are never touched. Backs
// closed-session retention (#431).
func (r *SessionRepo) DeleteClosedOlderThan(ctx context.Context, cutoff time.Time) (int64, error) {
	res, err := r.db.ExecContext(ctx,
		`DELETE FROM sessions WHERE disconnected_at IS NOT NULL AND disconnected_at < ?`,
		cutoff.UTC())
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// MarkDisconnected stamps disconnected_at on the row if it's currently
// NULL. Idempotent — a second call is a no-op.
func (r *SessionRepo) MarkDisconnected(ctx context.Context, id string) error {
	_, err := r.db.ExecContext(ctx,
		`UPDATE sessions SET disconnected_at = ?
		  WHERE id = ? AND disconnected_at IS NULL`,
		time.Now().UTC(), id)
	return err
}

// StampOpenAuditRowsClosed stamps disconnected_at on every sessions
// row whose disconnected_at is still NULL at server startup. It is
// PURELY an audit-tail closer — it does NOT mean those sessions were
// "really" live, and the result of this call should never be used as
// a presence signal. Live presence is owned exclusively by the
// in-memory core.AgentLinkService; the DB just records open/close
// time windows for history.
//
// Why this exists at all: a previous instance that exited via SIGKILL
// or OOM kill never got to run the per-link defer that stamps
// disconnected_at, leaving rows with an open audit window. Without
// this sweep those windows would stretch forever and skew historical
// queries ("how long was agent X connected on Tuesday"). Stamping at
// startup uses "now" as the close time, which is approximate but
// bounded by the gap between crash and restart.
//
// Returns the number of rows touched so the caller can log a heads-up.
func (r *SessionRepo) StampOpenAuditRowsClosed(ctx context.Context) (int64, error) {
	res, err := r.db.ExecContext(ctx,
		`UPDATE sessions SET disconnected_at = ? WHERE disconnected_at IS NULL`,
		time.Now().UTC())
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// StampReclaimableAuditRowsClosed is StampOpenAuditRowsClosed for a
// multi-replica deployment (#425): it closes only the rows of this
// replica (replicaID) or of a dead one (no heartbeat after liveSince),
// never a link another live replica still holds.
func (r *SessionRepo) StampReclaimableAuditRowsClosed(ctx context.Context, replicaID string, liveSince time.Time) (int64, error) {
	res, err := r.db.ExecContext(ctx,
		`UPDATE sessions SET disconnected_at = ? WHERE disconnected_at IS NULL AND `+reclaimableOwnerClause,
		time.Now().UTC(), replicaID, liveSince.UTC())
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// StampDeadReplicaRowsClosed closes the open rows of replicas without a
// heartbeat after liveSince (#425).
func (r *SessionRepo) StampDeadReplicaRowsClosed(ctx context.Context, liveSince time.Time) (int64, error) {
	res, err := r.db.ExecContext(ctx,
		`UPDATE sessions SET disconnected_at = ? WHERE disconnected_at IS NULL AND `+deadOwnerClause,
		time.Now().UTC(), liveSince.UTC())
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// SetGroupDispatch flips the group_dispatch flag on a session row. The
// runtime object in core keeps its own mirror; this persists the choice
// so it survives restart.
func (r *SessionRepo) SetGroupDispatch(ctx context.Context, id string, on bool) error {
	res, err := r.db.ExecContext(ctx,
		`UPDATE sessions SET group_dispatch = ? WHERE id = ?`, on, id)
	if err != nil {
		return err
	}
	return expectOneRow(res)
}

const sessionSelect = `
	SELECT id, project_id, ingress_addr, host_id, alias, "user", remote_addr,
	       version, python2, python3, interfaces_json, group_dispatch,
	       connected_at, disconnected_at
	  FROM sessions`

func (r *SessionRepo) queryOne(ctx context.Context, where string, args ...any) (*Session, error) {
	row := r.db.QueryRowContext(ctx, sessionSelect+" "+where, args...)
	s, err := scanSession(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return s, nil
}

func (r *SessionRepo) queryMany(ctx context.Context, where string, args ...any) ([]*Session, error) {
	rows, err := r.db.QueryContext(ctx, sessionSelect+" "+where, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	out := []*Session{}
	for rows.Next() {
		s, err := scanSession(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func scanSession(s rowScanner) (*Session, error) {
	var (
		row                                              Session
		alias, userS, remote, version, py2, py3, ifacesJ sql.NullString
		disc                                             sql.NullTime
	)
	err := s.Scan(&row.ID, &row.ProjectID, &row.IngressAddr, &row.HostID,
		&alias, &userS, &remote, &version, &py2, &py3, &ifacesJ,
		&row.GroupDispatch, &row.ConnectedAt, &disc)
	if err != nil {
		return nil, err
	}
	row.Alias = alias.String
	row.User = userS.String
	row.RemoteAddr = remote.String
	row.Version = version.String
	row.Python2 = py2.String
	row.Python3 = py3.String
	row.InterfacesJSON = ifacesJ.String
	if disc.Valid {
		t := disc.Time
		row.DisconnectedAt = &t
	}
	return &row, nil
}
