package storage

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// HostSeen is the presence slice of a host row: enough to tell which
// hosts of a project are online without loading the rest.
type HostSeen struct {
	ProjectID  string
	ID         string
	LastSeenAt time.Time
	// Unlinked is Host.Unlinked.
	Unlinked bool
	// HasLatency: the round trip to the agent has been measured.
	HasLatency bool
}

// HostListRevision returns the project's host-list revision (0 when no
// host of the project has been written since migration 000044) and the
// presence of each of its unarchived, approved hosts, the only ones that
// can be online. Triggers bump the revision on any host change except a
// heartbeat (last_seen_at, latency_ms), and on any change of a host's
// latest security scan; callers derive who is online from the returned
// rows.
func (r *HostRepo) HostListRevision(ctx context.Context, projectID string) (int64, []HostSeen, error) {
	var rev int64
	err := r.db.QueryRowContext(ctx,
		`SELECT rev FROM host_list_revs WHERE project_id = ?`, projectID).Scan(&rev)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return 0, nil, err
	}
	seen, err := r.hostSeen(ctx,
		`SELECT `+hostSeenCols+` FROM hosts WHERE project_id = ? AND archived_at IS NULL AND approval_status = ?`,
		projectID, string(HostApprovalApproved))
	return rev, seen, err
}

// AllHostListRevisions is HostListRevision for every project at once:
// the revisions keyed by project id, and the unarchived, approved
// hosts of all projects. Two queries, however many projects there are.
func (r *HostRepo) AllHostListRevisions(ctx context.Context) (map[string]int64, []HostSeen, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT project_id, rev FROM host_list_revs`)
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = rows.Close() }()
	revs := map[string]int64{}
	for rows.Next() {
		var pid string
		var rev int64
		if err := rows.Scan(&pid, &rev); err != nil {
			return nil, nil, err
		}
		revs[pid] = rev
	}
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	seen, err := r.hostSeen(ctx, `SELECT `+hostSeenCols+` FROM hosts WHERE archived_at IS NULL AND approval_status = ?`,
		string(HostApprovalApproved))
	return revs, seen, err
}

// hostSeenCols are the columns of hosts that hostSeen reads.
var hostSeenCols = `project_id, id, last_seen_at, ` + hostUnlinkedSQL("hosts") + `, latency_ms IS NOT NULL`

// hostSeen runs a query selecting hostSeenCols.
func (r *HostRepo) hostSeen(ctx context.Context, query string, args ...any) ([]HostSeen, error) {
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []HostSeen
	for rows.Next() {
		var s HostSeen
		if err := rows.Scan(&s.ProjectID, &s.ID, &s.LastSeenAt, &s.Unlinked, &s.HasLatency); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}
