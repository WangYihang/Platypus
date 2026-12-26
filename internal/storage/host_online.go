package storage

import (
	"context"
	"fmt"
	"time"
)

// A host is online when it is approved, was heard from within the online
// window, and its agent's links are not all closed. Each link is a row of
// sessions, stamped when it ends or by the sweep. The window is for an agent
// that goes silent, and for the time until the sweep.
//
// Whom the database could not take a heartbeat of is online as well, see
// heardAgents.
//
// Notifications and alerts go by last_seen_at alone, so that an agent that
// reconnects at once is not news. operations.HostOnline is the same rule for a
// row that was read.

// hostUnlinkedSQL is whether the links of the host in table (hosts, or
// its alias) are all closed. A host without any has none to go by, as
// when its first link could not be recorded. Not with NOT IN, for which each
// read of one host would read the open links of all.
func hostUnlinkedSQL(table string) string {
	return `(NOT EXISTS (SELECT 1 FROM sessions o WHERE o.host_id = ` + table + `.id AND o.disconnected_at IS NULL)
		AND EXISTS (SELECT 1 FROM sessions s WHERE s.host_id = ` + table + `.id))`
}

// OnlineSince is hostOnlineSQL for a loaded host.
func (h *Host) OnlineSince(start time.Time) bool {
	return h.ApprovalStatus == HostApprovalApproved && !h.Unlinked && h.LastSeenAt.After(start)
}

// hostOnlineSQL is whether the host in table is online; its ? is the
// start of the online window.
func hostOnlineSQL(table string) string {
	return `(` + table + `.approval_status = 'approved' AND ` + table + `.last_seen_at > ? AND NOT ` + hostUnlinkedSQL(table) + `)`
}

// ProjectHosts are a project's approved hosts, and those of them online.
type ProjectHosts struct{ Hosts, Online int }

// CountByProject counts the hosts in reach of each of these projects, archived ones
// left out. A project without hosts is there with zeros.
func (r *HostRepo) CountByProject(ctx context.Context, reach HostReach, projectIDs []string, onlineAfter time.Time) (map[string]ProjectHosts, error) {
	if len(projectIDs) == 0 {
		return nil, nil
	}
	in, ids := inList(projectIDs)
	reached, reachArgs := reach.where("h.project_id", "h.id")
	//nolint:gosec // G202: placeholders only
	rows, err := r.db.QueryContext(ctx, `SELECT p.id, COUNT(h.id), COALESCE(SUM(CASE WHEN `+r.of.heard(ctx).onlineSQL("h")+` THEN 1 ELSE 0 END), 0)
		FROM projects p LEFT JOIN hosts h ON h.project_id = p.id AND h.archived_at IS NULL AND h.approval_status = 'approved'`+reached+`
		WHERE p.id IN (`+in+`) GROUP BY p.id`, append(append([]any{onlineAfter.UTC()}, reachArgs...), ids...)...)
	if err != nil {
		return nil, fmt.Errorf("hosts: count by project: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := make(map[string]ProjectHosts, len(projectIDs))
	for rows.Next() {
		var id string
		var n ProjectHosts
		if err := rows.Scan(&id, &n.Hosts, &n.Online); err != nil {
			return nil, fmt.Errorf("hosts: count by project: %w", err)
		}
		out[id] = n
	}
	return out, rows.Err()
}
