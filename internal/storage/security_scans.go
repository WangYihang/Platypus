package storage

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strings"
)

// Severity values for SecurityFinding.Severity. The agent emits the
// same lowercase tokens; the server stores them verbatim and the UI
// renders against this fixed ladder.
const (
	SeverityInfo     = "info"
	SeverityLow      = "low"
	SeverityMedium   = "medium"
	SeverityHigh     = "high"
	SeverityCritical = "critical"
)

// SCAN_KEEP_PER_HOST caps the per-host scan history. Older scans are
// pruned in the same transaction that inserts a new one so the
// table never grows unbounded. The findings table cascades through
// the scans FK so it never out-grows the parent.
const SCAN_KEEP_PER_HOST = 30

// SecurityScan is one row in host_security_scans. The denormalised
// finding-count fields mirror the actual rows in
// host_security_findings; both Save and the UI rely on them so the
// fleet/host-list endpoint can render severity badges without
// joining N findings.
type SecurityScan struct {
	ID             string
	ProjectID      string
	HostID         string
	StartedAtUnix  int64
	ElapsedMs      int64
	Error          string
	SeverityCounts SeverityCounts
	ChecksJSON     string // raw JSON; opaque to the storage layer
}

// SecurityFinding is one row in host_security_findings.
// ReferencesJSON stores the JSON-encoded references slice as it
// arrived from the agent; callers convert to/from []string as
// needed.
type SecurityFinding struct {
	ID             string
	ScanID         string
	HostID         string
	ProjectID      string
	FindingID      string
	CheckID        string
	Category       string
	Severity       string
	Title          string
	Description    string
	Evidence       string
	Remediation    string
	ReferencesJSON string
	ScannedAtUnix  int64
}

// SeverityCounts is a per-severity histogram used both as a row
// payload (denormalised on host_security_scans) and as a summary
// type returned to the UI.
type SeverityCounts struct {
	Critical int `json:"critical"`
	High     int `json:"high"`
	Medium   int `json:"medium"`
	Low      int `json:"low"`
	Info     int `json:"info"`
}

// ScanSummary is the latest scan of a host in the hosts list: its time, and
// the findings by severity. A host that was never scanned is not in the map,
// which the UI must not show as "clean".
type ScanSummary struct {
	ScanID        string         `json:"scan_id"`
	StartedAtUnix int64          `json:"started_at_unix"`
	Counts        SeverityCounts `json:"counts"`
}

// SecurityScansRepo owns reads and writes against host_security_scans
// + host_security_findings.
type SecurityScansRepo struct {
	db *Pool
}

func (db *DB) SecurityScans() *SecurityScansRepo {
	return &SecurityScansRepo{db: db.Pool}
}

// Save stores a scan and its findings in one transaction. The counts by
// severity come from the findings, not from the caller, so that they agree. It
// also deletes the host's scans beyond SCAN_KEEP_PER_HOST.
func (r *SecurityScansRepo) Save(ctx context.Context, scan *SecurityScan, findings []*SecurityFinding) error {
	if scan == nil {
		return fmt.Errorf("security_scans: Save with nil scan")
	}
	scan.SeverityCounts = countSeverities(findings)

	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("security_scans: begin tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx, `
		INSERT INTO host_security_scans (
			id, project_id, host_id, started_at_unix, elapsed_ms, error,
			finding_count_critical, finding_count_high, finding_count_medium,
			finding_count_low, finding_count_info, checks_json
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		scan.ID, scan.ProjectID, scan.HostID, scan.StartedAtUnix, scan.ElapsedMs, scan.Error,
		scan.SeverityCounts.Critical, scan.SeverityCounts.High, scan.SeverityCounts.Medium,
		scan.SeverityCounts.Low, scan.SeverityCounts.Info, scan.ChecksJSON,
	); err != nil {
		return fmt.Errorf("security_scans: insert scan: %w", err)
	}

	for _, f := range findings {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO host_security_findings (
				id, scan_id, host_id, project_id, finding_id, check_id, category,
				severity, severity_rank, title, description, evidence, remediation,
				references_json, scanned_at_unix
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			f.ID, scan.ID, scan.HostID, scan.ProjectID, f.FindingID, f.CheckID, f.Category,
			f.Severity, severityRank(f.Severity), f.Title, f.Description, f.Evidence, f.Remediation,
			f.ReferencesJSON, scan.StartedAtUnix,
		); err != nil {
			return fmt.Errorf("security_scans: insert finding %s: %w", f.FindingID, err)
		}
	}

	// Retention: keep the most recent SCAN_KEEP_PER_HOST scans and
	// delete everything older. The CASCADE on findings.scan_id wipes
	// their findings. Subquery uses the (host_id, started_at_unix
	// DESC) index added by migration 000024.
	if _, err := tx.ExecContext(ctx, `
		DELETE FROM host_security_scans
		 WHERE host_id = ?
		   AND id NOT IN (
		       SELECT id FROM host_security_scans
		        WHERE host_id = ?
		        ORDER BY started_at_unix DESC
		        LIMIT ?
		   )`,
		scan.HostID, scan.HostID, SCAN_KEEP_PER_HOST,
	); err != nil {
		return fmt.Errorf("security_scans: prune retention: %w", err)
	}

	// Point the host at its newest scan, after the pruning, so that it never
	// names a deleted one. Of two in the same second the one saved last wins:
	// the one being saved, else the one it names already.
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO host_security_latest_scans (host_id, project_id, scan_id, started_at_unix)
		SELECT host_id, project_id, id, started_at_unix
		  FROM host_security_scans
		 WHERE host_id = ?
		 ORDER BY started_at_unix DESC, (id = ?) DESC,
		          (id = (SELECT scan_id FROM host_security_latest_scans WHERE host_id = ?)) DESC
		 LIMIT 1
		ON CONFLICT(host_id) DO UPDATE SET
		   project_id      = excluded.project_id,
		   scan_id         = excluded.scan_id,
		   started_at_unix = excluded.started_at_unix`,
		scan.HostID, scan.ID, scan.HostID,
	); err != nil {
		return fmt.Errorf("security_scans: update latest pointer: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("security_scans: commit: %w", err)
	}
	return nil
}

// LatestForHost returns the most recent scan + its findings for
// hostID. Returns ErrNotFound when the host has never been scanned;
// the API layer maps that to a 404 (UI distinguishes never-scanned
// from scanned-clean).
func (r *SecurityScansRepo) LatestForHost(ctx context.Context, hostID string) (*SecurityScan, []*SecurityFinding, error) {
	scan, err := r.latestScanRow(ctx, hostID)
	if err != nil {
		return nil, nil, err
	}
	findings, err := r.findingsForScan(ctx, scan.ID)
	if err != nil {
		return nil, nil, err
	}
	return scan, findings, nil
}

// GetScan returns a specific scan + findings by id (used by the per-
// host History dropdown). Returns ErrNotFound when the scan id is
// unknown.
func (r *SecurityScansRepo) GetScan(ctx context.Context, scanID string) (*SecurityScan, []*SecurityFinding, error) {
	row := r.db.QueryRowContext(ctx, scanSelectColumns+` FROM host_security_scans WHERE id = ?`, scanID)
	scan, err := scanScanRow(row)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, nil, ErrNotFound
		}
		return nil, nil, err
	}
	findings, err := r.findingsForScan(ctx, scanID)
	if err != nil {
		return nil, nil, err
	}
	return scan, findings, nil
}

// ListScansForHost returns the lightweight scan rows (no findings)
// newest-first, capped at limit (default 10, max 50). Used by the
// per-host History dropdown.
func (r *SecurityScansRepo) ListScansForHost(ctx context.Context, hostID string, limit int) ([]*SecurityScan, error) {
	if limit <= 0 {
		limit = 10
	}
	if limit > 50 {
		limit = 50
	}
	rows, err := r.db.QueryContext(ctx,
		scanSelectColumns+` FROM host_security_scans WHERE host_id = ? ORDER BY started_at_unix DESC LIMIT ?`,
		hostID, limit,
	)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []*SecurityScan
	for rows.Next() {
		s, err := scanScanRow(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// LatestSummariesForProject returns the latest scan of each host by host id. A
// host without one is there only if its inventory has findings, then without a
// scan id and time. It reads the pointer to the latest scan, so its cost does
// not grow with the history.
func (r *SecurityScansRepo) LatestSummariesForProject(ctx context.Context, projectID string) (map[string]ScanSummary, error) {
	return r.latestSummaries(ctx, `l.project_id = ?`, projectID)
}

// LatestSummariesForHosts is LatestSummariesForProject for the given
// hosts only: one query for a page of a host list.
func (r *SecurityScansRepo) LatestSummariesForHosts(ctx context.Context, hostIDs []string) (map[string]ScanSummary, error) {
	if len(hostIDs) == 0 {
		return map[string]ScanSummary{}, nil
	}
	in, args := inList(hostIDs)
	return r.latestSummaries(ctx, `l.host_id IN (`+in+`)`, args...)
}

func (r *SecurityScansRepo) latestSummaries(ctx context.Context, where string, args ...any) (map[string]ScanSummary, error) {
	rows, err := r.db.QueryContext(ctx, latestSummariesSQL+where, args...) //nolint:gosec // G202: constant fragments, values bound via args
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := map[string]ScanSummary{}
	for rows.Next() {
		var (
			hostID  string
			summary ScanSummary
		)
		if err := rows.Scan(
			&hostID, &summary.ScanID, &summary.StartedAtUnix,
			&summary.Counts.Critical, &summary.Counts.High,
			&summary.Counts.Medium, &summary.Counts.Low, &summary.Counts.Info,
		); err != nil {
			return nil, err
		}
		out[hostID] = summary
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, r.adjustForInventory(ctx, out, where, args)
}

// inventoryDeltaSQL is what the inventory changes in the severity counts
// of the latest scans: the findings the SSH audit replaces away, its own
// and those of the other kinds added. The %s are the same condition on l.
var inventoryDeltaSQL = `
	SELECT host_id, severity, SUM(n) FROM (
		SELECT l.host_id, f.severity, -1 AS n
		  FROM host_security_latest_scans l` + policyJoin + `
		  JOIN host_ssh_audits a ON ` + sshAuditReplaces + `
		  JOIN host_security_findings f ON f.scan_id = l.scan_id
		 WHERE f.check_id = '` + SSHConfigCheckID + `' AND %s
		UNION ALL
		SELECT l.host_id, f.severity, 1 AS n ` + sshFindingsFrom + ` WHERE %s
		UNION ALL
		SELECT l.host_id, f.severity, 1 AS n ` + kindFindingsFrom + ` WHERE %s) delta
	 GROUP BY host_id, severity`

// adjustForInventory applies inventoryDeltaSQL to the summaries. A host
// that was never scanned gets one, without a scan, if its inventory has
// findings; without any it stays absent, since "clean" would be wrong.
func (r *SecurityScansRepo) adjustForInventory(ctx context.Context, sums map[string]ScanSummary, where string, args []any) error {
	rows, err := r.db.QueryContext(ctx, fmt.Sprintf(inventoryDeltaSQL, where, where, where), slices.Repeat(args, 3)...) //nolint:gosec // G201: constant fragments, values bound via args
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var hostID, severity string
		var n int
		if err := rows.Scan(&hostID, &severity, &n); err != nil {
			return err
		}
		sum := sums[hostID]
		if c := sum.Counts.of(severity); c != nil {
			*c += n
		}
		sums[hostID] = sum
	}
	return rows.Err()
}

const latestSummariesSQL = `
	SELECT s.host_id, s.id, s.started_at_unix,
	       s.finding_count_critical, s.finding_count_high,
	       s.finding_count_medium, s.finding_count_low, s.finding_count_info
	  FROM host_security_latest_scans l
	  JOIN host_security_scans s ON s.id = l.scan_id
	 WHERE `

// severityRank is the sort position stored in severity_rank; it must
// match the CASE in migration 000043.
func severityRank(severity string) int {
	switch severity {
	case SeverityCritical:
		return 0
	case SeverityHigh:
		return 1
	case SeverityMedium:
		return 2
	case SeverityLow:
		return 3
	case SeverityInfo:
		return 4
	}
	return 5
}

// CompareSeverity is positive when a is more severe than b, negative when
// it is less so. "" is the least.
func CompareSeverity(a, b string) int { return severityRank(b) - severityRank(a) }

// --- internals ----------------------------------------------------

const scanSelectColumns = `SELECT
	id, project_id, host_id, started_at_unix, elapsed_ms, error,
	finding_count_critical, finding_count_high, finding_count_medium,
	finding_count_low, finding_count_info, checks_json`

const findingSelectColumns = `SELECT
	f.id, f.scan_id, f.host_id, f.project_id, f.finding_id, f.check_id,
	f.category, f.severity, f.title, f.description, f.evidence,
	f.remediation, f.references_json, f.scanned_at_unix`

// auditFindingColumns is findingSelectColumns for host_ssh_findings or
// host_inventory_findings f:
// no scan and no references.
const auditFindingColumns = `SELECT
	f.id, '' AS scan_id, f.host_id, f.project_id, f.check_id AS finding_id, f.check_id,
	f.category, f.severity, f.title, f.description, f.evidence,
	f.remediation, '[]' AS references_json, f.scanned_at_unix`

func scanScanRow(row interface{ Scan(...any) error }) (*SecurityScan, error) {
	var s SecurityScan
	if err := row.Scan(
		&s.ID, &s.ProjectID, &s.HostID, &s.StartedAtUnix, &s.ElapsedMs, &s.Error,
		&s.SeverityCounts.Critical, &s.SeverityCounts.High, &s.SeverityCounts.Medium,
		&s.SeverityCounts.Low, &s.SeverityCounts.Info, &s.ChecksJSON,
	); err != nil {
		return nil, err
	}
	return &s, nil
}

func scanFindingRow(row interface{ Scan(...any) error }) (*SecurityFinding, error) {
	var f SecurityFinding
	if err := row.Scan(f.fields()...); err != nil {
		return nil, err
	}
	return &f, nil
}

// fields are the scan destinations of findingSelectColumns.
func (f *SecurityFinding) fields() []any {
	return []any{
		&f.ID, &f.ScanID, &f.HostID, &f.ProjectID, &f.FindingID, &f.CheckID,
		&f.Category, &f.Severity, &f.Title, &f.Description, &f.Evidence,
		&f.Remediation, &f.ReferencesJSON, &f.ScannedAtUnix,
	}
}

// InventorySecurity is what a host's inventory adds to its Security
// results.
type InventorySecurity struct {
	Findings []*AuditFinding
	// Replaces: the SSHConfigCheckID findings of the latest scan are
	// left out, for those of the SSH audit.
	Replaces bool
}

// InventoryForHost returns the host's InventorySecurity: the findings of
// the kinds that the policy in effect collects. They name another host only for
// somebody who sees all.
func (r *SecurityScansRepo) InventoryForHost(ctx context.Context, reach HostReach, hostID string) (*InventorySecurity, error) {
	out := &InventorySecurity{}
	for _, from := range []string{sshFindingsFrom, kindFindingsFrom} {
		found, err := queryAuditFindings(ctx, r.db, from+` WHERE f.host_id = ?`, hostID)
		if err != nil {
			return nil, err
		}
		out.Findings = append(out.Findings, found...)
	}
	hideOtherHosts(reach, out.Findings)
	var n int
	err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM host_security_latest_scans l`+policyJoin+`
		  JOIN host_ssh_audits a ON `+sshAuditReplaces+` WHERE l.host_id = ?`, hostID).Scan(&n)
	out.Replaces = n > 0
	return out, err
}

// Apply merges the findings into those of the host's latest
// scan, most severe first, and counts the result.
func (a *InventorySecurity) Apply(findings []*SecurityFinding) ([]*SecurityFinding, SeverityCounts) {
	out := make([]*SecurityFinding, 0, len(findings)+len(a.Findings))
	for _, f := range findings {
		if !a.Replaces || f.CheckID != SSHConfigCheckID {
			out = append(out, f)
		}
	}
	for _, f := range a.Findings {
		out = append(out, &f.SecurityFinding)
	}
	slices.SortStableFunc(out, func(a, b *SecurityFinding) int {
		return severityRank(a.Severity) - severityRank(b.Severity)
	})
	return out, countSeverities(out)
}

// latestScanRow breaks started_at ties in favour of the scan the
// latest-scan pointer names (last saved wins), so the host tab and the
// fleet summary agree.
func (r *SecurityScansRepo) latestScanRow(ctx context.Context, hostID string) (*SecurityScan, error) {
	row := r.db.QueryRowContext(ctx,
		scanSelectColumns+` FROM host_security_scans WHERE host_id = ?
		 ORDER BY started_at_unix DESC,
		          (id = (SELECT scan_id FROM host_security_latest_scans WHERE host_id = ?)) DESC
		 LIMIT 1`,
		hostID, hostID,
	)
	s, err := scanScanRow(row)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return s, nil
}

func (r *SecurityScansRepo) findingsForScan(ctx context.Context, scanID string) ([]*SecurityFinding, error) {
	rows, err := r.db.QueryContext(ctx,
		findingSelectColumns+` FROM host_security_findings f WHERE f.scan_id = ?
		 ORDER BY CASE f.severity
		     WHEN 'critical' THEN 0
		     WHEN 'high'     THEN 1
		     WHEN 'medium'   THEN 2
		     WHEN 'low'      THEN 3
		     WHEN 'info'     THEN 4
		     ELSE 5
		 END, f.id ASC`,
		scanID,
	)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []*SecurityFinding
	for rows.Next() {
		f, err := scanFindingRow(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

func countSeverities(findings []*SecurityFinding) SeverityCounts {
	var c SeverityCounts
	for _, f := range findings {
		if n := c.of(f.Severity); n != nil {
			*n++
		}
	}
	return c
}

// of is the counter of a severity, nil for an unknown one.
func (c *SeverityCounts) of(severity string) *int {
	switch severity {
	case SeverityCritical:
		return &c.Critical
	case SeverityHigh:
		return &c.High
	case SeverityMedium:
		return &c.Medium
	case SeverityLow:
		return &c.Low
	case SeverityInfo:
		return &c.Info
	}
	return nil
}

func placeholders(n int) string {
	if n <= 0 {
		return ""
	}
	return strings.Repeat(",?", n)[1:]
}
