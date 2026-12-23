package storage

import (
	"context"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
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

// ScanSummary is the per-host snapshot the hosts list endpoint
// returns. ScannedAt is the wall clock of the most recent scan;
// Counts is its denormalised severity histogram. Hosts that have
// never been scanned simply don't appear in the map (NOT a zero-
// value summary — "never scanned" must be UI-distinct from "scanned
// and clean").
type ScanSummary struct {
	ScanID        string         `json:"scan_id"`
	StartedAtUnix int64          `json:"started_at_unix"`
	Counts        SeverityCounts `json:"counts"`
}

// ListFindingsFilter is the search shape for the project-level
// Security page. Empty slices = no filter on that axis. HostID = ""
// = all hosts. Q is a case-insensitive substring match on title
// and evidence; empty = no text filter. Cursor is the opaque
// NextCursor of the previous page ("" = first page); Limit is the
// page size (0 = 50, capped at 200).
type ListFindingsFilter struct {
	Severity []string
	Category []string
	HostID   string
	Q        string
	// OrFindingIDs are ids that Q finds as well as its text: the UI has the
	// titles in other languages. A "*" stands for any part of an id.
	OrFindingIDs []string
	Cursor       string
	Limit        int
}

// FindingsCountCap bounds CountFindings so the page header never
// counts more rows than this; a capped total is shown as "10,000+".
const FindingsCountCap = 10000

func (f ListFindingsFilter) limit() int {
	switch {
	case f.Limit <= 0:
		return 50
	case f.Limit > 200:
		return 200
	}
	return f.Limit
}

// SecurityScansRepo owns reads and writes against host_security_scans
// + host_security_findings.
type SecurityScansRepo struct {
	db *sql.DB
}

func (db *DB) SecurityScans() *SecurityScansRepo {
	return &SecurityScansRepo{db: db.DB}
}

// Save inserts one scan and its findings in a single transaction.
// The denormalised severity counters on SecurityScan are recomputed
// from the supplied findings rather than trusted from the caller —
// that way the scan row and the findings table can never disagree.
//
// As part of the same transaction, scans for HostID older than
// SCAN_KEEP_PER_HOST are deleted. The CASCADE on host_security_findings
// removes their findings.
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

	// Point the host at its newest remaining scan. Done after the prune
	// so the pointer can never name a deleted scan; an index seek on
	// (host_id, started_at_unix DESC). Among scans that started in the
	// same second the last one saved wins: the scan being saved, else
	// the one the pointer already names (portable stand-ins for SQLite's
	// rowid order, which PostgreSQL does not have).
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

// LatestSummariesForProject returns one entry per host in projectID,
// keyed by host_id, populated from each host's most recent scan.
// Hosts with no scans are absent from the map unless their inventory
// has findings, then with no scan id or time (callers that need a
// dense map per host id supply their own zero value). Reads the
// latest-scan pointer, so it costs one index range plus one primary-key
// lookup per scanned host, whatever the retained history.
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

// ListFindings powers the project-level Security page. Restricted
// to the latest scan per host (through the latest-scan pointer) so the
// fleet view always shows current posture, never historical noise.
// Rows come in (severity rank, scanned_at DESC, id) order, one keyset
// page at a time; nextCursor is "" on the last page.
func (r *SecurityScansRepo) ListFindings(ctx context.Context, projectID string, filter ListFindingsFilter) ([]*SecurityFinding, string, error) {
	query, args, err := listFindingsQuery(projectID, filter)
	if err != nil {
		return nil, "", err
	}
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, "", err
	}
	defer func() { _ = rows.Close() }()
	out := make([]*SecurityFinding, 0, filter.limit())
	for rows.Next() {
		f, err := scanFindingRow(rows)
		if err != nil {
			return nil, "", err
		}
		out = append(out, f)
	}
	if err := rows.Err(); err != nil {
		return nil, "", err
	}
	next := ""
	if len(out) > filter.limit() {
		out = out[:filter.limit()]
		next = encodeFindingCursor(out[len(out)-1])
	}
	return out, next, nil
}

// CountFindings returns how many findings match filter (ignoring
// Cursor and Limit), counting at most FindingsCountCap rows; capped
// is true when more match and n is then FindingsCountCap.
func (r *SecurityScansRepo) CountFindings(ctx context.Context, projectID string, filter ListFindingsFilter) (n int, capped bool, err error) {
	filter.Cursor = ""
	where, args := findingsWhere(projectID, filter)
	args = append(slices.Repeat(args, currentFindingsArgs), FindingsCountCap+1)
	if err := r.db.QueryRowContext(ctx, countFindingsQuery(where), args...).Scan(&n); err != nil {
		return 0, false, err
	}
	if n > FindingsCountCap {
		return FindingsCountCap, true, nil
	}
	return n, false, nil
}

// FindingsSummary counts a project's current critical and high findings:
// what ListFindings lists for these severities, without its cap.
type FindingsSummary struct {
	Critical int `json:"critical"`
	High     int `json:"high"`
	// Hosts is how many hosts have one of them.
	Hosts int `json:"hosts"`
	// Categories splits them by category, most first.
	Categories []FindingsCategory `json:"categories"`
	// ScannedHosts is how many of the approved hosts have been scanned.
	ScannedHosts int `json:"scanned_hosts"`
}

// FindingsCategory is how many findings one category has.
type FindingsCategory struct {
	Category string `json:"category"`
	Count    int    `json:"count"`
}

// Summary counts the project's critical and high findings in SQL.
func (r *SecurityScansRepo) Summary(ctx context.Context, projectID string) (*FindingsSummary, error) {
	where, args := findingsWhere(projectID, ListFindingsFilter{Severity: []string{SeverityCritical, SeverityHigh}})
	cols := `SELECT f.host_id, f.severity, f.category`
	found := currentFindings(cols, cols, where) + ` cur`
	args = slices.Repeat(args, currentFindingsArgs)
	out := &FindingsSummary{Categories: []FindingsCategory{}}
	if err := r.db.QueryRowContext(ctx, `
		SELECT COUNT(CASE WHEN severity = 'critical' THEN 1 END),
		       COUNT(CASE WHEN severity = 'high' THEN 1 END),
		       COUNT(DISTINCT host_id)
		  FROM `+found, args...).Scan(&out.Critical, &out.High, &out.Hosts); err != nil {
		return nil, err
	}
	if out.Hosts > 0 {
		if err := r.countCategories(ctx, out, found, args); err != nil {
			return nil, err
		}
	}
	return out, r.db.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM host_security_latest_scans l
		  JOIN hosts h ON h.id = l.host_id AND h.archived_at IS NULL AND h.approval_status = 'approved'
		 WHERE l.project_id = ?`, projectID).Scan(&out.ScannedHosts)
}

func (r *SecurityScansRepo) countCategories(ctx context.Context, out *FindingsSummary, found string, args []any) error {
	q := `SELECT category, COUNT(*) AS n FROM ` + found + ` GROUP BY category ORDER BY n DESC, category` //nolint:gosec // G202: constant fragments, values bound via args
	rows, err := r.db.QueryContext(ctx, q, args...)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var c FindingsCategory
		if err := rows.Scan(&c.Category, &c.Count); err != nil {
			return err
		}
		out.Categories = append(out.Categories, c)
	}
	return rows.Err()
}

// SSHConfigCheckID is the check the SSH audit replaces (#444), see
// sshAuditReplaces: the audit's ssh_audit.* findings cover it with more
// detail.
const SSHConfigCheckID = "ssh.config"

// SSHAuditStaleAfter is how much older than the host's latest scan its
// SSH audit may be and still replace SSHConfigCheckID: twice the default
// collection interval. It does not follow the setting, so what a host
// shows changes only with a scan, an audit or a policy, all of which
// move the host-list revision.
const SSHAuditStaleAfter = 48 * time.Hour

// policyJoin adds the inventory policies of the host of l: its own
// (hp) and its project's (pp).
const policyJoin = `
	LEFT JOIN inventory_policies hp ON hp.project_id = l.project_id AND hp.host_id = l.host_id
	LEFT JOIN inventory_policies pp ON pp.project_id = l.project_id AND pp.host_id = ''`

// sshAuditCounts, after policyJoin, says that the host's audit is
// part of its Security results: the policy in effect collects it
// automatically (InventoryPolicy.AutoCollects). Otherwise nothing keeps
// the audit current.
const sshAuditCounts = `COALESCE(hp.mode, pp.mode, '') <> '` + InventoryModeDisabled + `'
	AND COALESCE(hp.collect_ssh_audit, pp.collect_ssh_audit, 1) = 1`

// sshAuditReplaces, after policyJoin, joins audit a to the latest
// scan l when a replaces the scan's SSHConfigCheckID: a counts and is
// not stale.
var sshAuditReplaces = fmt.Sprintf(`a.host_id = l.host_id AND a.collected_at_unix >= l.started_at_unix - %d AND `,
	int64(SSHAuditStaleAfter.Seconds())) + sshAuditCounts

// findingsFrom joins each host's latest scan (the pointer row) to that
// scan's findings: an index range on (project_id) and an index seek on
// (scan_id, severity_rank, id) per scanned host. The conditions that
// follow must include notReplaced.
var findingsFrom = `FROM host_security_latest_scans l` + policyJoin + `
	LEFT JOIN host_ssh_audits a ON ` + sshAuditReplaces + `
	JOIN host_security_findings f ON f.scan_id = l.scan_id`

const notReplaced = `(a.host_id IS NULL OR f.check_id <> '` + SSHConfigCheckID + `')`

// sshFindingsFrom is findingsFrom for the SSH audits' findings, with
// the same aliases.
const sshFindingsFrom = `FROM host_ssh_audits l` + policyJoin + `
	JOIN host_ssh_findings f ON f.host_id = l.host_id AND ` + sshAuditCounts

// kindFindingsFrom is findingsFrom for the findings of the other
// inventory kinds, as long as the policy in effect collects the kind.
// Those of a health kind are not about security.
var kindFindingsFrom = kindFindingsOf(false)

func kindFindingsOf(health bool) string {
	return `FROM host_inventory_findings l` + policyJoin + `
	JOIN host_inventory_findings f ON f.id = l.id
	 AND COALESCE(hp.mode, pp.mode, '') <> '` + InventoryModeDisabled + `'
	 AND CASE l.kind ` + kindCollected(health) + ` ELSE 0 END = 1`
}

// kindCollected has a WHEN for each inventory kind that is, or is not, about
// health: its switch in the policy in effect.
func kindCollected(health bool) string {
	var whens []string
	for _, c := range inventoryPolicyColumns {
		if IsHealthKind(c.kind) == health {
			whens = append(whens, fmt.Sprintf("WHEN '%s' THEN COALESCE(hp.%s, pp.%s, 1)", c.kind, c.column, c.column))
		}
	}
	return strings.Join(whens, " ")
}

// currentFindingsArgs is how often currentFindings has its where, so how
// often its args are needed.
const currentFindingsArgs = 3

// scanFindingID is the id of a scan's finding. The other kinds have it in
// check_id, see auditFindingColumns.
const scanFindingID = "f.finding_id"

// currentFindings is a subquery of the given columns of the project's
// current findings that match where: those of the latest scans, of the
// SSH audits and of the other inventory kinds.
func currentFindings(scanCols, auditCols, where string) string {
	auditWhere := strings.ReplaceAll(where, scanFindingID, "f.check_id")
	return `(` + scanCols + ` ` + findingsFrom + ` WHERE ` + where + ` AND ` + notReplaced + `
		 UNION ALL ` + auditCols + ` ` + sshFindingsFrom + ` WHERE ` + auditWhere + `
		 UNION ALL ` + auditCols + ` ` + kindFindingsFrom + ` WHERE ` + auditWhere + `)`
}

// listFindingsQuery builds the page query: the filter, the keyset
// predicate after the cursor, and one extra row to detect a next page.
func listFindingsQuery(projectID string, filter ListFindingsFilter) (string, []any, error) {
	where, args := findingsWhere(projectID, filter)
	if filter.Cursor != "" {
		c, err := decodeFindingCursor(filter.Cursor)
		if err != nil {
			return "", nil, fmt.Errorf("%w: %v", ErrInvalidCursor, err)
		}
		where += ` AND (f.severity_rank > ?
		     OR (f.severity_rank = ? AND f.scanned_at_unix < ?)
		     OR (f.severity_rank = ? AND f.scanned_at_unix = ? AND f.id > ?))`
		args = append(args, c.rank, c.rank, c.scannedAt, c.rank, c.scannedAt, c.id)
	}
	args = append(slices.Repeat(args, currentFindingsArgs), filter.limit()+1)
	return `SELECT id, scan_id, host_id, project_id, finding_id, check_id, category, severity, title,
		       description, evidence, remediation, references_json, scanned_at_unix
		  FROM ` + currentFindings(findingSelectColumns+`, f.severity_rank`, auditFindingColumns+`, f.severity_rank`, where) + ` cur
		 ORDER BY severity_rank, scanned_at_unix DESC, id
		 LIMIT ?`, args, nil
}

func countFindingsQuery(where string) string {
	return `SELECT COUNT(1) FROM (SELECT 1 FROM ` + currentFindings(`SELECT 1 AS one`, `SELECT 1 AS one`, where) + ` cur LIMIT ?) counted`
}

// findingsWhere renders the filter (without the keyset predicate). The
// findings of archived hosts are left out: nobody can act on them.
func findingsWhere(projectID string, filter ListFindingsFilter) (string, []any) {
	conds := []string{
		"l.project_id = ?",
		"EXISTS (SELECT 1 FROM hosts h WHERE h.id = l.host_id AND h.archived_at IS NULL)",
	}
	args := []any{projectID}
	if filter.HostID != "" {
		conds = append(conds, "l.host_id = ?")
		args = append(args, filter.HostID)
	}
	if len(filter.Severity) > 0 {
		conds = append(conds, "f.severity IN ("+placeholders(len(filter.Severity))+")")
		for _, s := range filter.Severity {
			args = append(args, s)
		}
	}
	if len(filter.Category) > 0 {
		conds = append(conds, "f.category IN ("+placeholders(len(filter.Category))+")")
		for _, c := range filter.Category {
			args = append(args, c)
		}
	}
	if q := strings.TrimSpace(filter.Q); q != "" {
		needle := "%" + strings.ToLower(q) + "%"
		args = append(args, needle, needle)
		match := "LOWER(f.title) LIKE ? OR LOWER(f.evidence) LIKE ?"
		for _, id := range filter.OrFindingIDs {
			match += " OR " + scanFindingID + " LIKE ? ESCAPE '!'"
			args = append(args, strings.ReplaceAll(escapeLike(id), "*", "%"))
		}
		conds = append(conds, "("+match+")")
	}
	return strings.Join(conds, " AND "), args
}

// findingCursor is the keyset position of the last row of a page.
type findingCursor struct {
	rank      int
	scannedAt int64
	id        string
}

func encodeFindingCursor(f *SecurityFinding) string {
	raw := fmt.Sprintf("%d|%d|%s", severityRank(f.Severity), f.ScannedAtUnix, f.ID)
	return base64.RawURLEncoding.EncodeToString([]byte(raw))
}

func decodeFindingCursor(s string) (findingCursor, error) {
	raw, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return findingCursor{}, err
	}
	parts := strings.SplitN(string(raw), "|", 3)
	if len(parts) != 3 {
		return findingCursor{}, errors.New("cursor format")
	}
	rank, err := strconv.Atoi(parts[0])
	if err != nil {
		return findingCursor{}, err
	}
	at, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil {
		return findingCursor{}, err
	}
	return findingCursor{rank: rank, scannedAt: at, id: parts[2]}, nil
}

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
// the kinds that the policy in effect collects.
func (r *SecurityScansRepo) InventoryForHost(ctx context.Context, hostID string) (*InventorySecurity, error) {
	out := &InventorySecurity{}
	for _, from := range []string{sshFindingsFrom, kindFindingsFrom} {
		found, err := queryAuditFindings(ctx, r.db, from+` WHERE f.host_id = ?`, hostID)
		if err != nil {
			return nil, err
		}
		out.Findings = append(out.Findings, found...)
	}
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
