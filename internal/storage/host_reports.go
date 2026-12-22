package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// HostReport is a stored report on a host (#471). It never changes.
type HostReport struct {
	ID          string
	ProjectID   string
	HostID      string
	CreatedAtMs int64
	// CreatedBy is the user's id, CreatedByName their name at the time.
	CreatedBy     string
	CreatedByName string
	// Commands and Values: they were asked for.
	Commands bool
	Values   bool
	// Sections are the names of those with data.
	Sections []string
	// Format is the version of Payload's shape.
	Format int
	// SizeBytes is what Payload takes in the database.
	SizeBytes int64
	// Payload is the report as JSON; List leaves it out.
	Payload []byte
}

// HostReportsRepo stores reports on hosts. They go with the host's row.
type HostReportsRepo struct {
	db *sql.DB
}

func (db *DB) HostReports() *HostReportsRepo { return &HostReportsRepo{db: db.DB} }

// Create stores r and sets its SizeBytes.
func (repo *HostReportsRepo) Create(ctx context.Context, r *HostReport) error {
	payload, encoding, err := encodeSnapshotPayload(r.Payload, true)
	if err != nil {
		return fmt.Errorf("host_reports: compress: %w", err)
	}
	sections, err := json.Marshal(r.Sections)
	if err != nil {
		return fmt.Errorf("host_reports: sections: %w", err)
	}
	r.SizeBytes = int64(len(payload))
	_, err = repo.db.ExecContext(ctx, `INSERT INTO host_reports (`+hostReportCols+`, payload, payload_encoding)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		r.ID, r.ProjectID, r.HostID, r.CreatedAtMs, r.CreatedBy, r.CreatedByName,
		boolToInt(r.Commands), boolToInt(r.Values), string(sections), r.Format, r.SizeBytes, payload, encoding)
	if err != nil {
		return fmt.Errorf("host_reports: create: %w", err)
	}
	return nil
}

const hostReportCols = `id, project_id, host_id, created_at_ms, created_by, created_by_name, commands, env_values, sections, format, size_bytes`

func scanHostReport(row rowScanner, more ...any) (*HostReport, error) {
	var r HostReport
	var commands, values int
	var sections string
	err := row.Scan(append([]any{
		&r.ID, &r.ProjectID, &r.HostID, &r.CreatedAtMs, &r.CreatedBy, &r.CreatedByName,
		&commands, &values, &sections, &r.Format, &r.SizeBytes,
	}, more...)...)
	if err != nil {
		return nil, err
	}
	r.Commands, r.Values = commands != 0, values != 0
	if err := json.Unmarshal([]byte(sections), &r.Sections); err != nil {
		return nil, fmt.Errorf("sections of report %s: %w", r.ID, err)
	}
	return &r, nil
}

// Get returns the host's report id, or ErrNotFound.
func (repo *HostReportsRepo) Get(ctx context.Context, hostID, id string) (*HostReport, error) {
	var payload, encoding string
	r, err := scanHostReport(repo.db.QueryRowContext(ctx,
		`SELECT `+hostReportCols+`, payload, payload_encoding FROM host_reports WHERE host_id = ? AND id = ?`, hostID, id), &payload, &encoding)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("host_reports: get: %w", err)
	}
	r.Payload = decodeSnapshotPayload(payload, encoding)
	return r, nil
}

// List returns one page of the host's reports, the newest first, without
// their payload, and how many it has in all.
func (repo *HostReportsRepo) List(ctx context.Context, hostID string, page PageOpts) ([]*HostReport, string, int, error) {
	after, args, err := afterKeyID(page.Cursor, "created_at_ms", "id", keyInt)
	if err != nil {
		return nil, "", 0, err
	}
	var total int
	if err := repo.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM host_reports WHERE host_id = ?`, hostID).Scan(&total); err != nil {
		return nil, "", 0, fmt.Errorf("host_reports: count: %w", err)
	}
	q := `SELECT ` + hostReportCols + ` FROM host_reports WHERE host_id = ?`
	if after != "" {
		q += ` AND ` + after
	}
	args = append(append([]any{hostID}, args...), page.Size()+1)
	rows, err := repo.db.QueryContext(ctx, q+` ORDER BY created_at_ms DESC, id DESC LIMIT ?`, args...)
	if err != nil {
		return nil, "", 0, fmt.Errorf("host_reports: list: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []*HostReport
	for rows.Next() {
		r, err := scanHostReport(rows)
		if err != nil {
			return nil, "", 0, fmt.Errorf("host_reports: list: %w", err)
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, "", 0, fmt.Errorf("host_reports: list: %w", err)
	}
	out, next := cutPage(out, page.Size(), func(r *HostReport) []string { return []string{intKey(r.CreatedAtMs), r.ID} })
	return out, next, total, nil
}

// Delete deletes the host's report id; one that is gone is no error.
func (repo *HostReportsRepo) Delete(ctx context.Context, hostID, id string) error {
	_, err := deleteWhere(ctx, repo.db, "host_reports", `host_id = ? AND id = ?`, []any{hostID, id}, 0)
	return err
}

// DeleteOlderThan deletes the reports made before cutoff.
func (repo *HostReportsRepo) DeleteOlderThan(ctx context.Context, cutoff time.Time) (int64, error) {
	return deleteWhere(ctx, repo.db, "host_reports", `created_at_ms < ?`, []any{cutoff.UnixMilli()}, 0)
}
