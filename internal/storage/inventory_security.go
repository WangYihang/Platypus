package storage

import (
	"cmp"
	"context"
	"slices"
)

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
	if err := r.nameKinds(ctx, hostID, out.Findings); err != nil {
		return nil, err
	}
	var n int
	err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM host_security_latest_scans l`+policyJoin+`
		  JOIN host_ssh_audits a ON `+sshAuditReplaces+` WHERE l.host_id = ?`, hostID).Scan(&n)
	out.Replaces = n > 0
	return out, err
}

// nameKinds sets the Kind of findings, which are all that the host has.
func (r *SecurityScansRepo) nameKinds(ctx context.Context, hostID string, findings []*AuditFinding) error {
	if len(findings) == 0 {
		return nil
	}
	rows, err := r.db.QueryContext(ctx, `SELECT id, kind FROM host_inventory_findings WHERE host_id = ?`, hostID)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	kinds := map[string]string{}
	for rows.Next() {
		var id, kind string
		if err := rows.Scan(&id, &kind); err != nil {
			return err
		}
		kinds[id] = kind
	}
	for _, f := range findings {
		f.Kind = cmp.Or(kinds[f.ID], InventoryKindSSHAudit)
	}
	return rows.Err()
}

// Kinds are the inventory kinds that the listed checks come from: all of them
// without checks.
func (a *InventorySecurity) Kinds(checks []string) []string {
	var out []string
	add := func(kind string) {
		if !slices.Contains(out, kind) {
			out = append(out, kind)
		}
	}
	// It has the place of a check also when it found nothing.
	if a.Replaces && len(checks) == 0 {
		add(InventoryKindSSHAudit)
	}
	for _, f := range a.Findings {
		if len(checks) == 0 || slices.Contains(checks, f.CheckID) {
			add(f.Kind)
		}
	}
	return out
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
	return out, CountSeverities(out)
}
