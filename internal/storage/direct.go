package storage

import (
	"context"
	"database/sql"
	"errors"
)

// DirectEnabled is the project's switch for files that go directly between a
// host and a computer; ErrNotFound without the project.
func (r *ProjectRepo) DirectEnabled(ctx context.Context, projectID string) (bool, error) {
	var on int
	err := r.db.QueryRowContext(ctx, `SELECT direct_enabled FROM projects WHERE id = ?`, projectID).Scan(&on)
	if errors.Is(err, sql.ErrNoRows) {
		return false, ErrNotFound
	}
	return on != 0, err
}

// SetDirectEnabled sets it.
func (r *ProjectRepo) SetDirectEnabled(ctx context.Context, projectID string, on bool) error {
	res, err := r.db.ExecContext(ctx, `UPDATE projects SET direct_enabled = ? WHERE id = ?`, boolToInt(on), projectID)
	if err != nil {
		return err
	}
	return expectOneRow(res)
}
