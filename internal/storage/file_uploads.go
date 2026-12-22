package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// States of an upload in parts that has not ended.
const (
	UploadOpen          = "open"           // takes parts, or waits for the finish
	UploadFinishing     = "finishing"      // the agent checks and renames it
	UploadTargetChanged = "target_changed" // the user must agree to replace
)

// ErrTooManyUploads: the user has as many open uploads as allowed.
var ErrTooManyUploads = errors.New("file_uploads: too many open uploads")

// FileUpload is what the server knows of an upload in parts beside its
// transfer row (#565), while it has not ended.
type FileUpload struct {
	TransferID string
	FileName   string // on the user's computer
	PartSize   int64
	Received   int64
	Chain      string // hex; see FileUploadFinish in file_upload.proto
	State      string
	Error      string // why the last finish failed
	// The file found at the target, for UploadTargetChanged.
	TargetSize    int64
	TargetMTimeMs int64

	Keep         time.Duration // kept this long without a sign of life
	LastActiveMs int64
	ExpiresMs    int64
}

// FileUploadsRepo stores the uploads in parts. Every change names the
// state it expects, so of two that race only one happens.
type FileUploadsRepo struct{ db *sql.DB }

func (db *DB) FileUploads() *FileUploadsRepo { return &FileUploadsRepo{db: db.DB} }

func (r *FileUploadsRepo) inTx(ctx context.Context, fn func(tx *sql.Tx) error) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

// Create stores a starting upload with its transfer row, unless the user
// has maxOpen of them (ErrTooManyUploads).
func (r *FileUploadsRepo) Create(ctx context.Context, ft *FileTransfer, u *FileUpload, maxOpen int, now time.Time) error {
	return r.inTx(ctx, func(tx *sql.Tx) error {
		n, err := countOpen(ctx, tx, ft.UserID)
		if err != nil {
			return err
		}
		if n >= maxOpen {
			return ErrTooManyUploads
		}
		if err := insertTransfer(ctx, tx, ft); err != nil {
			return err
		}
		u.TransferID, u.State = ft.ID, UploadOpen
		u.LastActiveMs, u.ExpiresMs = now.UnixMilli(), now.Add(u.Keep).UnixMilli()
		_, err = tx.ExecContext(ctx, `INSERT INTO file_uploads (`+fileUploadCols+`)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			u.TransferID, u.FileName, u.PartSize, u.Received, u.Chain, u.State, u.Error,
			u.TargetSize, u.TargetMTimeMs, u.Keep.Milliseconds(), u.LastActiveMs, u.ExpiresMs)
		return err
	})
}

// CountOpen is how many uploads of the user have not ended.
func (r *FileUploadsRepo) CountOpen(ctx context.Context, userID string) (int, error) {
	return countOpen(ctx, r.db, userID)
}

func countOpen(ctx context.Context, q queryRower, userID string) (n int, err error) {
	err = q.QueryRowContext(ctx, `SELECT COUNT(*) FROM file_uploads u
		JOIN file_transfers t ON t.id = u.transfer_id WHERE t.user_id = ?`, userID).Scan(&n)
	return n, err
}

const fileUploadCols = `transfer_id, file_name, part_size, received, chain, state, error,
	target_size, target_mtime_ms, keep_ms, last_active_at_ms, expires_at_ms`

func scanFileUpload(row rowScanner) (*FileUpload, error) {
	var u FileUpload
	var keepMs int64
	err := row.Scan(&u.TransferID, &u.FileName, &u.PartSize, &u.Received, &u.Chain, &u.State, &u.Error,
		&u.TargetSize, &u.TargetMTimeMs, &keepMs, &u.LastActiveMs, &u.ExpiresMs)
	u.Keep = time.Duration(keepMs) * time.Millisecond
	return &u, err
}

// Get returns the upload of a transfer; ErrNotFound when it ended.
func (r *FileUploadsRepo) Get(ctx context.Context, transferID string) (*FileUpload, error) {
	u, err := scanFileUpload(r.db.QueryRowContext(ctx,
		`SELECT `+fileUploadCols+` FROM file_uploads WHERE transfer_id = ?`, transferID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return u, nil
}

// ByTransfers returns the uploads among the transfers, by transfer id.
func (r *FileUploadsRepo) ByTransfers(ctx context.Context, ids []string) (map[string]*FileUpload, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	//nolint:gosec // G202: placeholders only
	rows, err := r.db.QueryContext(ctx, `SELECT `+fileUploadCols+` FROM file_uploads
		WHERE transfer_id IN (?`+strings.Repeat(", ?", len(ids)-1)+`)`, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := map[string]*FileUpload{}
	for rows.Next() {
		u, err := scanFileUpload(rows)
		if err != nil {
			return nil, err
		}
		out[u.TransferID] = u
	}
	return out, rows.Err()
}

// Advance records a part: u moves to received and chain, here and in the
// transfer row. False: it was no longer where u says.
func (r *FileUploadsRepo) Advance(ctx context.Context, u *FileUpload, received int64, chain string, now time.Time) (moved bool, err error) {
	err = r.inTx(ctx, func(tx *sql.Tx) error {
		moved, err = changed(tx.ExecContext(ctx, `UPDATE file_uploads
			SET received = ?, chain = ?, last_active_at_ms = ?, expires_at_ms = ?
			WHERE transfer_id = ? AND state = ? AND received = ? AND chain = ?`,
			received, chain, now.UnixMilli(), now.Add(u.Keep).UnixMilli(),
			u.TransferID, UploadOpen, u.Received, u.Chain))
		if err != nil || !moved {
			return err
		}
		_, err = tx.ExecContext(ctx, `UPDATE file_transfers SET bytes_transferred = ?, wire_bytes = ? WHERE id = ?`,
			received, received, u.TransferID)
		return err
	})
	return moved && err == nil, err
}

// BeginFinish moves u to UploadFinishing. False: it ended, got another
// part, or is finishing already with a sign of life since staleBefore.
func (r *FileUploadsRepo) BeginFinish(ctx context.Context, u *FileUpload, now, staleBefore time.Time) (bool, error) {
	return changed(r.db.ExecContext(ctx, `UPDATE file_uploads
		SET state = ?, error = '', last_active_at_ms = ?, expires_at_ms = ?
		WHERE transfer_id = ? AND received = ? AND (state <> ? OR last_active_at_ms < ?)`,
		UploadFinishing, now.UnixMilli(), now.Add(u.Keep).UnixMilli(),
		u.TransferID, u.Received, UploadFinishing, staleBefore.UnixMilli()))
}

// Touch is the sign of life of a finish. False: the upload ended.
func (r *FileUploadsRepo) Touch(ctx context.Context, u *FileUpload, now time.Time) (bool, error) {
	return changed(r.db.ExecContext(ctx, `UPDATE file_uploads SET last_active_at_ms = ?, expires_at_ms = ?
		WHERE transfer_id = ? AND state = ?`,
		now.UnixMilli(), now.Add(u.Keep).UnixMilli(), u.TransferID, UploadFinishing))
}

// Settle ends a finish that did not succeed: u's State, Error and Target
// are stored. False: the upload is not finishing.
func (r *FileUploadsRepo) Settle(ctx context.Context, u *FileUpload) (bool, error) {
	return changed(r.db.ExecContext(ctx, `UPDATE file_uploads
		SET state = ?, error = ?, target_size = ?, target_mtime_ms = ? WHERE transfer_id = ? AND state = ?`,
		u.State, u.Error, u.TargetSize, u.TargetMTimeMs, u.TransferID, UploadFinishing))
}

// End deletes the upload and stores the outcome in its transfer row, as
// FileTransfersRepo.Finish does. False: it had ended already, and the
// caller must not report another outcome.
func (r *FileUploadsRepo) End(ctx context.Context, ft *FileTransfer) (ended bool, err error) {
	err = r.inTx(ctx, func(tx *sql.Tx) error {
		ended, err = changed(tx.ExecContext(ctx, `DELETE FROM file_uploads WHERE transfer_id = ?`, ft.ID))
		if err != nil || !ended {
			return err
		}
		_, err = tx.ExecContext(ctx, finishTransferSQL,
			ft.Status, ft.BytesTransferred, ft.WireBytes, ft.ErrorMessage, ft.FinishedAt, ft.ID)
		return err
	})
	return ended && err == nil, err
}

// Expired lists transfers whose upload is not kept any longer.
func (r *FileUploadsRepo) Expired(ctx context.Context, now time.Time) ([]string, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT transfer_id FROM file_uploads WHERE expires_at_ms <= ?`, now.UnixMilli())
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// changed reports whether a statement changed a row.
func changed(res sql.Result, err error) (bool, error) {
	if err != nil {
		return false, fmt.Errorf("file_uploads: %w", err)
	}
	n, err := res.RowsAffected()
	return n > 0, err
}
