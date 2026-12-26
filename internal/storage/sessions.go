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

func (db *DB) Sessions() *SessionRepo {
	return &SessionRepo{db: db.Pool, of: db, replicaID: db.ReplicaID}
}

type SessionRepo struct {
	db        *Pool
	of        *DB // knows which agents are connected
	replicaID string
}

func (r *SessionRepo) Insert(ctx context.Context, s *Session) error {
	return r.insert(ctx, r.db, s)
}

func (r *SessionRepo) insert(ctx context.Context, db execer, s *Session) error {
	_, err := db.ExecContext(ctx, `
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

// ListLiveForProject returns the project's open sessions on hosts in reach,
// newest first.
func (r *SessionRepo) ListLiveForProject(ctx context.Context, reach HostReach, projectID string) ([]*Session, error) {
	reached, args := reach.ofRows("sessions")
	return r.queryMany(ctx,
		`WHERE project_id = ? AND disconnected_at IS NULL`+reached+` ORDER BY connected_at DESC`,
		append([]any{projectID}, args...)...)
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

// ListForProject returns a page of the project's sessions on hosts in reach, newest
// first, with optional live, since and search filters, plus an opaque keyset
// cursor for the next page ("" when exhausted). Powers the SessionsPage
// list view and the dashboard time-series chart.
func (r *SessionRepo) ListForProject(ctx context.Context, reach HostReach, projectID string, opts SessionListOpts) ([]*Session, string, error) {
	where, args := reach.among("sessions", []string{"project_id = ?"}, []any{projectID})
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
// closed-session retention.
func (r *SessionRepo) DeleteClosedOlderThan(ctx context.Context, cutoff time.Time) (int64, error) {
	res, err := r.db.ExecContext(ctx,
		`DELETE FROM sessions WHERE disconnected_at IS NOT NULL AND disconnected_at < ?`,
		cutoff.UTC())
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// MaxSessionsOfHost is how many closed sessions of one host are kept, however
// short they are: those of a month in which it connects every four minutes.
const MaxSessionsOfHost = 10_000

// DeleteClosedBeyond removes the oldest closed sessions of the hosts that have
// more than most, and returns how many it deleted.
func (r *SessionRepo) DeleteClosedBeyond(ctx context.Context, most int) (deleted int64, err error) {
	hosts, err := relayRows(ctx, r.db, func(rows *sql.Rows) (id string, err error) {
		err = rows.Scan(&id)
		return id, err
	}, `SELECT host_id FROM sessions WHERE disconnected_at IS NOT NULL GROUP BY host_id HAVING COUNT(*) > ?`, most)
	if err != nil {
		return 0, err
	}
	for _, id := range hosts {
		res, err := r.db.ExecContext(ctx, `
			DELETE FROM sessions WHERE host_id = ? AND disconnected_at IS NOT NULL AND disconnected_at <= (
			       SELECT disconnected_at FROM sessions WHERE host_id = ? AND disconnected_at IS NOT NULL
			        ORDER BY disconnected_at DESC, id DESC LIMIT 1 OFFSET ?)`, id, id, most)
		if err != nil {
			return deleted, err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return deleted, err
		}
		deleted += n
	}
	return deleted, nil
}

// SessionEnd is when the link of a session ended, and who said so, one of
// EndedBy….
type SessionEnd struct {
	ID string
	At time.Time
	By string
}

const (
	sessionsAtOnce = 1000        // SQLite and PostgreSQL take 32766 arguments and more
	sessionsWithin = time.Second // rows closed together get one time
	// stoppedWithin is that for a server that stops: it may have little time.
	stoppedWithin = 10 * time.Second
)

// EndAll closes the open ones of these sessions, sorted by time, and writes that
// they ended to the activity log. It takes three statements for all that ended
// within a second, or as the server stopped, and returns how many it closed. The last round trip is not
// written; the first one was.
func (r *SessionRepo) EndAll(ctx context.Context, ends []SessionEnd) (int64, error) {
	var closed int64
	for len(ends) > 0 {
		n, within := 1, sessionsWithin
		if ends[0].By == EndedByServer {
			within = stoppedWithin
		}
		for n < min(len(ends), sessionsAtOnce) && ends[n].By == ends[0].By && ends[n].At.Sub(ends[0].At) < within {
			n++
		}
		err := inTx(ctx, r.db, func(tx *sql.Tx) error {
			done, err := endSessions(ctx, tx, ends[:n])
			closed += done
			return err
		})
		if err != nil {
			return closed, err
		}
		ends = ends[n:]
	}
	return closed, nil
}

// endSessions closes those of ends that are open, all with the By of the first.
func endSessions(ctx context.Context, tx *sql.Tx, ends []SessionEnd) (int64, error) {
	at, by := ends[len(ends)-1].At.UTC(), ends[0].By
	ids := make([]any, len(ends))
	for i, e := range ends {
		ids[i] = e.ID
	}
	in := `id IN (` + placeholders(len(ids)) + `)`
	if _, err := tx.ExecContext(ctx, sessionEnds(in),
		append([]any{at, ActorTypeAgent, CategorySession, OutcomeSuccess}, ids...)...); err != nil {
		return 0, err
	}
	res, err := tx.ExecContext(ctx, `UPDATE sessions SET disconnected_at = ?, ended_by = ? WHERE disconnected_at IS NULL AND `+in, append([]any{at, by}, ids...)...) //nolint:gosec // G202: constant fragments, values bound
	if err != nil {
		return 0, err
	}
	if by == EndedByServer {
		// Agents that are at another server by now have ended theirs themselves.
		if _, err := tx.ExecContext(ctx, `UPDATE sessions SET ended_by = ? WHERE `+in, append([]any{by}, ids...)...); err != nil { //nolint:gosec // G202: constant fragments, values bound
			return 0, err
		}
	}
	return res.RowsAffected()
}

// closeOpen closes the open rows with where, and writes that they ended to the
// activity log, as the server that had them did not come to it.
func (r *SessionRepo) closeOpen(ctx context.Context, where string, args ...any) (n int64, err error) {
	now := time.Now().UTC()
	err = inTx(ctx, r.db, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, sessionEnds(where), append([]any{now, ActorTypeAgent, CategorySession, OutcomeSuccess}, args...)...); err != nil {
			return err
		}
		//nolint:gosec // G202: constant fragments, values bound
		res, err := tx.ExecContext(ctx, `UPDATE sessions SET ended_by = '`+EndedByServer+`', disconnected_at = ? WHERE disconnected_at IS NULL AND `+where,
			append([]any{now}, args...)...)
		if err != nil {
			return err
		}
		n, err = res.RowsAffected()
		return err
	})
	return n, err
}

// sessionEnds is the statement for the ends in the activity log of the open
// sessions with where.
func sessionEnds(where string) string {
	return `
		INSERT INTO activities (at, project_id, actor_type, actor_user, category, action, target_type, target_id, outcome, session_id)
		SELECT ?, s.project_id, ?, h.agent_id, ?, 'session.end', 'agent', h.agent_id, ?, s.id
		  FROM (SELECT id, project_id, host_id FROM sessions WHERE disconnected_at IS NULL AND ` + where + `) s JOIN hosts h ON h.id = s.host_id`
}

// StampOpenAuditRowsClosed closes every open row of sessions when the server
// starts, and returns how many. No link is open then; a server that was killed
// could not close its rows, and they would count as connected for ever. The
// time is that of the start, so it may be late.
func (r *SessionRepo) StampOpenAuditRowsClosed(ctx context.Context) (int64, error) {
	return r.closeOpen(ctx, `1 = 1`)
}

// StampReclaimableAuditRowsClosed is StampOpenAuditRowsClosed for a
// multi-replica deployment: it closes only the rows of this
// replica (replicaID) or of a dead one (no heartbeat after liveSince),
// never a link another live replica still holds.
func (r *SessionRepo) StampReclaimableAuditRowsClosed(ctx context.Context, replicaID string, liveSince time.Time) (int64, error) {
	return r.closeOpen(ctx, reclaimableOwnerClause, replicaID, liveSince.UTC())
}

// StampDeadReplicaRowsClosed closes the open rows of replicas without a
// heartbeat after liveSince.
func (r *SessionRepo) StampDeadReplicaRowsClosed(ctx context.Context, liveSince time.Time) (int64, error) {
	return r.closeOpen(ctx, deadOwnerClause, liveSince.UTC())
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
