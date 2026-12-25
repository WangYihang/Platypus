package storage

import (
	"context"
	"database/sql"
	"slices"
	"time"
)

// HostSummaryOpts are the times that split the approved hosts of a
// HostSummary.
type HostSummaryOpts struct {
	// OnlineAfter is the start of the online window.
	OnlineAfter time.Time
	// RecentAfter: an offline host seen later than this went away
	// recently.
	RecentAfter time.Time
	// Names bounds how many hosts each list names.
	Names int
	// Waiting are the hosts that wait for the server rather than being
	// offline, if they are not online.
	Waiting []string
}

// HostSummary counts a project's live (unarchived) hosts by presence.
// Rejected hosts count nowhere.
type HostSummary struct {
	// Approved = Online + Waiting + Offline.
	Approved int `json:"approved"`
	Online   int `json:"online"`
	// Waiting have not connected again since the server stopped, and still may.
	Waiting int `json:"waiting"`
	Offline int `json:"offline"`
	// RecentlyOffline are the Offline ones seen since RecentAfter.
	RecentlyOffline int `json:"recently_offline"`
	Pending         int `json:"pending"`
	// RecentlyOfflineHosts names the first of them, the longest away
	// first.
	RecentlyOfflineHosts []HostRef `json:"recently_offline_hosts"`
	// PendingHosts names the first hosts waiting for approval, oldest
	// first.
	PendingHosts []HostRef `json:"pending_hosts"`
}

// HostRef names a host.
type HostRef struct {
	ID         string    `json:"id"`
	Hostname   string    `json:"hostname"`
	Alias      string    `json:"alias"`
	LastSeenAt time.Time `json:"last_seen_at"`
}

// Summary counts the project's hosts in reach in SQL and names a few of those
// that need attention.
func (r *HostRepo) Summary(ctx context.Context, reach HostReach, projectID string, o HostSummaryOpts) (*HostSummary, error) {
	out := &HostSummary{RecentlyOfflineHosts: []HostRef{}, PendingHosts: []HostRef{}}
	online, recent := o.OnlineAfter.UTC(), o.RecentAfter.UTC()
	reached, reachArgs := reach.ofHosts()
	in, waiting := inList(append([]string{""}, o.Waiting...))
	isOnline := r.of.heard(ctx).onlineSQL("hosts")
	away := `approval_status = 'approved' AND NOT ` + isOnline + ` AND id `
	gone := append(append([]any{online}, waiting...), recent)
	if err := r.db.QueryRowContext(ctx, `
		SELECT COUNT(CASE WHEN approval_status = 'approved' THEN 1 END),
		       COUNT(CASE WHEN `+isOnline+` THEN 1 END),
		       COUNT(CASE WHEN `+away+`IN (`+in+`) THEN 1 END),
		       COUNT(CASE WHEN `+away+`NOT IN (`+in+`) AND last_seen_at > ? THEN 1 END),
		       COUNT(CASE WHEN approval_status = 'pending' THEN 1 END)
		  FROM hosts WHERE project_id = ? AND archived_at IS NULL`+reached,
		slices.Concat([]any{online, online}, waiting, gone, []any{projectID}, reachArgs)...,
	).Scan(&out.Approved, &out.Online, &out.Waiting, &out.RecentlyOffline, &out.Pending); err != nil {
		return nil, err
	}
	out.Offline = out.Approved - out.Online - out.Waiting
	var err error
	if out.RecentlyOffline > 0 {
		if out.RecentlyOfflineHosts, err = r.hostRefs(ctx, reach, away+`NOT IN (`+in+`) AND last_seen_at > ? ORDER BY last_seen_at, id`,
			projectID, o.Names, gone...); err != nil {
			return nil, err
		}
	}
	if out.Pending > 0 {
		if out.PendingHosts, err = r.hostRefs(ctx, reach, `
			approval_status = 'pending' ORDER BY first_seen_at, id`, projectID, o.Names); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// hostRefs names the first limit live hosts in reach of the project for which
// where, a constant condition with its ORDER BY, holds.
func (r *HostRepo) hostRefs(ctx context.Context, reach HostReach, where, projectID string, limit int, args ...any) ([]HostRef, error) {
	reached, reachArgs := reach.ofHosts()
	q := `SELECT id, hostname, primary_alias, last_seen_at FROM hosts WHERE project_id = ? AND archived_at IS NULL` + reached + ` AND ` + where + ` LIMIT ?` //nolint:gosec // G202: where is a constant of this file
	rows, err := r.db.QueryContext(ctx, q, append(append(append([]any{projectID}, reachArgs...), args...), limit)...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []HostRef{}
	for rows.Next() {
		var h HostRef
		var hostname, alias sql.NullString
		if err := rows.Scan(&h.ID, &hostname, &alias, &h.LastSeenAt); err != nil {
			return nil, err
		}
		h.Hostname, h.Alias = hostname.String, alias.String
		out = append(out, h)
	}
	return out, rows.Err()
}
