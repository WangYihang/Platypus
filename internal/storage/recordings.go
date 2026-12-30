package storage

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
)

// Terminal recording status values mirror the CHECK constraint in
// migrations/000021_terminal_recordings.up.sql.
const (
	RecordingStatusRecording = "recording"
	RecordingStatusCompleted = "completed"
	RecordingStatusFailed    = "failed"
)

// What was recorded.
const (
	RecordingOfTerminal = "terminal"
	RecordingOfDesktop  = "desktop"
)

// TerminalRecording is one row in terminal_recordings. The actual
// bytes live on disk; FilePath is relative to the configured
// recordings dir. Of a desktop, Cols and Rows are its size at the start.
type TerminalRecording struct {
	ID           string
	Kind         string // RecordingOf...
	ProjectID    string
	HostID       string
	AgentID      string
	UserID       string
	HostUser     string // as whom the shell ran, "" for the agent's own user
	Cols         int
	Rows         int
	Shell        string
	Title        string
	FilePath     string
	SizeBytes    int64
	DurationMs   int64
	FrameCount   int64
	Status       string
	ErrorMessage string
	StartedAt    time.Time
	EndedAt      *time.Time

	// Summary is the LLM-generated one-line description of the session
	// (see internal/llm). Empty until the summariser runs, and stays
	// empty when the project has not opted in or the call failed —
	// clients MUST tolerate it being absent.
	Summary string
}

// RecordingFilter narrows a List query. Zero-value fields are ignored.
// Cursor is the started_at timestamp of the last item from the
// previous page (RFC3339 nano); rows strictly older than the cursor
// are returned, newest first.
type RecordingFilter struct {
	ProjectID string
	HostID    string
	UserID    string
	AgentID   string
	Status    string
	Kind      string
	// Q is a case-insensitive substring of the title, shell, host or
	// agent id, of the host's hostname or alias, or of the operator's name.
	Q string
	// Sort is "" (newest first), "started_at", "duration" or "size".
	SortOpts
	PageOpts
}

func (db *DB) TerminalRecordings() *RecordingsRepo {
	return &RecordingsRepo{db: db.Pool, replicaID: db.ReplicaID}
}

type RecordingsRepo struct {
	db        *Pool
	replicaID string
}

const recordingColumns = "id, kind, project_id, host_id, agent_id, user_id, host_user, cols, rows, shell, title, file_path, size_bytes, duration_ms, frame_count, status, error_message, started_at, ended_at, summary"

func scanRecording(scanner interface{ Scan(...any) error }) (*TerminalRecording, error) {
	var (
		r       TerminalRecording
		endedAt sql.NullTime
		summary sql.NullString
	)
	if err := scanner.Scan(
		&r.ID, &r.Kind, &r.ProjectID, &r.HostID, &r.AgentID, &r.UserID, &r.HostUser,
		&r.Cols, &r.Rows, &r.Shell, &r.Title, &r.FilePath,
		&r.SizeBytes, &r.DurationMs, &r.FrameCount,
		&r.Status, &r.ErrorMessage, &r.StartedAt, &endedAt, &summary,
	); err != nil {
		return nil, err
	}
	r.Summary = summary.String
	if endedAt.Valid {
		t := endedAt.Time
		r.EndedAt = &t
	}
	return &r, nil
}

// Create inserts a new recording row in `recording` state. The caller
// holds the file handle and updates the row via UpdateProgress / Finish.
func (r *RecordingsRepo) Create(ctx context.Context, rec *TerminalRecording) error {
	_, err := r.db.ExecContext(ctx, `
		INSERT INTO terminal_recordings (
			id, kind, project_id, host_id, agent_id, user_id, host_user,
			cols, rows, shell, title, file_path,
			size_bytes, duration_ms, frame_count, status, error_message,
			started_at, ended_at, replica_id
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, NULL, ?)
	`,
		rec.ID, cmp.Or(rec.Kind, RecordingOfTerminal), rec.ProjectID, rec.HostID, rec.AgentID, rec.UserID, rec.HostUser,
		rec.Cols, rec.Rows, rec.Shell, rec.Title, rec.FilePath,
		rec.SizeBytes, rec.DurationMs, rec.FrameCount, rec.Status, rec.ErrorMessage,
		rec.StartedAt.UTC(), nullIfEmpty(r.replicaID),
	)
	return err
}

// Get returns the row for id, or ErrNotFound when absent.
func (r *RecordingsRepo) Get(ctx context.Context, id string) (*TerminalRecording, error) {
	row := r.db.QueryRowContext(ctx,
		"SELECT "+recordingColumns+" FROM terminal_recordings WHERE id = ?", id)
	rec, err := scanRecording(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return rec, nil
}

// Finish stamps a terminal status (`completed` or `failed`) and the
// final size / duration / frame_count counters. errMsg only set on
// failure.
func (r *RecordingsRepo) Finish(ctx context.Context, id, status string, sizeBytes, durationMs, frameCount int64, errMsg string, at time.Time) error {
	_, err := r.db.ExecContext(ctx, `
		UPDATE terminal_recordings
		   SET status = ?, size_bytes = ?, duration_ms = ?, frame_count = ?,
		       error_message = ?, ended_at = ?
		 WHERE id = ?
	`, status, sizeBytes, durationMs, frameCount, errMsg, at.UTC(), id)
	return err
}

// Measured sets how large and how long the recording is that a crash cut off.
func (r *RecordingsRepo) Measured(ctx context.Context, id string, sizeBytes, durationMs, frameCount int64) error {
	_, err := r.db.ExecContext(ctx, `
		UPDATE terminal_recordings SET size_bytes = ?, duration_ms = ?, frame_count = ? WHERE id = ?
	`, sizeBytes, durationMs, frameCount, id)
	return err
}

// ListUnpacked returns the ids of recordings of terminals that ended before
// ended and whose file is not packed, in the order of the ids, from the one
// behind after on.
func (r *RecordingsRepo) ListUnpacked(ctx context.Context, ended time.Time, after string, limit int) ([]string, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT id FROM terminal_recordings
		 WHERE id > ? AND kind = ? AND status <> ? AND ended_at < ? AND file_path LIKE '%.cast'
		 ORDER BY id LIMIT ?`, after, RecordingOfTerminal, RecordingStatusRecording, ended.UTC(), limit)
	if err != nil {
		return nil, err
	}
	return scanStrings(rows)
}

// Packed sets the packed file of a recording and its size, or returns
// ErrNotFound.
func (r *RecordingsRepo) Packed(ctx context.Context, id, file string, sizeBytes int64) error {
	res, err := r.db.ExecContext(ctx, "UPDATE terminal_recordings SET file_path = ?, size_bytes = ? WHERE id = ?", file, sizeBytes, id)
	if err != nil {
		return err
	}
	return expectOneRow(res)
}

// SetTitle updates the operator-editable label on a row. Idempotent;
// no-op when the row is missing.
func (r *RecordingsRepo) SetTitle(ctx context.Context, id, title string) error {
	res, err := r.db.ExecContext(ctx,
		`UPDATE terminal_recordings SET title = ? WHERE id = ?`, title, id)
	if err != nil {
		return err
	}
	return expectOneRow(res)
}

// SetSummary stores the generated one-line summary for a recording.
// Mirrors SetTitle. Called from the background summariser, so a row
// that has since been deleted is not an error worth surfacing: the
// recording can go away while the LLM call is still in flight.
func (r *RecordingsRepo) SetSummary(ctx context.Context, id, summary string) error {
	_, err := r.db.ExecContext(ctx,
		"UPDATE terminal_recordings SET summary = ? WHERE id = ?", summary, id)
	return err
}

// Delete removes the row. The caller is responsible for unlinking the
// file on disk (the storage layer doesn't know the recordings dir).
func (r *RecordingsRepo) Delete(ctx context.Context, id string) error {
	_, err := r.db.ExecContext(ctx, `DELETE FROM terminal_recordings WHERE id = ?`, id)
	return err
}

// ListFinishedBefore returns up to limit finished (completed or failed)
// recordings that started before cutoff, oldest first: the retention
// sweep's batch. A recording still in progress is never
// returned, however old.
func (r *RecordingsRepo) ListFinishedBefore(ctx context.Context, cutoff time.Time, limit int) ([]*TerminalRecording, error) {
	return r.query(ctx, "SELECT "+recordingColumns+` FROM terminal_recordings
		 WHERE status <> ? AND started_at < ?
		 ORDER BY started_at LIMIT ?`, RecordingStatusRecording, cutoff.UTC(), limit)
}

// CountFinishedBefore counts what ListFinishedBefore returns without a limit.
func (r *RecordingsRepo) CountFinishedBefore(ctx context.Context, cutoff time.Time) (int, error) {
	var n int
	err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM terminal_recordings WHERE status <> ? AND started_at < ?`,
		RecordingStatusRecording, cutoff.UTC()).Scan(&n)
	return n, err
}

// query runs a SELECT of recordingColumns and scans every row.
func (r *RecordingsRepo) query(ctx context.Context, q string, args ...any) ([]*TerminalRecording, error) {
	rows, err := r.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	out := []*TerminalRecording{}
	for rows.Next() {
		rec, err := scanRecording(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, rec)
	}
	return out, rows.Err()
}

// List returns rows about hosts in reach, newest-first, for the given filter. When Limit is 0
// it defaults to 50; pass a negative number to disable.
func (r *RecordingsRepo) List(ctx context.Context, reach HostReach, f RecordingFilter) ([]*TerminalRecording, string, error) {
	by, err := pickOrder(f.SortOpts, newestFirst("started_at", "started_at"), recordingOrders...)
	if err != nil {
		return nil, "", err
	}
	conds, args := buildRecordingWhere(reach, f)
	after, afterArgs, err := by.after(f.Cursor)
	if err != nil {
		return nil, "", err
	}
	if after != "" {
		conds, args = append(conds, after), append(args, afterArgs...)
	}
	q := "SELECT " + recordingColumns + " FROM terminal_recordings"
	if len(conds) > 0 {
		q += " WHERE " + strings.Join(conds, " AND ") //nolint:gosec // G202: literal fragments, values bound via args
	}
	return queryPage(ctx, r.db, q+by.sql(), args, f.Size(),
		func(row rowScanner) (*TerminalRecording, error) { return scanRecording(row) },
		func(rec *TerminalRecording) []string { return by.cursor(recordingKey(by, rec), rec.ID) })
}

var recordingOrders = []listOrder{
	{name: "duration", expr: "duration_ms", parse: anyKey(keyInt)},
	{name: "size", expr: "size_bytes", parse: anyKey(keyInt)},
}

// recordingKey is rec's value of by.expr, for a cursor.
func recordingKey(by listOrder, rec *TerminalRecording) string {
	switch by.name {
	case "duration":
		return intKey(rec.DurationMs)
	case "size":
		return intKey(rec.SizeBytes)
	}
	return timeKey(rec.StartedAt)
}

// Count returns the total number of rows List has for the filter (ignoring
// cursor / limit). Used by the list endpoint to populate the page
// counter.
func (r *RecordingsRepo) Count(ctx context.Context, reach HostReach, f RecordingFilter) (int, error) {
	q := "SELECT COUNT(*) FROM terminal_recordings"
	conds, args := buildRecordingWhere(reach, f)
	if len(conds) > 0 {
		q += " WHERE " + strings.Join(conds, " AND ")
	}
	var n int
	if err := r.db.QueryRowContext(ctx, q, args...).Scan(&n); err != nil {
		return 0, err
	}
	return n, nil
}

// MarkAbandoned marks every recording that is still open as failed, with msg.
// It runs at the start, for those of a server that crashed.
func (r *RecordingsRepo) MarkAbandoned(ctx context.Context, msg string, at time.Time) (int64, error) {
	res, err := r.db.ExecContext(ctx, `
		UPDATE terminal_recordings
		   SET status = 'failed', error_message = ?, ended_at = ?
		 WHERE status = 'recording'
	`, msg, at.UTC())
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// MarkAbandonedReclaimable is MarkAbandoned for a multi-replica
// deployment: only the recordings this replica (replicaID) or a
// dead replica (no heartbeat after liveSince) was writing are closed,
// never one another live replica is still recording.
func (r *RecordingsRepo) MarkAbandonedReclaimable(ctx context.Context, msg string, at time.Time, replicaID string, liveSince time.Time) (int64, error) {
	res, err := r.db.ExecContext(ctx, `
		UPDATE terminal_recordings
		   SET status = 'failed', error_message = ?, ended_at = ?
		 WHERE status = 'recording' AND `+reclaimableOwnerClause,
		msg, at.UTC(), replicaID, liveSince.UTC())
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// MarkDeadReplicasAbandoned closes the recordings of replicas without a
// heartbeat after liveSince: their writer is gone.
func (r *RecordingsRepo) MarkDeadReplicasAbandoned(ctx context.Context, msg string, at, liveSince time.Time) (int64, error) {
	res, err := r.db.ExecContext(ctx, `
		UPDATE terminal_recordings
		   SET status = 'failed', error_message = ?, ended_at = ?
		 WHERE status = 'recording' AND `+deadOwnerClause,
		msg, at.UTC(), liveSince.UTC())
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func buildRecordingWhere(reach HostReach, f RecordingFilter) ([]string, []any) {
	conds, args := reach.among("terminal_recordings", nil, nil)
	if f.ProjectID != "" {
		conds = append(conds, "project_id = ?")
		args = append(args, f.ProjectID)
	}
	if f.HostID != "" {
		conds = append(conds, "host_id = ?")
		args = append(args, f.HostID)
	}
	if f.UserID != "" {
		conds = append(conds, "user_id = ?")
		args = append(args, f.UserID)
	}
	if f.AgentID != "" {
		conds = append(conds, "agent_id = ?")
		args = append(args, f.AgentID)
	}
	if f.Status != "" {
		conds = append(conds, "status = ?")
		args = append(args, f.Status)
	}
	if f.Kind != "" {
		conds = append(conds, "kind = ?")
		args = append(args, f.Kind)
	}
	if q := strings.TrimSpace(f.Q); q != "" {
		conds = append(conds, recordingSearch)
		pat := "%" + escapeLike(strings.ToLower(q)) + "%"
		for range strings.Count(recordingSearch, "?") {
			args = append(args, pat)
		}
	}
	return conds, args
}

// recordingSearch is the predicate of RecordingFilter.Q.
const recordingSearch = `(LOWER(COALESCE(title, '')) LIKE ? ESCAPE '!' OR LOWER(COALESCE(shell, '')) LIKE ? ESCAPE '!'
	OR LOWER(host_id) LIKE ? ESCAPE '!' OR LOWER(COALESCE(agent_id, '')) LIKE ? ESCAPE '!'
	OR host_id IN (SELECT id FROM hosts WHERE LOWER(COALESCE(hostname, '')) LIKE ? ESCAPE '!'
		OR LOWER(COALESCE(primary_alias, '')) LIKE ? ESCAPE '!')
	OR user_id IN (SELECT id FROM users WHERE LOWER(username) LIKE ? ESCAPE '!'))`
