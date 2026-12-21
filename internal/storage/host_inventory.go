package storage

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/google/uuid"
)

// EnvSnapshot is the latest environment inventory collected for a host.
// Payload is the opaque JSON snapshot produced by the server from the
// sys-env-linux plugin's paginated pages; the repo stores it
// compressed and hands it back as plain JSON.
type EnvSnapshot struct {
	HostID          string
	ProjectID       string
	CollectedAtUnix int64
	UpdatedAtUnix   int64
	Payload         []byte
	// ContentHash identifies the snapshot's content without its
	// collection time. When Save finds the stored row has the same
	// hash it only refreshes the timestamps. Empty disables that.
	ContentHash string
	// Unchanged is set by Save when the content matched the stored
	// row and the payload was not rewritten.
	Unchanged bool
}

// Payload encodings of host_env_snapshots.payload.
const (
	envEncodingPlain = ""
	envEncodingGzip  = "gzip+base64"
	// envCompressMin: smaller payloads are stored as they are.
	envCompressMin = 512
)

func (db *DB) EnvSnapshots() *EnvSnapshotRepo {
	return &EnvSnapshotRepo{db: db.DB, formatReady: db.FormatReady}
}

type EnvSnapshotRepo struct {
	db          *sql.DB
	formatReady FormatGate
}

// encodeEnvPayload stores raw compressed when it is large enough and
// compress is set: every server sharing the database reads the
// compressed format (#484). Otherwise it is stored as plain JSON.
func encodeEnvPayload(raw []byte, compress bool) (string, string, error) {
	if !compress || len(raw) < envCompressMin {
		return string(raw), envEncodingPlain, nil
	}
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	if _, err := zw.Write(raw); err != nil {
		return "", "", err
	}
	if err := zw.Close(); err != nil {
		return "", "", err
	}
	return base64.StdEncoding.EncodeToString(buf.Bytes()), envEncodingGzip, nil
}

// decodeEnvPayload reverses encodeEnvPayload. A row whose payload does
// not decode as its encoding says is returned as stored: an older
// server may have rewritten the payload in plain JSON without knowing
// the encoding column.
func decodeEnvPayload(stored, encoding string) []byte {
	if encoding != envEncodingGzip {
		return []byte(stored)
	}
	gz, err := base64.StdEncoding.DecodeString(stored)
	if err != nil {
		return []byte(stored)
	}
	zr, err := gzip.NewReader(bytes.NewReader(gz))
	if err != nil {
		return []byte(stored)
	}
	defer func() { _ = zr.Close() }()
	raw, err := io.ReadAll(zr)
	if err != nil {
		return []byte(stored)
	}
	return raw
}

// Save replaces the host's environment snapshot. One row per host keeps
// the table bounded across reconnects. A snapshot whose ContentHash
// matches the stored row only refreshes the row's timestamps.
func (r *EnvSnapshotRepo) Save(ctx context.Context, snapshot *EnvSnapshot) error {
	if snapshot == nil {
		return errors.New("host_env_snapshots: Save with nil snapshot")
	}
	if snapshot.HostID == "" || snapshot.ProjectID == "" {
		return errors.New("host_env_snapshots: host_id + project_id required")
	}
	snapshot.Unchanged = false
	if snapshot.ContentHash != "" {
		res, err := r.db.ExecContext(ctx, `
			UPDATE host_env_snapshots
			   SET collected_at_unix = ?, updated_at_unix = ?
			 WHERE host_id = ? AND project_id = ? AND content_hash = ?`,
			snapshot.CollectedAtUnix, snapshot.UpdatedAtUnix,
			snapshot.HostID, snapshot.ProjectID, snapshot.ContentHash)
		if err != nil {
			return fmt.Errorf("host_env_snapshots: touch: %w", err)
		}
		if n, _ := res.RowsAffected(); n == 1 {
			snapshot.Unchanged = true
			return nil
		}
	}
	compress := len(snapshot.Payload) >= envCompressMin && r.formatReady(ctx, FormatEnvGzip)
	payload, encoding, err := encodeEnvPayload(snapshot.Payload, compress)
	if err != nil {
		return fmt.Errorf("host_env_snapshots: compress: %w", err)
	}
	_, err = r.db.ExecContext(ctx, `
		INSERT INTO host_env_snapshots (
			host_id, project_id, collected_at_unix, updated_at_unix, payload,
			payload_encoding, content_hash, raw_bytes
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(host_id) DO UPDATE SET
			project_id        = excluded.project_id,
			collected_at_unix = excluded.collected_at_unix,
			updated_at_unix   = excluded.updated_at_unix,
			payload           = excluded.payload,
			payload_encoding  = excluded.payload_encoding,
			content_hash      = excluded.content_hash,
			raw_bytes         = excluded.raw_bytes`,
		snapshot.HostID, snapshot.ProjectID, snapshot.CollectedAtUnix,
		snapshot.UpdatedAtUnix, payload, encoding, snapshot.ContentHash, len(snapshot.Payload),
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
		s                 EnvSnapshot
		payload, encoding string
	)
	err := r.db.QueryRowContext(ctx, `
		SELECT host_id, project_id, collected_at_unix, updated_at_unix, payload,
		       payload_encoding, content_hash
		  FROM host_env_snapshots
		 WHERE host_id = ?`, hostID).
		Scan(&s.HostID, &s.ProjectID, &s.CollectedAtUnix, &s.UpdatedAtUnix, &payload,
			&encoding, &s.ContentHash)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("host_env_snapshots: get: %w", err)
	}
	s.Payload = decodeEnvPayload(payload, encoding)
	return &s, nil
}

// InventoryUsage is what the inventory tables hold, for metrics.
type InventoryUsage struct {
	EnvSnapshots       int64
	EnvStoredBytes     int64 // payload bytes as stored (compressed)
	EnvRawBytes        int64 // payload bytes uncompressed
	HistoryEntries     int64
	HistoryStoredBytes int64 // command text bytes
}

// InventoryUsage sums the inventory tables. It scans them, so callers
// run it from a background loop, not per request.
func (db *DB) InventoryUsage(ctx context.Context) (*InventoryUsage, error) {
	var u InventoryUsage
	err := db.QueryRowContext(ctx, `
		SELECT COUNT(*), COALESCE(SUM(LENGTH(payload)), 0),
		       COALESCE(SUM(CASE WHEN raw_bytes > 0 THEN raw_bytes ELSE LENGTH(payload) END), 0)
		  FROM host_env_snapshots`).Scan(&u.EnvSnapshots, &u.EnvStoredBytes, &u.EnvRawBytes)
	if err != nil {
		return nil, fmt.Errorf("inventory usage: env: %w", err)
	}
	err = db.QueryRowContext(ctx, `
		SELECT COUNT(*), COALESCE(SUM(LENGTH(command)), 0) FROM host_command_history`).
		Scan(&u.HistoryEntries, &u.HistoryStoredBytes)
	if err != nil {
		return nil, fmt.Errorf("inventory usage: history: %w", err)
	}
	return &u, nil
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

// historyChunk is the number of rows one INSERT writes: 13 bound
// parameters a row stays far under SQLite's and PostgreSQL's limits.
// One statement per row cost a round trip per row on PostgreSQL, about
// 175 ms for the collector's page of 500 entries, all of it under the
// database-wide write lock (#480).
const historyChunk = 100

const (
	historyInsert = `INSERT INTO host_command_history (
			id, host_id, project_id, username, shell, source_path,
			entry_index, line_no, occurred_at_unix, command,
			command_hash, first_seen_at_unix, last_seen_at_unix
		) VALUES `
	historyRowValues = `(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`
	historyConflict  = `
		ON CONFLICT(host_id, source_path, entry_index, command_hash) DO UPDATE SET
			username           = excluded.username,
			shell              = excluded.shell,
			line_no            = excluded.line_no,
			occurred_at_unix   = excluded.occurred_at_unix,
			last_seen_at_unix  = excluded.last_seen_at_unix`
)

// historyRows returns the rows to write for entries and the number of
// valid entries. An entry whose key comes twice in the batch is one
// row, with the first one's id and the last one's values, as one
// upsert per entry left it: PostgreSQL refuses an INSERT that updates
// the same row twice.
func historyRows(hostID, projectID string, entries []*CommandHistoryEntry, nowUnix int64) ([][]any, int) {
	rows := make([][]any, 0, len(entries))
	byKey := make(map[[3]any]int, len(entries))
	valid := 0
	for _, e := range entries {
		args, ok := historyRowArgs(hostID, projectID, e, nowUnix)
		if !ok {
			continue
		}
		valid++
		key := [3]any{args[5], args[6], args[10]} // source_path, entry_index, command_hash
		if i, dup := byKey[key]; dup {
			args[0] = rows[i][0]
			rows[i] = args
			continue
		}
		byKey[key] = len(rows)
		rows = append(rows, args)
	}
	return rows, valid
}

// upsertHistoryRows writes rows historyChunk at a time.
func upsertHistoryRows(ctx context.Context, tx *sql.Tx, rows [][]any) error {
	for len(rows) > 0 {
		chunk := rows[:min(historyChunk, len(rows))]
		rows = rows[len(chunk):]
		args := make([]any, 0, len(chunk)*len(chunk[0]))
		for _, r := range chunk {
			args = append(args, r...)
		}
		//nolint:gosec // G202: literal fragments, values bound via args
		q := historyInsert + strings.Repeat(historyRowValues+", ", len(chunk)-1) + historyRowValues + historyConflict
		if _, err := tx.ExecContext(ctx, q, args...); err != nil {
			return fmt.Errorf("host_command_history: upsert %d entries: %w", len(chunk), err)
		}
	}
	return nil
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
	rows, written := historyRows(hostID, projectID, entries, nowUnix)
	if len(rows) == 0 {
		return 0, nil
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("host_command_history: begin tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := upsertHistoryRows(ctx, tx, rows); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("host_command_history: commit: %w", err)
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

	return r.page(ctx, where, args, f.limit(), f.Offset)
}

// page runs one filtered, newest-first page query plus its count.
func (r *CommandHistoryRepo) page(ctx context.Context, where string, args []any, limit, offset int) (*CommandHistoryPage, error) {
	var total int
	if err := r.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM host_command_history WHERE `+where, args...).Scan(&total); err != nil {
		return nil, fmt.Errorf("host_command_history: count: %w", err)
	}
	offset = max(offset, 0)
	pageArgs := append(append([]any{}, args...), limit, offset)
	// where is built by List and CommandHistorySearch.where from literal
	// fragments; every value is bound through args.
	//nolint:gosec // G202: literal fragments, values bound via args
	q := `SELECT id, host_id, project_id, username, shell, source_path,
		       entry_index, line_no, occurred_at_unix, command,
		       command_hash, first_seen_at_unix, last_seen_at_unix
		  FROM host_command_history
		 WHERE ` + where + `
		 ORDER BY occurred_at_unix DESC, first_seen_at_unix DESC,
		          entry_index DESC, id DESC
		 LIMIT ? OFFSET ?`
	rows, err := r.db.QueryContext(ctx, q, pageArgs...)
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

// CommandHistorySearch filters command history across a project's
// hosts (#464). Empty fields do not filter. Since/Until bound the
// entry's time: when the shell recorded it, else when it was first
// collected. Limit defaults to 200 and is capped at MaxSearchLimit.
type CommandHistorySearch struct {
	ProjectID string
	HostIDs   []string
	User      string
	Shell     string
	// Query matches a substring of the command, case-insensitively.
	Query     string
	SinceUnix int64
	UntilUnix int64
	Limit     int
	Offset    int
}

// MaxSearchLimit caps one fleet search or export page.
const MaxSearchLimit = 10000

const historyTimeExpr = "(CASE WHEN occurred_at_unix > 0 THEN occurred_at_unix ELSE first_seen_at_unix END)"

func (f CommandHistorySearch) where() (string, []any) {
	where := "project_id = ?"
	args := []any{f.ProjectID}
	if len(f.HostIDs) > 0 {
		where += " AND host_id IN (?" + strings.Repeat(", ?", len(f.HostIDs)-1) + ")"
		for _, h := range f.HostIDs {
			args = append(args, h)
		}
	}
	for _, eq := range [...]struct{ col, v string }{{"username", f.User}, {"shell", f.Shell}} {
		if eq.v != "" {
			where += " AND " + eq.col + " = ?"
			args = append(args, eq.v)
		}
	}
	if q := strings.TrimSpace(f.Query); q != "" {
		where += ` AND LOWER(command) LIKE ? ESCAPE '!'`
		args = append(args, "%"+escapeLike(strings.ToLower(q))+"%")
	}
	if f.SinceUnix > 0 {
		where += " AND " + historyTimeExpr + " >= ?"
		args = append(args, f.SinceUnix)
	}
	if f.UntilUnix > 0 {
		where += " AND " + historyTimeExpr + " <= ?"
		args = append(args, f.UntilUnix)
	}
	return where, args
}

// Search returns one page of the project's command history matching f,
// newest first.
func (r *CommandHistoryRepo) Search(ctx context.Context, f CommandHistorySearch) (*CommandHistoryPage, error) {
	if f.ProjectID == "" {
		return nil, errors.New("host_command_history: search needs a project")
	}
	limit := f.Limit
	if limit <= 0 {
		limit = 200
	}
	where, args := f.where()
	return r.page(ctx, where, args, min(limit, MaxSearchLimit), f.Offset)
}

// DeleteNotSeenSince deletes history entries last seen by a
// collection before cutoffUnix, in batches so a large purge never
// holds the write lock for long. Returns the rows deleted. Safe to
// run from several replicas at once: each batch deletes what is still
// there.
func (r *CommandHistoryRepo) DeleteNotSeenSince(ctx context.Context, cutoffUnix int64, batch int) (int64, error) {
	if batch <= 0 {
		batch = 5000
	}
	var total int64
	for {
		res, err := r.db.ExecContext(ctx, `
			DELETE FROM host_command_history WHERE id IN (
				SELECT id FROM host_command_history
				 WHERE last_seen_at_unix < ?
				 LIMIT ?)`, cutoffUnix, batch)
		if err != nil {
			return total, fmt.Errorf("host_command_history: delete not seen since: %w", err)
		}
		n, _ := res.RowsAffected()
		total += n
		if n < int64(batch) {
			return total, nil
		}
	}
}

// TrimPerHost keeps at most maxPerHost entries per host, deleting the
// ones last seen longest ago first. Returns the rows deleted.
func (r *CommandHistoryRepo) TrimPerHost(ctx context.Context, maxPerHost int) (int64, error) {
	if maxPerHost <= 0 {
		return 0, nil
	}
	over, err := r.hostsOver(ctx, maxPerHost)
	if err != nil {
		return 0, err
	}
	var total int64
	for host, n := range over {
		// Delete what ranks past the newest maxPerHost rows rather
		// than n-maxPerHost oldest: a concurrent trim or delete then
		// never takes the host below the cap.
		res, err := r.db.ExecContext(ctx, `
			DELETE FROM host_command_history WHERE id IN (
				SELECT id FROM host_command_history
				 WHERE host_id = ?
				 ORDER BY last_seen_at_unix DESC, occurred_at_unix DESC, first_seen_at_unix DESC, id DESC
				 LIMIT ? OFFSET ?)`, host, n, maxPerHost)
		if err != nil {
			return total, fmt.Errorf("host_command_history: trim %s: %w", host, err)
		}
		d, _ := res.RowsAffected()
		total += d
	}
	return total, nil
}

// hostsOver returns the hosts holding more than limit entries, with
// their counts.
func (r *CommandHistoryRepo) hostsOver(ctx context.Context, limit int) (map[string]int, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT host_id, COUNT(*) FROM host_command_history
		 GROUP BY host_id HAVING COUNT(*) > ?`, limit)
	if err != nil {
		return nil, fmt.Errorf("host_command_history: count per host: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]int{}
	for rows.Next() {
		var (
			host string
			n    int
		)
		if err := rows.Scan(&host, &n); err != nil {
			return nil, fmt.Errorf("host_command_history: scan count: %w", err)
		}
		out[host] = n
	}
	return out, rows.Err()
}
