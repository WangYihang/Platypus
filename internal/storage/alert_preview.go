package storage

import (
	"context"
	"fmt"
	"slices"
)

// What the preview of an alert rule reads.

// inAlertScope selects the hosts of a project that alerts can be about,
// before AlertScope.sql.
const inAlertScope = ` FROM hosts WHERE project_id = ? AND archived_at IS NULL AND approval_status = 'approved'`

// CountScope counts the hosts of the project in scope.
func (r *AlertsRepo) CountScope(ctx context.Context, reach HostReach, projectID string, scope AlertScope) (int, error) {
	q, args := scope.within(reach)
	var n int
	if err := r.db.QueryRowContext(ctx, `SELECT COUNT(*)`+inAlertScope+q, append([]any{projectID}, args...)...).Scan(&n); err != nil {
		return 0, fmt.Errorf("alerts: count scope: %w", err)
	}
	return n, nil
}

// ScopeHosts returns up to limit hosts of the project in scope, in the
// order of their ids after the one given.
func (r *AlertsRepo) ScopeHosts(ctx context.Context, reach HostReach, projectID string, scope AlertScope, after string, limit int) ([]OfflineHost, error) {
	q, args := scope.within(reach)
	//nolint:gosec // G202: constant fragments, values bound
	rows, err := r.db.QueryContext(ctx, `SELECT id, `+hostNameExpr+`, last_seen_at`+inAlertScope+q+` AND id > ? ORDER BY id LIMIT ?`,
		append(append([]any{projectID}, args...), after, limit)...)
	if err != nil {
		return nil, fmt.Errorf("alerts: hosts in scope: %w", err)
	}
	return scanOfflineHosts(rows)
}

// ScopeIDs returns the ids of all hosts of the project in scope.
func (r *AlertsRepo) ScopeIDs(ctx context.Context, projectID string, scope AlertScope) (map[string]bool, error) {
	q, args := scope.sql()
	//nolint:gosec // G202: constant fragments, values bound
	rows, err := r.db.QueryContext(ctx, `SELECT id`+inAlertScope+q, append([]any{projectID}, args...)...)
	if err != nil {
		return nil, fmt.Errorf("alerts: ids in scope: %w", err)
	}
	ids, err := scanStrings(rows)
	out := make(map[string]bool, len(ids))
	for _, id := range ids {
		out[id] = true
	}
	return out, err
}

// CountScopeKeys counts the SSH keys that accounts of hosts in scope
// accept, a key once per account, and the hosts that have some.
func (r *AlertsRepo) CountScopeKeys(ctx context.Context, projectID string, scope AlertScope) (keys, hosts int, err error) {
	q, args := scope.sql()
	err = r.db.QueryRowContext(ctx, `SELECT COUNT(*), COUNT(DISTINCT host_id) FROM (
		SELECT DISTINCT host_id, username, fingerprint FROM host_ssh_keys
		 WHERE kind = 'authorized' AND host_id IN (SELECT id`+inAlertScope+q+`)) k`,
		append([]any{projectID}, args...)...).Scan(&keys, &hosts)
	if err != nil {
		return 0, 0, fmt.Errorf("alerts: count keys: %w", err)
	}
	return keys, hosts, nil
}

// ScopeFinding is a current finding of a host.
type ScopeFinding struct {
	HostID    string
	Hostname  string
	FindingID string
	Severity  string
	Title     string
}

// FindingsInScope returns up to limit current findings of these
// severities on hosts in scope, the worst first, and counts all of them
// and their hosts.
func (r *SecurityScansRepo) FindingsInScope(ctx context.Context, projectID string, scope AlertScope, severities []string, limit int) (found []ScopeFinding, total, hosts int, err error) {
	where, args := findingsWhere(AllHosts(), projectID, ListFindingsFilter{Severity: severities})
	const cols = `SELECT f.host_id, f.severity, f.severity_rank, f.title, `
	const auditCols = cols + `f.check_id AS finding_id`
	q, scopeArgs := scope.sql()
	from := currentFindings(cols+`f.finding_id`, auditCols, where) + ` cur JOIN hosts ON hosts.id = cur.host_id AND hosts.approval_status = 'approved'` + q
	args = append(slices.Repeat(args, currentFindingsArgs), scopeArgs...)
	if err := r.db.QueryRowContext(ctx, `SELECT COUNT(*), COUNT(DISTINCT cur.host_id) FROM `+from, args...).Scan(&total, &hosts); err != nil {
		return nil, 0, 0, fmt.Errorf("alerts: count findings: %w", err)
	}
	//nolint:gosec // G202: constant fragments, values bound
	rows, err := r.db.QueryContext(ctx, `SELECT cur.host_id, `+hostNameExpr+`, cur.finding_id, cur.severity, cur.title FROM `+from+`
		ORDER BY cur.severity_rank, cur.title, cur.host_id LIMIT ?`, append(args, limit)...)
	if err != nil {
		return nil, 0, 0, fmt.Errorf("alerts: findings: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var f ScopeFinding
		if err := rows.Scan(&f.HostID, &f.Hostname, &f.FindingID, &f.Severity, &f.Title); err != nil {
			return nil, 0, 0, err
		}
		found = append(found, f)
	}
	return found, total, hosts, rows.Err()
}

// ChangedInScope returns up to limit items of these types with this change since
// a time in Unix seconds on hosts in scope, the last seen first, and counts
// all of them and their hosts.
func (r *InventoryChangesRepo) ChangedInScope(ctx context.Context, projectID string, scope AlertScope, change string, items []string, since int64, limit int) (found []InventoryChange, total, hosts int, err error) {
	where, args := InventoryChangeFilter{ProjectID: projectID, Items: items, Changes: []string{change}, Since: since}.where()
	q, scopeArgs := scope.sql()
	args = append(args, scopeArgs...)
	from := ` FROM host_inventory_changes c JOIN hosts h ON h.id = c.host_id WHERE ` + where + `
		AND c.host_id IN (SELECT hosts.id FROM hosts WHERE hosts.approval_status = 'approved'` + q + `)`
	if err := r.db.QueryRowContext(ctx, `SELECT COUNT(*), COUNT(DISTINCT c.host_id)`+from, args...).Scan(&total, &hosts); err != nil {
		return nil, 0, 0, fmt.Errorf("alerts: count new items: %w", err)
	}
	//nolint:gosec // G202: constant fragments, values bound
	rows, err := r.db.QueryContext(ctx, `SELECT c.host_id, `+hostNameExpr+`, c.title, c.after_at_unix, c.seen_at_unix`+from+`
		ORDER BY c.seen_at_unix DESC, c.id DESC LIMIT ?`, append(args, limit)...)
	if err != nil {
		return nil, 0, 0, fmt.Errorf("alerts: new items: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var c InventoryChange
		if err := rows.Scan(&c.HostID, &c.Hostname, &c.Title, &c.AfterAt, &c.SeenAt); err != nil {
			return nil, 0, 0, err
		}
		found = append(found, c)
	}
	return found, total, hosts, rows.Err()
}
