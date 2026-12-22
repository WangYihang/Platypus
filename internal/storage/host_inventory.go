package storage

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"
)

// EnvSnapshot is the latest environment inventory collected for a
// host, from the sys-env-* plugins' paginated pages.
type EnvSnapshot = HostSnapshot

func (db *DB) EnvSnapshots() *EnvSnapshotRepo {
	formatReady := db.FormatReady
	return &EnvSnapshotRepo{store: snapshotStore{
		db: db.DB, table: "host_env_snapshots",
		// Compressed payloads came after the table (#484): wait until
		// every server sharing the database reads them.
		gzipReady: func(ctx context.Context) bool { return formatReady(ctx, FormatEnvGzip) },
	}}
}

// EnvSnapshotRepo stores host_env_snapshots rows.
type EnvSnapshotRepo struct {
	store snapshotStore
}

// Save replaces the host's environment snapshot; see snapshotStore.save.
func (r *EnvSnapshotRepo) Save(ctx context.Context, snapshot *EnvSnapshot) error {
	return r.store.save(ctx, snapshot)
}

// Get returns the host's latest environment snapshot, or ErrNotFound
// when the host has never been collected.
func (r *EnvSnapshotRepo) Get(ctx context.Context, hostID string) (*EnvSnapshot, error) {
	return r.store.get(ctx, hostID)
}

// InventoryUsage is what the inventory tables hold, for metrics.
type InventoryUsage struct {
	EnvSnapshots        int64
	EnvStoredBytes      int64 // payload bytes as stored (compressed)
	EnvRawBytes         int64 // payload bytes uncompressed
	HistoryEntries      int64
	HistoryStoredBytes  int64 // command text bytes
	SSHAudits           int64
	SSHAuditBytes       int64 // payload bytes as stored (compressed)
	SSHKeys             int64
	SSHKeyBytes         int64 // comment and option text bytes
	AuthEvents          int64
	AuthEventBytes      int64 // user name and detail text bytes
	AutostartEntries    int64
	AutostartEntryBytes int64 // command and detail text bytes
	Containers          int64
	ContainerBytes      int64 // command and detail text bytes
	ContainerImages     int64
	ContainerImageBytes int64 // tag and detail text bytes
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
	err = db.QueryRowContext(ctx, `
		SELECT a.n, a.b, k.n, k.b FROM
		       (SELECT COUNT(*) AS n, COALESCE(SUM(LENGTH(payload)), 0) AS b FROM host_ssh_audits) a,
		       (SELECT COUNT(*) AS n, COALESCE(SUM(LENGTH(comment) + LENGTH(options)), 0) AS b FROM host_ssh_keys) k`).
		Scan(&u.SSHAudits, &u.SSHAuditBytes, &u.SSHKeys, &u.SSHKeyBytes)
	if err != nil {
		return nil, fmt.Errorf("inventory usage: ssh audit: %w", err)
	}
	err = db.QueryRowContext(ctx, `
		SELECT COUNT(*), COALESCE(SUM(LENGTH(username) + LENGTH(details)), 0) FROM host_auth_events`).
		Scan(&u.AuthEvents, &u.AuthEventBytes)
	if err != nil {
		return nil, fmt.Errorf("inventory usage: auth events: %w", err)
	}
	err = db.QueryRowContext(ctx, `
		SELECT COUNT(*), COALESCE(SUM(LENGTH(commands) + LENGTH(details)), 0) FROM host_autostart_entries`).
		Scan(&u.AutostartEntries, &u.AutostartEntryBytes)
	if err != nil {
		return nil, fmt.Errorf("inventory usage: autostart: %w", err)
	}
	err = db.QueryRowContext(ctx, `
		SELECT c.n, c.b, i.n, i.b FROM
		       (SELECT COUNT(*) AS n, COALESCE(SUM(LENGTH(command) + LENGTH(details)), 0) AS b FROM host_container_items) c,
		       (SELECT COUNT(*) AS n, COALESCE(SUM(LENGTH(tags) + LENGTH(details)), 0) AS b FROM host_container_images) i`).
		Scan(&u.Containers, &u.ContainerBytes, &u.ContainerImages, &u.ContainerImageBytes)
	if err != nil {
		return nil, fmt.Errorf("inventory usage: containers: %w", err)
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
		// In the order of time, so new rows go to the end of the index and
		// not each to a page of its own.
		id = uuid.Must(uuid.NewV7()).String()
	}
	occurred := max(e.OccurredAtUnix, 0)
	return []any{
		id, hostID, projectID, e.Username, e.Shell, e.SourcePath,
		e.EntryIndex, e.LineNo, occurred, e.Command, hash, nowUnix, nowUnix,
	}, true
}

const (
	historyCols = `id, host_id, project_id, username, shell, source_path, entry_index, line_no,
		occurred_at_unix, command, command_hash, first_seen_at_unix, last_seen_at_unix`
	historyConflict = `
		ON CONFLICT(host_id, source_path, entry_index, command_hash) DO UPDATE SET
			username           = excluded.username,
			shell              = excluded.shell,
			line_no            = excluded.line_no,
			occurred_at_unix   = excluded.occurred_at_unix,
			last_seen_at_unix  = excluded.last_seen_at_unix`
)

// touchHistory marks those of rows, all of one host, as seen again that
// are stored as they are, and returns how many. That is most of them, and
// an upsert would write every index of each: it sets occurred_at_unix.
func touchHistory(ctx context.Context, tx execer, hostID string, rows [][]any, nowUnix int64) (int64, error) {
	args := make([]any, 0, 7*len(rows)+2)
	args = append(args, nowUnix)
	for _, r := range rows {
		// source_path, entry_index, command_hash, username, shell, line_no, occurred_at_unix
		args = append(args, r[5], r[6], r[10], r[3], r[4], r[7], r[8])
	}
	res, err := tx.ExecContext(ctx, `UPDATE host_command_history AS h SET last_seen_at_unix = ?
		FROM (VALUES `+valuesList(len(rows), "(?, CAST(? AS BIGINT), ?, ?, ?, CAST(? AS BIGINT), CAST(? AS BIGINT))")+`) AS v
		WHERE h.host_id = ? AND h.source_path = v.column1 AND h.entry_index = v.column2 AND h.command_hash = v.column3
			AND h.username = v.column4 AND h.shell = v.column5 AND h.line_no = v.column6 AND h.occurred_at_unix = v.column7`,
		append(args, hostID)...)
	if err != nil {
		return 0, fmt.Errorf("host_command_history: touch %d rows: %w", len(rows), err)
	}
	return res.RowsAffected()
}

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
	for chunk := range slices.Chunk(rows, historyChunk) {
		seen, err := touchHistory(ctx, tx, hostID, chunk, nowUnix)
		if err != nil {
			return 0, err
		}
		if seen == int64(len(chunk)) {
			continue
		}
		if _, err := insertRows(ctx, tx, "host_command_history", historyCols, historyConflict, chunk); err != nil {
			return 0, err
		}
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

// CommandHistoryUse sums up what one user ran in one shell.
type CommandHistoryUse struct {
	Username string `json:"username"`
	Shell    string `json:"shell"`
	Commands int    `json:"commands"`
	// LastUnix is the time of the newest command that has one, 0 when
	// none does.
	LastUnix int64 `json:"last_unix,omitempty"`
}

// Use counts a host's history by user and shell, the most commands first.
func (r *CommandHistoryRepo) Use(ctx context.Context, hostID string) ([]CommandHistoryUse, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT username, shell, COUNT(*), COALESCE(MAX(occurred_at_unix), 0)
		FROM host_command_history WHERE host_id = ?
		GROUP BY username, shell ORDER BY COUNT(*) DESC, username, shell`, hostID)
	if err != nil {
		return nil, fmt.Errorf("host_command_history: use: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []CommandHistoryUse{}
	for rows.Next() {
		var u CommandHistoryUse
		if err := rows.Scan(&u.Username, &u.Shell, &u.Commands, &u.LastUnix); err != nil {
			return nil, fmt.Errorf("host_command_history: use: %w", err)
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

// page runs one filtered, newest-first page query, plus its count when
// the page does not show the end: a search that finds little has to read
// everything, once is enough.
func (r *CommandHistoryRepo) page(ctx context.Context, where string, args []any, limit, offset int) (*CommandHistoryPage, error) {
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
	total := offset + len(out)
	if len(out) == limit || len(out) == 0 && offset > 0 {
		if err := r.db.QueryRowContext(ctx,
			`SELECT COUNT(*) FROM host_command_history WHERE `+where, args...).Scan(&total); err != nil {
			return nil, fmt.Errorf("host_command_history: count: %w", err)
		}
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
// collection before cutoffUnix; see deleteWhere.
func (r *CommandHistoryRepo) DeleteNotSeenSince(ctx context.Context, cutoffUnix int64, batch int) (int64, error) {
	return deleteWhere(ctx, r.db, "host_command_history", "last_seen_at_unix < ?", []any{cutoffUnix}, batch)
}

// TrimPerHost keeps at most maxPerHost entries per host, deleting the
// ones last seen longest ago first. Returns the rows deleted.
func (r *CommandHistoryRepo) TrimPerHost(ctx context.Context, maxPerHost int) (int64, error) {
	n, _, err := trimPerHost(ctx, r.db, "host_command_history",
		"last_seen_at_unix DESC, occurred_at_unix DESC, first_seen_at_unix DESC, id DESC", maxPerHost)
	return n, err
}
