package storage

import (
	"context"
	"database/sql"
	"fmt"
)

// AuditFinding is a finding that comes from a host's inventory, not from a
// security scan.
type AuditFinding struct {
	SecurityFinding
	Confidence string
}

const auditFindingCols = "id, host_id, project_id, check_id, category, severity, severity_rank, confidence, title, description, evidence, remediation, scanned_at_unix"

func auditFindingRows(snap *HostSnapshot, findings []*AuditFinding) [][]any {
	rows := make([][]any, len(findings))
	for i, f := range findings {
		rows[i] = []any{
			snap.HostID + ":" + f.CheckID, snap.HostID, snap.ProjectID, f.CheckID, f.Category, f.Severity,
			severityRank(f.Severity), f.Confidence, f.Title, f.Description, f.Evidence, f.Remediation,
			snap.CollectedAtUnix,
		}
	}
	return rows
}

// queryAuditFindings returns the findings of from, a FROM and WHERE that
// names them f, most severe first.
func queryAuditFindings(ctx context.Context, db *sql.DB, from string, args ...any) ([]*AuditFinding, error) {
	rows, err := db.QueryContext(ctx, auditFindingColumns+`, f.confidence `+from+` ORDER BY f.severity_rank, f.id`, args...)
	if err != nil {
		return nil, fmt.Errorf("audit findings: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []*AuditFinding
	for rows.Next() {
		var f AuditFinding
		if err := rows.Scan(append(f.fields(), &f.Confidence)...); err != nil {
			return nil, err
		}
		out = append(out, &f)
	}
	return out, rows.Err()
}

// replaceRows deletes the host's rows of table and inserts rows, some
// at a time. table and cols are constants.
func replaceRows(ctx context.Context, tx *sql.Tx, table, cols, hostID string, rows [][]any) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM `+table+` WHERE host_id = ?`, hostID); err != nil { //nolint:gosec // G202: constant table name
		return fmt.Errorf("%s: delete: %w", table, err)
	}
	_, err := insertRows(ctx, tx, table, cols, "", rows)
	return err
}

// saveAudit replaces the host's snapshot in store's table and the findings of
// kind in one transaction. rewrite replaces what else belongs to the
// snapshot, and is not called when the content hash is unchanged, so the
// hash must cover that too.
func saveAudit(
	ctx context.Context, db *sql.DB, store snapshotStore, kind string, snap *HostSnapshot, findings []*AuditFinding, rewrite func(*sql.Tx) error,
) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("%s: begin tx: %w", store.table, err)
	}
	defer func() { _ = tx.Rollback() }()
	// First, so its row lock makes two collections of a host take turns.
	store.db = tx
	if err := store.save(ctx, snap); err != nil {
		return err
	}
	if !snap.Unchanged {
		if err := rewrite(tx); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM host_inventory_findings WHERE host_id = ? AND kind = ?`, snap.HostID, kind); err != nil {
		return fmt.Errorf("host_inventory_findings: delete: %w", err)
	}
	rows := auditFindingRows(snap, findings)
	for i := range rows {
		rows[i] = append(rows[i], kind)
	}
	if _, err := insertRows(ctx, tx, "host_inventory_findings", auditFindingCols+", kind", "", rows); err != nil {
		return fmt.Errorf("host_inventory_findings: insert: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("%s: commit: %w", store.table, err)
	}
	return nil
}

// kindFindings returns the host's findings of an inventory kind, most
// severe first, whatever the policy says.
func kindFindings(ctx context.Context, db *sql.DB, hostID, kind string) ([]*AuditFinding, error) {
	return queryAuditFindings(ctx, db, "FROM host_inventory_findings f WHERE f.host_id = ? AND f.kind = ?", hostID, kind)
}
