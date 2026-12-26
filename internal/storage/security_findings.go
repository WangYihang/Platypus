package storage

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

// ListFindingsFilter selects findings of a project; an empty field does not
// filter. Q is a substring of title or evidence, in any case. Cursor is the
// NextCursor of the page before; Limit is 50 by default and at most 200.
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

// ListFindings powers the project-level Security page. Restricted
// to the latest scan per host (through the latest-scan pointer) so the
// fleet view always shows current posture, never historical noise.
// Rows come in (severity rank, scanned_at DESC, id) order, one keyset
// page at a time; nextCursor is "" on the last page.
func (r *SecurityScansRepo) ListFindings(ctx context.Context, reach HostReach, projectID string, filter ListFindingsFilter) ([]*SecurityFinding, string, error) {
	query, args, err := listFindingsQuery(reach, projectID, filter)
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
		if reach.LimitIn(projectID) != nil {
			f.Evidence = EvidenceWithoutOtherHosts(f.CheckID, f.Evidence)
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
func (r *SecurityScansRepo) CountFindings(ctx context.Context, reach HostReach, projectID string, filter ListFindingsFilter) (n int, capped bool, err error) {
	filter.Cursor = ""
	where, args := findingsWhere(reach, projectID, filter)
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
func (r *SecurityScansRepo) Summary(ctx context.Context, reach HostReach, projectID string) (*FindingsSummary, error) {
	where, args := findingsWhere(reach, projectID, ListFindingsFilter{Severity: []string{SeverityCritical, SeverityHigh}})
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
	reached, reachArgs := reach.ofRows("l")
	return out, r.db.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM host_security_latest_scans l
		  JOIN hosts h ON h.id = l.host_id AND h.archived_at IS NULL AND h.approval_status = 'approved'
		 WHERE l.project_id = ?`+reached, append([]any{projectID}, reachArgs...)...).Scan(&out.ScannedHosts)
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

// SSHConfigCheckID is the check the SSH audit replaces, see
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
var kindFindingsFrom = `FROM host_inventory_findings l` + policyJoin + `
	JOIN host_inventory_findings f ON f.id = l.id
	 AND COALESCE(hp.mode, pp.mode, '') <> '` + InventoryModeDisabled + `'
	 AND CASE l.kind ` + kindCollected(false) + ` ELSE 0 END = 1`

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
func listFindingsQuery(reach HostReach, projectID string, filter ListFindingsFilter) (string, []any, error) {
	where, args := findingsWhere(reach, projectID, filter)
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
func findingsWhere(reach HostReach, projectID string, filter ListFindingsFilter) (string, []any) {
	conds := []string{
		"l.project_id = ?",
		"EXISTS (SELECT 1 FROM hosts h WHERE h.id = l.host_id AND h.archived_at IS NULL)",
	}
	conds, args := reach.among("l", conds, []any{projectID})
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
		var match strings.Builder
		match.WriteString("LOWER(f.title) LIKE ? OR LOWER(f.evidence) LIKE ?")
		if reach.LimitIn(projectID) != nil {
			match.WriteString(" AND f.check_id NOT IN (" + namesOtherHosts + ")")
		}
		for _, id := range filter.OrFindingIDs {
			match.WriteString(" OR " + scanFindingID + " LIKE ? ESCAPE '!'")
			args = append(args, strings.ReplaceAll(escapeLike(id), "*", "%"))
		}
		conds = append(conds, "("+match.String()+")")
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
