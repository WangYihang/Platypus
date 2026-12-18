package storage

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
)

// EnvSnapshot is the latest environment inventory collected for a host.
// Payload is the opaque JSON snapshot produced by the server from the
// sys-env-linux plugin's paginated pages.
type EnvSnapshot struct {
	HostID          string
	ProjectID       string
	CollectedAtUnix int64
	UpdatedAtUnix   int64
	Payload         []byte
}

func (db *DB) EnvSnapshots() *EnvSnapshotRepo {
	return &EnvSnapshotRepo{db: db.DB}
}

type EnvSnapshotRepo struct {
	db *sql.DB
}

// Save replaces the host's environment snapshot. One row per host keeps
// the table bounded across reconnects.
func (r *EnvSnapshotRepo) Save(ctx context.Context, snapshot *EnvSnapshot) error {
	if snapshot == nil {
		return errors.New("host_env_snapshots: Save with nil snapshot")
	}
	if snapshot.HostID == "" || snapshot.ProjectID == "" {
		return errors.New("host_env_snapshots: host_id + project_id required")
	}
	_, err := r.db.ExecContext(ctx, `
		INSERT INTO host_env_snapshots (
			host_id, project_id, collected_at_unix, updated_at_unix, payload
		) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(host_id) DO UPDATE SET
			project_id        = excluded.project_id,
			collected_at_unix = excluded.collected_at_unix,
			updated_at_unix   = excluded.updated_at_unix,
			payload           = excluded.payload`,
		snapshot.HostID, snapshot.ProjectID, snapshot.CollectedAtUnix,
		snapshot.UpdatedAtUnix, string(snapshot.Payload),
	)
	if err != nil {
		return fmt.Errorf("host_env_snapshots: save: %w", err)
	}
	return nil
}

// Get returns the host's latest environment snapshot, or ErrNotFound
// when the host has never been collected.
func (r *EnvSnapshotRepo) Get(ctx context.Context, hostID string) (*EnvSnapshot, error) {
	var (
		s       EnvSnapshot
		payload string
	)
	err := r.db.QueryRowContext(ctx, `
		SELECT host_id, project_id, collected_at_unix, updated_at_unix, payload
		  FROM host_env_snapshots
		 WHERE host_id = ?`, hostID).
		Scan(&s.HostID, &s.ProjectID, &s.CollectedAtUnix, &s.UpdatedAtUnix, &payload)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("host_env_snapshots: get: %w", err)
	}
	s.Payload = []byte(payload)
	return &s, nil
}

// CommandHistoryEntry is one recorded command-history entry for a host.
// OccurredAtUnix is parsed from the history file when the shell stores
// timestamps and is 0 otherwise; FirstSeenAtUnix/LastSeenAtUnix are when
// the server's collection first/last observed the entry.
type CommandHistoryEntry struct {
	ID              string `json:"id"`
	HostID          string `json:"host_id"`
	ProjectID       string `json:"project_id"`
	Username        string `json:"username,omitempty"`
	Shell           string `json:"shell,omitempty"`
	SourcePath      string `json:"source_path"`
	EntryIndex      int64  `json:"entry_index"`
	LineNo          int64  `json:"line_no,omitempty"`
	OccurredAtUnix  int64  `json:"occurred_at_unix,omitempty"`
	Command         string `json:"command"`
	CommandHash     string `json:"-"`
	FirstSeenAtUnix int64  `json:"first_seen_at_unix"`
	LastSeenAtUnix  int64  `json:"last_seen_at_unix"`
}

func (db *DB) CommandHistory() *CommandHistoryRepo {
	return &CommandHistoryRepo{db: db.DB}
}

type CommandHistoryRepo struct {
	db *sql.DB
}

func commandHash(command string) string {
	sum := sha256.Sum256([]byte(command))
	return hex.EncodeToString(sum[:])
}

func historyRowArgs(
	hostID, projectID string, e *CommandHistoryEntry, nowUnix int64,
) ([]any, bool) {
	if e == nil || e.SourcePath == "" || e.Command == "" {
		return nil, false
	}
	hash := e.CommandHash
	if hash == "" {
		hash = commandHash(e.Command)
	}
	id := e.ID
	if id == "" {
		id = uuid.NewString()
	}
	occurred := max(e.OccurredAtUnix, 0)
	return []any{
		id, hostID, projectID, e.Username, e.Shell, e.SourcePath,
		e.EntryIndex, e.LineNo, occurred, e.Command, hash, nowUnix, nowUnix,
	}, true
}

func upsertHistoryRows(
	ctx context.Context, stmt *sql.Stmt, hostID, projectID string,
	entries []*CommandHistoryEntry, nowUnix int64,
) (int, error) {
	written := 0
	for _, e := range entries {
		args, ok := historyRowArgs(hostID, projectID, e, nowUnix)
		if !ok {
			continue
		}
		if _, err := stmt.ExecContext(ctx, args...); err != nil {
			return written, fmt.Errorf("host_command_history: upsert %s#%d: %w",
				e.SourcePath, e.EntryIndex, err)
		}
		written++
	}
	return written, nil
}

// UpsertEntries records a batch of entries atomically. Re-seeing an
// unchanged entry only advances last_seen_at_unix; a new line appended
// to a history file (or a rotated file with a different command at the
// same index) inserts a new row. Returns the number of entries written.
func (r *CommandHistoryRepo) UpsertEntries(
	ctx context.Context, hostID, projectID string, entries []*CommandHistoryEntry, nowUnix int64,
) (int, error) {
	if len(entries) == 0 {
		return 0, nil
	}
	if hostID == "" || projectID == "" {
		return 0, errors.New("host_command_history: host_id + project_id required")
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("host_command_history: begin tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	stmt, err := tx.PrepareContext(ctx, `
		INSERT INTO host_command_history (
			id, host_id, project_id, username, shell, source_path,
			entry_index, line_no, occurred_at_unix, command,
			command_hash, first_seen_at_unix, last_seen_at_unix
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(host_id, source_path, entry_index, command_hash) DO UPDATE SET
			username           = excluded.username,
			shell              = excluded.shell,
			line_no            = excluded.line_no,
			occurred_at_unix   = excluded.occurred_at_unix,
			last_seen_at_unix  = excluded.last_seen_at_unix`)
	if err != nil {
		return 0, fmt.Errorf("host_command_history: prepare: %w", err)
	}
	defer func() { _ = stmt.Close() }()

	written, err := upsertHistoryRows(ctx, stmt, hostID, projectID, entries, nowUnix)
	if err != nil {
		return written, err
	}
	if err := tx.Commit(); err != nil {
		return written, fmt.Errorf("host_command_history: commit: %w", err)
	}
	return written, nil
}

// CommandHistoryFilter narrows a per-host command-history listing. Empty
// User/Shell/Query mean no filter on that axis. Limit defaults to 200
// and is capped at 1000.
type CommandHistoryFilter struct {
	User   string
	Shell  string
	Query  string
	Limit  int
	Offset int
}

func (f CommandHistoryFilter) limit() int {
	switch {
	case f.Limit <= 0:
		return 200
	case f.Limit > 1000:
		return 1000
	}
	return f.Limit
}

// CommandHistoryPage is one page of recorded command history plus the
// total row count matching the filter.
type CommandHistoryPage struct {
	Entries []CommandHistoryEntry `json:"entries"`
	Total   int                   `json:"total"`
	Limit   int                   `json:"limit"`
	Offset  int                   `json:"offset"`
}

func escapeLike(s string) string {
	return strings.NewReplacer("!", "!!", "%", "!%", "_", "!_").Replace(s)
}

func (r *CommandHistoryRepo) List(
	ctx context.Context, hostID string, f CommandHistoryFilter,
) (*CommandHistoryPage, error) {
	where := "host_id = ?"
	args := []any{hostID}
	if f.User != "" {
		where += " AND username = ?"
		args = append(args, f.User)
	}
	if f.Shell != "" {
		where += " AND shell = ?"
		args = append(args, f.Shell)
	}
	if q := strings.TrimSpace(f.Query); q != "" {
		pat := "%" + escapeLike(strings.ToLower(q)) + "%"
		where += ` AND (LOWER(command) LIKE ? ESCAPE '!'
			OR LOWER(source_path) LIKE ? ESCAPE '!'
			OR LOWER(username) LIKE ? ESCAPE '!')`
		args = append(args, pat, pat, pat)
	}

	var total int
	if err := r.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM host_command_history WHERE `+where, args...).Scan(&total); err != nil {
		return nil, fmt.Errorf("host_command_history: count: %w", err)
	}

	limit := f.limit()
	offset := f.Offset
	if offset < 0 {
		offset = 0
	}
	pageArgs := append(append([]any{}, args...), limit, offset)
	rows, err := r.db.QueryContext(ctx, `
		SELECT id, host_id, project_id, username, shell, source_path,
		       entry_index, line_no, occurred_at_unix, command,
		       command_hash, first_seen_at_unix, last_seen_at_unix
		  FROM host_command_history
		 WHERE `+where+`
		 ORDER BY occurred_at_unix DESC, first_seen_at_unix DESC,
		          entry_index DESC, id DESC
		 LIMIT ? OFFSET ?`, pageArgs...)
	if err != nil {
		return nil, fmt.Errorf("host_command_history: list: %w", err)
	}
	defer func() { _ = rows.Close() }()

	out := make([]CommandHistoryEntry, 0, limit)
	for rows.Next() {
		var e CommandHistoryEntry
		if err := rows.Scan(
			&e.ID, &e.HostID, &e.ProjectID, &e.Username, &e.Shell, &e.SourcePath,
			&e.EntryIndex, &e.LineNo, &e.OccurredAtUnix, &e.Command,
			&e.CommandHash, &e.FirstSeenAtUnix, &e.LastSeenAtUnix,
		); err != nil {
			return nil, fmt.Errorf("host_command_history: scan: %w", err)
		}
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("host_command_history: rows: %w", err)
	}
	return &CommandHistoryPage{
		Entries: out,
		Total:   total,
		Limit:   limit,
		Offset:  offset,
	}, nil
}
