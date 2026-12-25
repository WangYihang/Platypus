package storage

import (
	"context"
	"database/sql"
	"strings"
	"time"
)

// Transfer status, direction, and kind values are duplicated here as
// typed constants so callers don't sprinkle string literals through
// the codebase. Values match the CHECK constraints in
// migrations/000015_file_transfers.up.sql exactly — adding a new
// status requires a migration to relax the CHECK.
const (
	TransferDirectionDownload = "download"
	TransferDirectionUpload   = "upload"

	TransferKindFile    = "file"    // single regular file
	TransferKindArchive = "archive" // tar / tar.gz / zip of one-or-more roots
	TransferKindFolder  = "folder"  // tree copy without on-the-wire packing

	TransferStatusPending  = "pending"
	TransferStatusRunning  = "running"
	TransferStatusDone     = "done"
	TransferStatusFailed   = "failed"
	TransferStatusCanceled = "canceled"
)

// FileTransfer is one row in file_transfers. PathsJSON, a JSON array, is only
// for display.
//
// BytesTransferred counts bytes of the files, like TotalBytes. WireBytes
// counts what went through the response: less for an archive, which is
// compressed, else the same.
type FileTransfer struct {
	ID               string
	ProjectID        string
	HostID           string
	UserID           string
	Direction        string
	Kind             string
	Format           string // "tar.gz" / "tar" / "zip" / "" for non-archive
	PathsJSON        string
	Status           string
	BytesTransferred int64
	WireBytes        int64
	TotalBytes       int64 // 0 = unknown / scan skipped
	ErrorMessage     string
	StartedAt        time.Time
	FinishedAt       *time.Time
	// SourceMtimeNS is the date of a file that is downloaded, by which a
	// later request sees whether it changed. 0: the download cannot go on.
	SourceMtimeNS int64 `json:"-"`
	// Dropped is set for an upload that was dropped on a terminal or a desktop.
	Dropped
}

// Dropped is what an upload keeps of where it was dropped.
type Dropped struct {
	Origin string // OriginTerminal, OriginDesktop, or "" for any other upload
	// HostUser is the user of the host whom the file belongs to, and
	// HostUserKind how the agent has their rights.
	HostUser, HostUserKind string
	// Exact: no link may be followed on the way to the file.
	Exact bool
}

// The values of Dropped.
const (
	OriginTerminal = "terminal"
	OriginDesktop  = "desktop"

	HostUserAgent    = "" // the agent runs as that user
	HostUserSwitch   = "user"
	HostUserSignedIn = "signed_in" // at a desktop of Windows
)

// FileTransferFilter narrows and pages a List query. Zero-value fields
// are ignored; the page is PageOpts (default 50 rows, at most 200).
type FileTransferFilter struct {
	ProjectID string
	HostID    string
	UserID    string
	// Direction is "upload" or "download"; Query a case-insensitive
	// substring of the paths.
	Direction, Query string
	Status           string // when set, restricts to one status
	PageOpts
}

func (db *DB) FileTransfers() *FileTransfersRepo {
	return &FileTransfersRepo{db: db.DB}
}

type FileTransfersRepo struct {
	db *sql.DB
}

const fileTransferColumns = "id, project_id, host_id, user_id, direction, kind, format, paths_json, status, bytes_transferred, wire_bytes, total_bytes, error_message, started_at, finished_at, source_mtime_ns, host_user, host_user_kind, origin, exact"

func scanFileTransfer(scanner interface{ Scan(...any) error }) (*FileTransfer, error) {
	var (
		ft         FileTransfer
		totalBytes sql.NullInt64
		finishedAt sql.NullTime
		exact      int64
	)
	if err := scanner.Scan(
		&ft.ID,
		&ft.ProjectID,
		&ft.HostID,
		&ft.UserID,
		&ft.Direction,
		&ft.Kind,
		&ft.Format,
		&ft.PathsJSON,
		&ft.Status,
		&ft.BytesTransferred,
		&ft.WireBytes,
		&totalBytes,
		&ft.ErrorMessage,
		&ft.StartedAt,
		&finishedAt,
		&ft.SourceMtimeNS,
		&ft.HostUser,
		&ft.HostUserKind,
		&ft.Origin,
		&exact,
	); err != nil {
		return nil, err
	}
	ft.Exact = exact != 0
	if totalBytes.Valid {
		ft.TotalBytes = totalBytes.Int64
	}
	if finishedAt.Valid {
		t := finishedAt.Time
		ft.FinishedAt = &t
	}
	return &ft, nil
}

// Create inserts a new transfer. The caller fills in StartedAt;
// FinishedAt is left nil and populated by Finish.
func (r *FileTransfersRepo) Create(ctx context.Context, ft *FileTransfer) error {
	return insertTransfer(ctx, r.db, ft)
}

func insertTransfer(ctx context.Context, db execer, ft *FileTransfer) error {
	var totalBytes any
	if ft.TotalBytes > 0 {
		totalBytes = ft.TotalBytes
	}
	exact := 0
	if ft.Exact {
		exact = 1
	}
	_, err := db.ExecContext(ctx, `
		INSERT INTO file_transfers (
			id, project_id, host_id, user_id, direction, kind, format,
			paths_json, status, bytes_transferred, wire_bytes, total_bytes,
			error_message, started_at, finished_at, source_mtime_ns,
			host_user, host_user_kind, origin, exact
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, NULL, ?, ?, ?, ?, ?)
	`,
		ft.ID, ft.ProjectID, ft.HostID, ft.UserID,
		ft.Direction, ft.Kind, ft.Format, ft.PathsJSON, ft.Status,
		ft.BytesTransferred, ft.WireBytes, totalBytes, ft.ErrorMessage, ft.StartedAt, ft.SourceMtimeNS,
		ft.HostUser, ft.HostUserKind, ft.Origin, exact,
	)
	return err
}

// Get returns the row for id, or ErrNotFound when absent.
func (r *FileTransfersRepo) Get(ctx context.Context, id string) (*FileTransfer, error) {
	row := r.db.QueryRowContext(ctx,
		"SELECT "+fileTransferColumns+" FROM file_transfers WHERE id = ?", id)
	ft, err := scanFileTransfer(row)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return ft, nil
}

// UpdateProgress overwrites bytes_transferred + wire_bytes (and
// optionally total_bytes when newTotal > 0). Status is unchanged.
// No-op when the row is missing.
func (r *FileTransfersRepo) UpdateProgress(ctx context.Context, id string, bytes, wireBytes, newTotal int64) error {
	if newTotal > 0 {
		_, err := r.db.ExecContext(ctx,
			"UPDATE file_transfers SET bytes_transferred = ?, wire_bytes = ?, total_bytes = ? WHERE id = ?",
			bytes, wireBytes, newTotal, id)
		return err
	}
	_, err := r.db.ExecContext(ctx,
		"UPDATE file_transfers SET bytes_transferred = ?, wire_bytes = ? WHERE id = ?",
		bytes, wireBytes, id)
	return err
}

const transferErrorMax = 4 << 10

const finishTransferSQL = `
	UPDATE file_transfers
	   SET status = ?, bytes_transferred = ?, wire_bytes = ?, error_message = ?, finished_at = ?
	 WHERE id = ?`

// Finish transitions a running transfer to a terminal state.
// status MUST be one of TransferStatusDone / TransferStatusFailed /
// TransferStatusCanceled. errMsg is populated only on failure; it can come
// from the host, and is cut.
func (r *FileTransfersRepo) Finish(ctx context.Context, id, status string, bytes, wireBytes int64, errMsg string, at time.Time) error {
	errMsg = truncateUTF8(storableText(errMsg), transferErrorMax)
	_, err := r.db.ExecContext(ctx, finishTransferSQL, status, bytes, wireBytes, errMsg, at, id)
	return err
}

// Resume makes the row of a download run again, from bytes on. It is
// ErrNotFound if there is none that may go on.
func (r *FileTransfersRepo) Resume(ctx context.Context, id string, bytes int64) error {
	res, err := r.db.ExecContext(ctx, `
		UPDATE file_transfers
		   SET status = ?, bytes_transferred = ?, wire_bytes = ?, error_message = '', finished_at = NULL
		 WHERE id = ? AND source_mtime_ns <> 0`, TransferStatusRunning, bytes, bytes, id)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n > 0 {
		return err
	}
	return ErrNotFound
}

// ForbidResume keeps the download id from going on after it was canceled.
func (r *FileTransfersRepo) ForbidResume(ctx context.Context, id string) error {
	_, err := r.db.ExecContext(ctx, "UPDATE file_transfers SET source_mtime_ns = 0 WHERE id = ?", id)
	return err
}

// List returns one page of rows about hosts in reach, newest first (started_at, then id),
// optionally filtered, and the cursor of the next page ("" on the
// last). The keyset order keeps a page boundary in place while new
// transfers start.
func (r *FileTransfersRepo) List(ctx context.Context, reach HostReach, f FileTransferFilter) ([]*FileTransfer, string, error) {
	conds, args := buildTransferWhere(reach, f)
	after, afterArgs, err := afterTimeID(f.Cursor, "started_at", "id")
	if err != nil {
		return nil, "", err
	}
	if after != "" {
		conds = append(conds, after)
		args = append(args, afterArgs...)
	}
	q := "SELECT " + fileTransferColumns + " FROM file_transfers"
	if len(conds) > 0 {
		// Not interpolation: every element of conds is a literal
		// fragment ending in a `?`, and the values ride along in
		// args for the driver to bind.
		q += " WHERE " + strings.Join(conds, " AND ") //nolint:gosec // G202: literal fragments, values bound via args
	}
	return queryPage(ctx, r.db, q+" ORDER BY started_at DESC, id DESC", args, f.Size(),
		func(row rowScanner) (*FileTransfer, error) { return scanFileTransfer(row) },
		func(ft *FileTransfer) []string { return []string{timeKey(ft.StartedAt), ft.ID} })
}

// CountActive returns the number of transfers in pending/running
// state matching the filter.
func (r *FileTransfersRepo) CountActive(ctx context.Context, reach HostReach, f FileTransferFilter) (int, error) {
	var q strings.Builder
	q.WriteString(`SELECT COUNT(*) FROM file_transfers WHERE status IN ('pending','running')`)
	conds, args := buildTransferWhere(reach, f)
	for _, c := range conds {
		// status filter is meaningless here; ignore if present.
		if strings.HasPrefix(c, "status =") {
			continue
		}
		q.WriteString(" AND " + c)
	}
	// Re-walk args so they line up with the conds we kept.
	if f.Status != "" {
		// drop the status arg that buildTransferWhere appended.
		args = args[:len(args)-1]
	}
	var n int
	if err := r.db.QueryRowContext(ctx, q.String(), args...).Scan(&n); err != nil {
		return 0, err
	}
	return n, nil
}

func buildTransferWhere(reach HostReach, f FileTransferFilter) ([]string, []any) {
	conds, args := reach.among("file_transfers", nil, nil)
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
	if f.Direction != "" {
		conds = append(conds, "direction = ?")
		args = append(args, f.Direction)
	}
	if f.Query != "" {
		conds = append(conds, "LOWER(paths_json) LIKE ? ESCAPE '!'")
		args = append(args, "%"+escapeLike(strings.ToLower(f.Query))+"%")
	}
	// Last: CountActive drops it.
	if f.Status != "" {
		conds = append(conds, "status = ?")
		args = append(args, f.Status)
	}
	return conds, args
}
