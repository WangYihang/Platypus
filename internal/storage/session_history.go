package storage

import (
	"context"
	"database/sql"
	"time"
)

// WayRow is one link of a host in the past: when, and by which way.
type WayRow struct {
	HostID string
	// Via is the host that it went through, "" if none; nil in rows that are
	// older than this record.
	Via     *string
	Why     string // one of link.Left…, "" if not said
	EndedBy string // one of EndedBy…
	RTTMS   *int64
	Better  *BetterWay // nil if not said
	Start   time.Time
	End     *time.Time // nil while it is up
}

const wayCols = `s.host_id, s.via_host_id, s.why, s.ended_by, s.rtt_ms, s.connected_at, s.disconnected_at,
	s.was_rtt_ms, s.new_rtt_ms, s.was_load, s.new_load`

func scanWay(rows *sql.Rows) (w WayRow, err error) {
	var was, rtt, wasLoad, load *int64
	err = rows.Scan(&w.HostID, &w.Via, &w.Why, &w.EndedBy, &w.RTTMS, &w.Start, &w.End, &was, &rtt, &wasLoad, &load)
	if was != nil && rtt != nil && wasLoad != nil && load != nil {
		w.Better = &BetterWay{WasRTTMS: *was, RTTMS: *rtt, WasLoad: *wasLoad, Load: *load}
	}
	return w, err
}

// WaysAt returns the last link that each host in reach had begun before at.
func (r *SessionRepo) WaysAt(ctx context.Context, reach HostReach, projectID string, at time.Time) ([]WayRow, error) {
	reached, args := reach.ofRows("s")
	return relayRows(ctx, r.db, scanWay, `
		SELECT `+wayCols+` FROM hosts h JOIN sessions s ON s.id = (
		       SELECT l.id FROM sessions l WHERE l.host_id = h.id AND l.project_id = h.project_id AND l.connected_at < ? ORDER BY l.connected_at DESC, l.id DESC LIMIT 1)
		 WHERE h.project_id = ? AND h.archived_at IS NULL`+reached+` ORDER BY s.host_id`,
		append([]any{at.UTC(), projectID}, args...)...)
}

// MaxWaysOfHost is how many links of one host are told: one that connects
// again and again must not hide the others.
const MaxWaysOfHost = 200

// WaysBetween returns the links of the hosts in reach that began from from to
// to, at most limit of them, in the order in which they began. Of each host
// there are the newest, one more than MaxWaysOfHost if it had more.
func (r *SessionRepo) WaysBetween(ctx context.Context, reach HostReach, projectID string, from, to time.Time, limit int) ([]WayRow, error) {
	q, args := waysBetween(wayCols, reach, projectID, from, to)
	return relayRows(ctx, r.db, scanWay, q+` ORDER BY s.connected_at, s.id LIMIT ?`, append(args, limit)...)
}

// waysBetween selects cols of the links s. Since when those of each host are
// told comes first and once, so that they are found by the index of the host,
// however many there are; COALESCE keeps SQLite from that of the project.
func waysBetween(cols string, reach HostReach, projectID string, from, to time.Time) (string, []any) {
	reached, args := reach.ofHosts()
	from, to = from.UTC(), to.UTC()
	return `
		WITH since AS MATERIALIZED (
		     SELECT hosts.id, hosts.project_id, COALESCE((
		            SELECT l.connected_at FROM sessions l
		             WHERE l.host_id = hosts.id AND l.project_id = hosts.project_id AND l.connected_at >= ? AND l.connected_at < ?
		             ORDER BY l.connected_at DESC, l.id DESC LIMIT 1 OFFSET ?), ?) AS at
		       FROM hosts WHERE hosts.project_id = ? AND hosts.archived_at IS NULL` + reached + `)
		SELECT ` + cols + ` FROM since JOIN sessions s
		    ON s.host_id = since.id AND s.connected_at >= since.at AND s.connected_at < ? AND COALESCE(s.project_id, '') = since.project_id`,
		append(append([]any{from, to, MaxWaysOfHost, from, projectID}, args...), to)
}

// CountWays counts what WaysBetween would return without a limit, for each of
// steps parts of the time.
func (r *SessionRepo) CountWays(ctx context.Context, reach HostReach, projectID string, from, to time.Time, steps int) ([]int, error) {
	q, args := waysBetween(`s.connected_at`, reach, projectID, from, to)
	rows, err := r.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := make([]int, steps)
	for rows.Next() {
		var at time.Time
		if err := rows.Scan(&at); err != nil {
			return nil, err
		}
		i := int(float64(at.Sub(from)) / float64(to.Sub(from)) * float64(steps))
		out[min(max(i, 0), steps-1)]++
	}
	return out, rows.Err()
}

// WaitingSince returns the hosts in reach whose last link was ended by the
// server as it stopped, and when the first host in reach was back after that:
// nil if none is. A host whose agent is connected does not wait, though a
// database without room could not take its new link.
//
// Hosts with an open link are left out first. They are nearly all, and the
// last link of each would be looked up, for every list of hosts that is shown.
func (r *SessionRepo) WaitingSince(ctx context.Context, reach HostReach, projectID string) (map[string]*time.Time, error) {
	first, args := reach.ofRows("b")
	reached, more := reach.ofRows("s")
	type waiting struct {
		host string
		back *time.Time
	}
	rows, err := relayRows(ctx, r.db, func(rows *sql.Rows) (w waiting, err error) {
		err = rows.Scan(&w.host, &w.back)
		return w, err
	}, waitingSinceQuery(first, r.of.heard(ctx).sql("h"), reached),
		append(append(args, projectID), more...)...)
	if err != nil {
		return nil, err
	}
	out := map[string]*time.Time{}
	for _, w := range rows {
		out[w.host] = w.back
	}
	return out, nil
}

// waitingSinceQuery is written so that PostgreSQL has no way to compare each host
// with each link. It did, for 46 s with 5,000 hosts: right after the stop its
// statistics still say that no link has ended, and any way seems cheap. So
// s.host_id = h.id is there, though it follows from the rest, and NOT IN, for
// which the open links are read once.
func waitingSinceQuery(first, heard, reached string) string {
	return `
		SELECT s.host_id, (SELECT b.connected_at FROM sessions b
		        WHERE b.project_id = s.project_id AND b.connected_at >= s.disconnected_at` + first + ` ORDER BY b.connected_at LIMIT 1)
		  FROM hosts h JOIN sessions s ON s.host_id = h.id AND s.id = (
		       SELECT l.id FROM sessions l WHERE l.host_id = h.id AND l.project_id = h.project_id ORDER BY l.connected_at DESC, l.id DESC LIMIT 1)
		 WHERE h.project_id = ? AND h.archived_at IS NULL AND s.disconnected_at IS NOT NULL AND s.ended_by = '` + EndedByServer + `'
		   AND h.id NOT IN (SELECT o.host_id FROM sessions o WHERE o.disconnected_at IS NULL)
		   AND NOT ` + heard + reached
}
