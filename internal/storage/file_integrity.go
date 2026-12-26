package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
)

// What came of a version of a watched file, in FileVersion.Review.
const (
	// FileBaseline: it was there when the file was first looked at.
	FileBaseline = "baseline"
	// FileOpen: nobody has looked at the change yet.
	FileOpen     = "open"
	FileAccepted = "accepted"
	// FileUndone: the file is again as it was accepted.
	FileUndone = "undone"
	// FilePackage: it is what a package delivers.
	FilePackage = "package"
	// FileSuperseded: it changed again before anybody looked.
	FileSuperseded = "superseded"
	// FileUnwatched: the file is no longer watched.
	FileUnwatched = "unwatched"
)

// FileReviews are the values of FileVersion.Review.
var FileReviews = []string{FileOpen, FileAccepted, FilePackage, FileUndone, FileSuperseded, FileUnwatched, FileBaseline}

// Types of a watched file, in FileState.Type.
const (
	FileTypeFile    = "file"
	FileTypeDir     = "dir"
	FileTypeLink    = "link"
	FileTypeOther   = "other"
	FileTypeMissing = "missing"
)

// FileState is what a scan saw of a file. What follows Target is of the file
// that a link leads to.
type FileState struct {
	Type   string `json:"type"`
	Target string `json:"target,omitempty"`
	// SHA256 is empty when it is not known, and for a private file.
	SHA256 string  `json:"sha256,omitempty"`
	Size   int64   `json:"size,omitempty"`
	Mode   uint32  `json:"mode,omitempty"`
	UID    *uint32 `json:"uid,omitempty"`
	GID    *uint32 `json:"gid,omitempty"`
	// ModifiedAt is what the host says. It can be set to anything.
	ModifiedAt int64 `json:"mtime_unix,omitempty"`
	// Private is why the content stays on the host.
	Private string `json:"private,omitempty"`
	// OwnerOnly: only owner and mode are looked at.
	OwnerOnly bool `json:"owner_only,omitempty"`
}

// FileVersion is a state of a watched file, with the change that led to it.
// Times are Unix seconds.
type FileVersion struct {
	ID        string
	HostID    string
	ProjectID string
	Path      string
	Severity  string
	// The change came between the scan at AfterAt and the one at SeenAt.
	SeenAt, AfterAt int64
	// Change is added, removed or changed, empty for the baseline.
	Change string
	State  FileState
	// StateHash is the same for equal states of the server's hosts. It is
	// made with a key, so it gives nothing away.
	StateHash string
	// ContentHash says where the content is, empty when it is not kept.
	ContentHash string
	// BaseID is the version that was accepted then.
	BaseID     string
	Review     string
	ReviewedAt int64
	ReviewedBy string
	Note       string
	// Package delivers the file as it is.
	Package string
}

const fileVersionCols = `id, host_id, project_id, path, severity, seen_at_unix, after_at_unix, change, state, state_hash, content_hash,
	base_id, review, reviewed_at_unix, reviewed_by, note, package`

// prefixed puts prefix before each of cols.
func prefixed(prefix, cols string) string {
	names := strings.Split(cols, ",")
	for i, name := range names {
		names[i] = prefix + strings.TrimSpace(name)
	}
	return strings.Join(names, ", ")
}

func (v *FileVersion) row() ([]any, error) {
	state, err := json.Marshal(v.State)
	return []any{
		v.ID, v.HostID, v.ProjectID, v.Path, v.Severity, v.SeenAt, v.AfterAt, v.Change, string(state), v.StateHash, v.ContentHash,
		v.BaseID, v.Review, v.ReviewedAt, v.ReviewedBy, v.Note, v.Package,
	}, err
}

func scanFileVersion(s rowScanner) (*FileVersion, error) { return scanFileVersionWith(s) }

func scanFileVersionWith(s rowScanner, extra ...any) (*FileVersion, error) {
	v, state := &FileVersion{}, ""
	err := s.Scan(append([]any{
		&v.ID, &v.HostID, &v.ProjectID, &v.Path, &v.Severity, &v.SeenAt, &v.AfterAt, &v.Change, &state, &v.StateHash, &v.ContentHash,
		&v.BaseID, &v.Review, &v.ReviewedAt, &v.ReviewedBy, &v.Note, &v.Package,
	}, extra...)...)
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal([]byte(state), &v.State); err != nil {
		return nil, fmt.Errorf("state of version %s: %w", v.ID, err)
	}
	return v, nil
}

// WatchedFile is a file as it is now.
type WatchedFile struct {
	// FileVersion is the last one.
	FileVersion
	// AcceptedID is the version that was accepted, or the first; empty for a
	// file that was not there. AcceptedHash is its StateHash.
	AcceptedID, AcceptedHash string
}

// FileScan is what a scan changes. The scan must have been made of what Scan
// passed to it.
type FileScan struct {
	Head *HostSnapshot
	// Versions are new. They become the current ones, those that are not open
	// also the accepted ones.
	Versions []*FileVersion
	// Close gives the versions before them another Review.
	Close map[string]string
	// Update are versions with another severity now, whose state is described
	// better, or whose content could be read at last.
	Update []*FileVersion
	// Forget are the paths that are no longer watched.
	Forget []string
	// Contents are contents that may be new, by the hex of their SHA-256.
	Contents map[string][]byte
	// DropContent are versions whose content is no longer kept.
	DropContent []string
}

// FileIntegrityRepo stores the watched files of hosts.
type FileIntegrityRepo struct{ db *Pool }

func (db *DB) FileIntegrity() *FileIntegrityRepo { return &FileIntegrityRepo{db: db.Pool} }

// queryer is a database or a transaction.
type queryer interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func selectAll[T any](ctx context.Context, db queryer, scan func(rowScanner) (T, error), q string, args ...any) ([]T, error) {
	rows, err := db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []T
	for rows.Next() {
		v, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// watchedFrom has the current version of a file as v.
const watchedFrom = ` FROM host_files f JOIN host_file_versions v ON v.id = f.current_id`

var watchedCols = `SELECT ` + prefixed("v.", fileVersionCols) + `, f.accepted_id,
	COALESCE((SELECT a.state_hash FROM host_file_versions a WHERE a.id = f.accepted_id), '')`

func scanWatchedFile(s rowScanner) (*WatchedFile, error) {
	w := &WatchedFile{}
	v, err := scanFileVersionWith(s, &w.AcceptedID, &w.AcceptedHash)
	if err != nil {
		return nil, err
	}
	w.FileVersion = *v
	return w, nil
}

// Files returns the host's files.
func (r *FileIntegrityRepo) Files(ctx context.Context, hostID string) ([]*WatchedFile, error) {
	return hostFiles(ctx, r.db, hostID)
}

func hostFiles(ctx context.Context, db queryer, hostID string) ([]*WatchedFile, error) {
	files, err := selectAll(ctx, db, scanWatchedFile, watchedCols+watchedFrom+` WHERE f.host_id = ?`, hostID)
	if err != nil {
		return nil, fmt.Errorf("host_files: %w", err)
	}
	return files, nil
}

// Scan stores what build makes of the host's files and the last head, nil
// before the first. No other scan or review comes in between: BEGIN takes the
// write lock on both databases (pgdriver.go).
func (r *FileIntegrityRepo) Scan(
	ctx context.Context, hostID string, build func(tx *FileScanTx, head *HostSnapshot, files []*WatchedFile) (*FileScan, error),
) error {
	return inTx(ctx, r.db, func(tx *sql.Tx) error {
		store := auditStore(InventoryKindFileIntegrity)
		store.db = tx
		head, err := store.get(ctx, hostID)
		if err != nil && !errors.Is(err, ErrNotFound) {
			return err
		}
		files, err := hostFiles(ctx, tx, hostID)
		if err != nil {
			return err
		}
		scan, err := build(&FileScanTx{tx}, head, files)
		if err != nil {
			return err
		}
		if err := store.save(ctx, scan.Head); err != nil {
			return err
		}
		if err := saveContents(ctx, tx, scan); err != nil {
			return err
		}
		return saveFileScan(ctx, tx, hostID, scan)
	})
}

// FileScanTx reads within a Scan. What a Scan calls must read through it: with
// the write lock held, a second connection may never come.
type FileScanTx struct{ tx *sql.Tx }

// Recent returns the versions of a file that were seen at since or later,
// the first first.
func (t *FileScanTx) Recent(ctx context.Context, hostID, path string, since int64) ([]*FileVersion, error) {
	return selectAll(ctx, t.tx, scanFileVersion, `SELECT `+fileVersionCols+` FROM host_file_versions
		WHERE host_id = ? AND path = ? AND seen_at_unix >= ? ORDER BY id`, hostID, path, since)
}

func saveFileScan(ctx context.Context, tx *sql.Tx, hostID string, scan *FileScan) error {
	var todo []statement
	for id, review := range scan.Close {
		todo = append(todo, statement{`UPDATE host_file_versions SET review = ? WHERE id = ?`, []any{review, id}})
	}
	if err := execAll(ctx, tx, todo); err != nil {
		return err
	}
	if err := addFileVersions(ctx, tx, hostID, scan.Versions); err != nil {
		return err
	}
	todo = nil
	for _, v := range scan.Update {
		state, err := json.Marshal(v.State)
		if err != nil {
			return err
		}
		todo = append(todo, statement{
			`UPDATE host_file_versions SET severity = ?, state = ?, state_hash = ?, content_hash = ? WHERE id = ?`,
			[]any{v.Severity, string(state), v.StateHash, v.ContentHash, v.ID},
		})
	}
	for _, path := range scan.Forget {
		todo = append(todo, statement{`DELETE FROM host_files WHERE host_id = ? AND path = ?`, []any{hostID, path}})
	}
	for _, id := range scan.DropContent {
		todo = append(todo, statement{`UPDATE host_file_versions SET content_hash = '' WHERE id = ?`, []any{id}})
	}
	return execAll(ctx, tx, todo)
}

type statement struct {
	query string
	args  []any
}

func execAll(ctx context.Context, tx *sql.Tx, todo []statement) error {
	for _, st := range todo {
		if _, err := tx.ExecContext(ctx, st.query, st.args...); err != nil {
			return fmt.Errorf("file integrity: %w", err)
		}
	}
	return nil
}

// addFileVersions stores versions and makes each the current one of its file,
// and the accepted one unless it is an open change.
func addFileVersions(ctx context.Context, tx *sql.Tx, hostID string, versions []*FileVersion) error {
	var rows, files [][]any
	for _, v := range versions {
		id, err := uuid.NewV7()
		if err != nil {
			return err
		}
		v.ID = id.String()
		row, err := v.row()
		if err != nil {
			return err
		}
		rows = append(rows, row)
		accepted := v.ID
		if v.Review == FileOpen {
			accepted = v.BaseID
		}
		files = append(files, []any{hostID, v.Path, v.ID, accepted})
	}
	if _, err := insertRows(ctx, tx, "host_file_versions", fileVersionCols, "", rows); err != nil {
		return err
	}
	const upsert = `ON CONFLICT(host_id, path) DO UPDATE SET current_id = excluded.current_id, accepted_id = excluded.accepted_id`
	_, err := insertRows(ctx, tx, "host_files", "host_id, path, current_id, accepted_id", upsert, files)
	return err
}

// ---------- contents ----------

// saveContents stores the contents that the versions refer to and the project
// does not have. It is part of the scan: a content is never there without a
// version, so that no clean-up deletes it before.
func saveContents(ctx context.Context, tx *sql.Tx, scan *FileScan) error {
	var rows [][]any
	for _, v := range slices.Concat(scan.Versions, scan.Update) {
		content, ok := scan.Contents[v.ContentHash]
		if !ok {
			continue
		}
		// Always: a column of text takes neither zeros nor broken UTF-8.
		body, encoding, err := gzipPayload(content)
		if err != nil {
			return err
		}
		rows = append(rows, []any{scan.Head.ProjectID, v.ContentHash, len(content), encoding, body})
	}
	_, err := insertRows(ctx, tx, "file_contents", "project_id, hash, size, encoding, body", "ON CONFLICT DO NOTHING", rows)
	return err
}

// Content returns the project's content with this hash, or ErrNotFound.
func (r *FileIntegrityRepo) Content(ctx context.Context, projectID, hash string) ([]byte, error) {
	return fileContent(ctx, r.db, projectID, hash)
}

// Content returns the project's content with this hash, or ErrNotFound.
func (t *FileScanTx) Content(ctx context.Context, projectID, hash string) ([]byte, error) {
	return fileContent(ctx, t.tx, projectID, hash)
}

func fileContent(ctx context.Context, q queryer, projectID, hash string) ([]byte, error) {
	var encoding, body string
	err := q.QueryRowContext(ctx, `SELECT encoding, body FROM file_contents WHERE project_id = ? AND hash = ?`, projectID, hash).Scan(&encoding, &body)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("file_contents: get: %w", err)
	}
	return decodeSnapshotPayload(body, encoding), nil
}

// KnownContents returns those of hashes whose content the project has. They
// may be deleted before a scan refers to them, so the scan asks again.
func (r *FileIntegrityRepo) KnownContents(ctx context.Context, projectID string, hashes []string) (map[string]bool, error) {
	return knownContents(ctx, r.db, projectID, hashes)
}

// KnownContents returns those of hashes whose content the project has.
func (t *FileScanTx) KnownContents(ctx context.Context, projectID string, hashes []string) (map[string]bool, error) {
	return knownContents(ctx, t.tx, projectID, hashes)
}

func knownContents(ctx context.Context, q queryer, projectID string, hashes []string) (map[string]bool, error) {
	out := map[string]bool{}
	for chunk := range slices.Chunk(hashes, batchOfIDs) {
		in, args := inList(chunk)
		found, err := selectAll(ctx, q, scanString, `SELECT hash FROM file_contents WHERE project_id = ? AND hash IN (`+in+`)`, append([]any{projectID}, args...)...)
		if err != nil {
			return nil, fmt.Errorf("file_contents: known: %w", err)
		}
		for _, hash := range found {
			out[hash] = true
		}
	}
	return out, nil
}

// Contents returns the project's contents with these hashes that it has, for a
// scan to read before it begins: no other write can go on during one.
func (r *FileIntegrityRepo) Contents(ctx context.Context, projectID string, hashes []string) (map[string][]byte, error) {
	out := map[string][]byte{}
	for chunk := range slices.Chunk(hashes, batchOfIDs) {
		in, args := inList(chunk)
		_, err := selectAll(ctx, r.db, func(s rowScanner) (struct{}, error) {
			var hash, encoding, body string
			err := s.Scan(&hash, &encoding, &body)
			if err == nil {
				out[hash] = decodeSnapshotPayload(body, encoding)
			}
			return struct{}{}, err
		}, `SELECT hash, encoding, body FROM file_contents WHERE project_id = ? AND hash IN (`+in+`)`, append([]any{projectID}, args...)...)
		if err != nil {
			return nil, fmt.Errorf("file_contents: read: %w", err)
		}
	}
	return out, nil
}

const batchOfIDs = 500

func scanString(s rowScanner) (string, error) {
	var v string
	return v, s.Scan(&v)
}

// ---------- lists ----------

// Head returns the host's last scan, or ErrNotFound.
func (r *FileIntegrityRepo) Head(ctx context.Context, hostID string) (*HostSnapshot, error) {
	store := auditStore(InventoryKindFileIntegrity)
	store.db = r.db
	return store.get(ctx, hostID)
}

// FileCounts are numbers of a host's files.
type FileCounts struct {
	Files int
	// NotReviewed is how many are as they were first seen.
	NotReviewed int
	// Open is how many have an open change, by severity.
	Open map[string]int
}

// Counts counts the host's files.
func (r *FileIntegrityRepo) Counts(ctx context.Context, hostID string) (*FileCounts, error) {
	out := &FileCounts{Open: map[string]int{}}
	rows, err := r.db.QueryContext(ctx, `SELECT v.review, v.severity, COUNT(*)`+watchedFrom+` WHERE f.host_id = ? AND NOT (v.review = 'baseline' AND v.package <> '')
		GROUP BY v.review, v.severity`, hostID)
	if err != nil {
		return nil, fmt.Errorf("host_files: count: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var review, severity string
		var n int
		if err := rows.Scan(&review, &severity, &n); err != nil {
			return nil, err
		}
		switch review {
		case FileOpen:
			out.Open[severity] += n
		case FileBaseline:
			out.NotReviewed += n
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM host_files WHERE host_id = ?`, hostID).Scan(&out.Files)
}

// ListFiles pages the host's files by path. query is a substring of it.
func (r *FileIntegrityRepo) ListFiles(ctx context.Context, hostID, query string, page PageOpts) ([]*WatchedFile, string, error) {
	where, args := anyLike(`f.host_id = ?`, []any{hostID}, query, []string{"f.path"})
	if page.Cursor != "" {
		key, err := decodeCursor(page.Cursor, 1)
		if err != nil {
			return nil, "", err
		}
		where, args = where+` AND f.path > ?`, append(args, key[0])
	}
	files, next, err := queryPage(ctx, r.db, watchedCols+watchedFrom+` WHERE `+where+` ORDER BY f.path`, args, page.Size(), scanWatchedFile,
		func(w *WatchedFile) []string { return []string{w.Path} })
	if err != nil {
		return nil, "", fmt.Errorf("host_files: list: %w", err)
	}
	return files, next, nil
}

// FileChangeFilter selects versions of a host's files. Empty fields match all.
type FileChangeFilter struct {
	HostID  string
	Path    string
	Reviews []string
	// Baseline: also the versions that are no change.
	Baseline bool
	Query    string
	PageOpts
}

// ListVersions pages versions, the last first.
func (r *FileIntegrityRepo) ListVersions(ctx context.Context, f FileChangeFilter) ([]*FileVersion, string, error) {
	where, args := equal(`host_id = ?`, []any{f.HostID}, "path", f.Path)
	if len(f.Reviews) > 0 {
		in, vals := inList(f.Reviews)
		where, args = where+` AND review IN (`+in+`)`, append(args, vals...)
	} else if !f.Baseline {
		where += ` AND change <> ''`
	}
	where, args = anyLike(where, args, f.Query, []string{"path"})
	if f.Cursor != "" {
		key, err := decodeCursor(f.Cursor, 1)
		if err != nil {
			return nil, "", err
		}
		where, args = where+` AND id < ?`, append(args, key[0])
	}
	list, next, err := queryPage(ctx, r.db, `SELECT `+fileVersionCols+` FROM host_file_versions WHERE `+where+` ORDER BY id DESC`, args, f.Size(), scanFileVersion,
		func(v *FileVersion) []string { return []string{v.ID} })
	if err != nil {
		return nil, "", fmt.Errorf("host_file_versions: list: %w", err)
	}
	return list, next, nil
}

// Open returns the host's open changes, the worst first.
func (r *FileIntegrityRepo) Open(ctx context.Context, hostID string) ([]*FileVersion, error) {
	list, err := selectAll(ctx, r.db, scanFileVersion, `SELECT `+fileVersionCols+` FROM host_file_versions
		WHERE review = 'open' AND host_id = ? ORDER BY path`, hostID)
	if err != nil {
		return nil, fmt.Errorf("host_file_versions: open: %w", err)
	}
	slices.SortStableFunc(list, func(a, b *FileVersion) int { return CompareSeverity(b.Severity, a.Severity) })
	return list, nil
}

// Version returns a version of the host, or ErrNotFound.
func (r *FileIntegrityRepo) Version(ctx context.Context, hostID, id string) (*FileVersion, error) {
	return r.one(ctx, `host_id = ? AND id = ?`, hostID, id)
}

// Before returns the version of the same file before v, or ErrNotFound.
func (r *FileIntegrityRepo) Before(ctx context.Context, v *FileVersion) (*FileVersion, error) {
	return r.one(ctx, `host_id = ? AND path = ? AND id < ? ORDER BY id DESC LIMIT 1`, v.HostID, v.Path, v.ID)
}

// States returns the states of versions of a host, by id.
func (r *FileIntegrityRepo) States(ctx context.Context, hostID string, ids []string) (map[string]FileState, error) {
	out := map[string]FileState{}
	for chunk := range slices.Chunk(ids, batchOfIDs) {
		in, args := inList(chunk)
		list, err := selectAll(ctx, r.db, scanFileVersion, `SELECT `+fileVersionCols+` FROM host_file_versions
			WHERE host_id = ? AND id IN (`+in+`)`, append([]any{hostID}, args...)...)
		if err != nil {
			return nil, fmt.Errorf("host_file_versions: states: %w", err)
		}
		for _, v := range list {
			out[v.ID] = v.State
		}
	}
	return out, nil
}

func (r *FileIntegrityRepo) one(ctx context.Context, where string, args ...any) (*FileVersion, error) {
	v, err := scanFileVersion(r.db.QueryRowContext(ctx, `SELECT `+fileVersionCols+` FROM host_file_versions WHERE `+where, args...)) //nolint:gosec // G202: constant fragments, values bound
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("host_file_versions: get: %w", err)
	}
	return v, nil
}

// FileChangeGroup is one change on several hosts: the same path in the same
// new state.
type FileChangeGroup struct {
	Path, StateHash, Severity string
	State                     FileState
	// Hosts have it, First and Last are when it was seen on them.
	Hosts       int
	First, Last int64
}

// openInProject are the open changes of the hosts that are not archived.
const openInProject = ` FROM host_file_versions v JOIN hosts h ON h.id = v.host_id AND h.archived_at IS NULL
	WHERE v.review = 'open' AND v.project_id = ?`

// Groups returns the project's open changes, on the most hosts first, at most
// limit, and how many there are in all.
func (r *FileIntegrityRepo) Groups(ctx context.Context, reach HostReach, projectID, query string, limit int) (groups []*FileChangeGroup, total int, err error) {
	reached, reachArgs := reach.ofRows("v")
	where, args := anyLike(openInProject+reached, append([]any{projectID}, reachArgs...), query, []string{"v.path"})
	if err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM (SELECT 1`+where+` GROUP BY v.path, v.state_hash) g`, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("host_file_versions: count groups: %w", err)
	}
	scan := func(s rowScanner) (*FileChangeGroup, error) {
		g, state, rank := &FileChangeGroup{}, "", 0
		if err := s.Scan(&g.Path, &g.StateHash, &g.Hosts, &g.First, &g.Last, &rank, &state); err != nil {
			return nil, err
		}
		g.Severity = []string{SeverityCritical, SeverityHigh, SeverityMedium, SeverityLow, SeverityInfo}[rank]
		return g, json.Unmarshal([]byte(state), &g.State)
	}
	//nolint:gosec // G202: constant fragments, values bound
	groups, err = selectAll(ctx, r.db, scan, `SELECT v.path, v.state_hash, COUNT(*) AS n, MIN(v.seen_at_unix), MAX(v.seen_at_unix) AS last_seen,
		MIN(CASE v.severity WHEN 'critical' THEN 0 WHEN 'high' THEN 1 WHEN 'medium' THEN 2 WHEN 'low' THEN 3 ELSE 4 END), MIN(v.state)`+where+`
		GROUP BY v.path, v.state_hash ORDER BY n DESC, last_seen DESC, v.path LIMIT ?`, append(args, limit)...)
	if err != nil {
		return nil, 0, fmt.Errorf("host_file_versions: groups: %w", err)
	}
	return groups, total, nil
}

// HostFileVersion is a version with the name of its host.
type HostFileVersion struct {
	FileVersion
	Hostname string
}

// InGroup returns the open versions of a group, at most limit.
func (r *FileIntegrityRepo) InGroup(ctx context.Context, reach HostReach, projectID, path, stateHash string, limit int) ([]*HostFileVersion, error) {
	scan := func(s rowScanner) (*HostFileVersion, error) {
		var name string
		v, err := scanFileVersionWith(s, &name)
		if err != nil {
			return nil, err
		}
		return &HostFileVersion{*v, name}, nil
	}
	reached, reachArgs := reach.ofRows("v")
	//nolint:gosec // G202: constant fragments, values bound
	list, err := selectAll(ctx, r.db, scan, `SELECT `+prefixed("v.", fileVersionCols)+`, `+hostNameExpr+openInProject+`
		AND v.path = ? AND v.state_hash = ?`+reached+` ORDER BY v.id LIMIT ?`, append(append([]any{projectID, path, stateHash}, reachArgs...), limit)...)
	if err != nil {
		return nil, fmt.Errorf("host_file_versions: group: %w", err)
	}
	return list, nil
}

// OpenInScope returns the first open changes of these severities on the hosts
// that a rule covers, and how many there are on how many hosts.
func (r *FileIntegrityRepo) OpenInScope(ctx context.Context, projectID string, scope AlertScope, severities []string, limit int) (found []*HostFileVersion, total, hosts int, err error) {
	in, vals := inList(severities)
	q, scopeArgs := scope.sql()
	from := openInProject + ` AND v.severity IN (` + in + `) AND v.host_id IN (SELECT hosts.id FROM hosts WHERE hosts.approval_status = 'approved'` + q + `)`
	args := append(append([]any{projectID}, vals...), scopeArgs...)
	if err := r.db.QueryRowContext(ctx, `SELECT COUNT(*), COUNT(DISTINCT v.host_id)`+from, args...).Scan(&total, &hosts); err != nil {
		return nil, 0, 0, fmt.Errorf("host_file_versions: count: %w", err)
	}
	scan := func(s rowScanner) (*HostFileVersion, error) {
		v := &HostFileVersion{}
		return v, s.Scan(&v.HostID, &v.Path, &v.Change, &v.Severity, &v.SeenAt, &v.AfterAt, &v.Hostname)
	}
	//nolint:gosec // G202: constant fragments, values bound
	found, err = selectAll(ctx, r.db, scan, `SELECT v.host_id, v.path, v.change, v.severity, v.seen_at_unix, v.after_at_unix, `+hostNameExpr+from+`
		ORDER BY v.id DESC LIMIT ?`, append(args, limit)...)
	if err != nil {
		return nil, 0, 0, fmt.Errorf("host_file_versions: in scope: %w", err)
	}
	return found, total, hosts, nil
}

// ---------- reviews ----------

// ErrFileChanged: a version cannot be accepted because it is not, or no
// longer, an open change.
var ErrFileChanged = errors.New("the file changed again, or somebody else was first")

// FileReview is who accepts, and why.
type FileReview struct {
	By, Note string
	At       time.Time
}

// Accept makes these versions of a project the accepted ones, all or none. With
// a host they must be of it. A baseline counts as reviewed then.
func (r *FileIntegrityRepo) Accept(ctx context.Context, projectID, hostID string, ids []string, by FileReview) ([]*FileVersion, error) {
	var out []*FileVersion
	err := inTx(ctx, r.db, func(tx *sql.Tx) (err error) {
		if out, err = toAccept(ctx, tx, projectID, hostID, ids); err != nil {
			return err
		}
		if len(out) != len(ids) {
			return ErrFileChanged
		}
		hosts := map[string]bool{}
		for _, v := range out {
			if err := acceptVersion(ctx, tx, v, by); err != nil {
				return err
			}
			hosts[v.HostID] = true
		}
		// The alerts about them end.
		var todo []statement
		for host := range hosts {
			todo = append(todo, statement{`UPDATE alert_sources SET rev = rev + 1 WHERE host_id = ? AND source = ?`, []any{host, InventoryKindFileIntegrity}})
		}
		return execAll(ctx, tx, todo)
	})
	if err != nil && !errors.Is(err, ErrFileChanged) {
		err = fmt.Errorf("host_file_versions: accept: %w", err)
	}
	return out, err
}

// toAccept returns those of the versions that can be accepted.
func toAccept(ctx context.Context, tx *sql.Tx, projectID, hostID string, ids []string) (out []*FileVersion, err error) {
	for chunk := range slices.Chunk(ids, batchOfIDs) {
		in, args := inList(chunk)
		where, args := equal(`project_id = ? AND id IN (`+in+`) AND review IN ('open', 'baseline')`, append([]any{projectID}, args...), "host_id", hostID)
		list, err := selectAll(ctx, tx, scanFileVersion, `SELECT `+fileVersionCols+` FROM host_file_versions WHERE `+where, args...)
		if err != nil {
			return nil, err
		}
		out = append(out, list...)
	}
	return out, nil
}

// acceptVersion accepts v if it is the current version of its file, which an
// unwatched file has not.
func acceptVersion(ctx context.Context, tx *sql.Tx, v *FileVersion, by FileReview) error {
	n, err := execCount(ctx, tx, `UPDATE host_files SET accepted_id = current_id WHERE host_id = ? AND path = ? AND current_id = ?`, v.HostID, v.Path, v.ID)
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrFileChanged
	}
	_, err = tx.ExecContext(ctx, `UPDATE host_file_versions SET review = 'accepted', reviewed_at_unix = ?, reviewed_by = ?, note = ? WHERE id = ?`,
		by.At.Unix(), by.By, by.Note, v.ID)
	return err
}

// ---------- watch list ----------

// FileWatchEntry is a file, or a directory with what is below it.
type FileWatchEntry struct {
	// Path may have * and ?, which stay within a name.
	Path     string `json:"path"`
	Severity string `json:"severity" enums:"critical,high,medium,low,info"`
	// Exclude are names or, with a /, whole paths to leave out.
	Exclude []string `json:"exclude,omitempty"`
	// OwnerOnly looks at owner and mode, not at the content.
	OwnerOnly bool `json:"owner_only,omitempty"`
}

// FileWatch is what a project watches in addition to the defaults, and which
// of those it does not.
type FileWatch struct {
	ProjectID string
	Entries   []FileWatchEntry
	Disabled  []string
	UpdatedAt int64
	UpdatedBy string
}

// Watch returns the project's list, an empty one before the first change.
func (r *FileIntegrityRepo) Watch(ctx context.Context, projectID string) (*FileWatch, error) {
	w := &FileWatch{ProjectID: projectID, Entries: []FileWatchEntry{}, Disabled: []string{}}
	var entries, disabled string
	err := r.db.QueryRowContext(ctx, `SELECT entries, disabled, updated_at_unix, updated_by FROM file_watch WHERE project_id = ?`, projectID).
		Scan(&entries, &disabled, &w.UpdatedAt, &w.UpdatedBy)
	if errors.Is(err, sql.ErrNoRows) {
		return w, nil
	}
	if err == nil {
		err = errors.Join(json.Unmarshal([]byte(entries), &w.Entries), json.Unmarshal([]byte(disabled), &w.Disabled))
	}
	if err != nil {
		return nil, fmt.Errorf("file_watch: get: %w", err)
	}
	return w, nil
}

// PutWatch replaces the project's list.
func (r *FileIntegrityRepo) PutWatch(ctx context.Context, w *FileWatch) error {
	entries, err := json.Marshal(w.Entries)
	if err != nil {
		return err
	}
	disabled, err := json.Marshal(w.Disabled)
	if err != nil {
		return err
	}
	if _, err := r.db.ExecContext(ctx, `INSERT INTO file_watch (project_id, entries, disabled, updated_at_unix, updated_by) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(project_id) DO UPDATE SET entries = excluded.entries, disabled = excluded.disabled,
			updated_at_unix = excluded.updated_at_unix, updated_by = excluded.updated_by`,
		w.ProjectID, string(entries), string(disabled), w.UpdatedAt, w.UpdatedBy); err != nil {
		return fmt.Errorf("file_watch: put: %w", err)
	}
	return nil
}

// ---------- retention ----------

// DeleteBefore deletes the versions seen before cutoff, in Unix seconds, that
// no file has as its current or accepted one.
func (r *FileIntegrityRepo) DeleteBefore(ctx context.Context, cutoff int64, batch int) (int64, error) {
	return deleteWhere(ctx, r.db, "host_file_versions", `seen_at_unix < ? AND NOT EXISTS (
		SELECT 1 FROM host_files f WHERE f.host_id = host_file_versions.host_id AND f.path = host_file_versions.path
		AND host_file_versions.id IN (f.current_id, f.accepted_id))`, []any{cutoff}, batch)
}

// DeleteUnusedContents deletes the contents that no version has. It looks for
// them first: that reads all contents, too long to keep other writers waiting.
func (r *FileIntegrityRepo) DeleteUnusedContents(ctx context.Context) (int64, error) {
	const unused = ` AND NOT EXISTS (
		SELECT 1 FROM host_file_versions v WHERE v.content_hash = file_contents.hash AND v.project_id = file_contents.project_id)`
	found, err := queryRows(ctx, r.db, `SELECT project_id, hash FROM file_contents WHERE 1 = 1`+unused, nil, 0,
		func(s rowScanner) (c [2]any, err error) {
			var project, hash string
			err = s.Scan(&project, &hash)
			return [2]any{project, hash}, err
		})
	if err != nil {
		return 0, fmt.Errorf("file_contents: find unused: %w", err)
	}
	var total int64
	for chunk := range slices.Chunk(found, unusedBatch) {
		args := make([]any, 0, 2*len(chunk))
		for _, c := range chunk {
			args = append(args, c[:]...)
		}
		// In a transaction no scan can start to use one meanwhile.
		err := inTx(ctx, r.db, func(tx *sql.Tx) error {
			//nolint:gosec // G202: placeholders
			n, err := execCount(ctx, tx, `DELETE FROM file_contents WHERE (project_id, hash) IN (VALUES (?, ?)`+
				strings.Repeat(", (?, ?)", len(chunk)-1)+`)`+unused, args...)
			total += n
			return err
		})
		if err != nil {
			return total, fmt.Errorf("file_contents: delete unused: %w", err)
		}
	}
	return total, nil
}

// unusedBatch is how many contents are deleted at once.
const unusedBatch = 500
