package storage

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

// Hosts that go online or offline, told to the channels that want to
// know. They join the messages about alerts.

// A channel is told of a host hostNoticesFree times within
// hostNoticesWindow; what comes after waits, and is one notice with the
// latest state. So a host that flaps does not flood it.
const (
	hostNoticesFree   = 2
	hostNoticesWindow = 10 * time.Minute
)

// HostChange is a host whose state is not the one in host_presence.
type HostChange struct {
	ID        string
	ProjectID string
	Name      string
	Online    bool
	// Quiet: the host was archived or is not approved. Nobody is told.
	Quiet      bool
	LastSeenAt time.Time
}

// HostChanges returns up to limit hosts after the id after that went
// online or offline since they were last recorded. Seen at seenFrom or
// later is online.
func (r *AlertsRepo) HostChanges(ctx context.Context, seenFrom time.Time, after string, limit int) ([]HostChange, error) {
	const there = `(h.archived_at IS NULL AND h.approval_status = 'approved')`
	rows, err := r.db.QueryContext(ctx, `SELECT h.id, h.project_id, COALESCE(NULLIF(h.primary_alias, ''), h.hostname, ''), h.last_seen_at,
			CASE WHEN `+there+` THEN 0 ELSE 1 END, CASE WHEN COALESCE(p.online, 0) = 0 THEN 1 ELSE 0 END
		FROM hosts h LEFT JOIN host_presence p ON p.host_id = h.id
		WHERE h.id > ? AND ((COALESCE(p.online, 0) = 0 AND `+there+` AND h.last_seen_at >= ?)
		    OR (p.online = 1 AND (NOT `+there+` OR h.last_seen_at < ?)))
		ORDER BY h.id LIMIT ?`, after, seenFrom.UTC(), seenFrom.UTC(), limit)
	if err != nil {
		return nil, fmt.Errorf("host_presence: changes: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []HostChange
	for rows.Next() {
		var h HostChange
		if err := rows.Scan(&h.ID, &h.ProjectID, &h.Name, &h.LastSeenAt, &h.Quiet, &h.Online); err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

// NoteHostChanges records the states and writes a notice for each channel
// that wants to know, in one transaction. What another server recorded
// meanwhile is left out.
func (r *AlertsRepo) NoteHostChanges(ctx context.Context, changes []HostChange, now time.Time) error {
	return r.inTx(ctx, "host changes", func(tx *sql.Tx) error {
		channels := map[string][]string{} // by project
		for _, h := range changes {
			if err := noteHostChange(ctx, tx, h, channels, now); err != nil {
				return err
			}
		}
		return nil
	})
}

func noteHostChange(ctx context.Context, tx *sql.Tx, h HostChange, channels map[string][]string, now time.Time) error {
	changed, err := recordPresence(ctx, tx, h, now)
	if err != nil || !changed || h.Quiet {
		return err
	}
	ids, known := channels[h.ProjectID]
	if !known {
		if ids, err = hostEventChannels(ctx, tx, h.ProjectID); err != nil {
			return err
		}
		channels[h.ProjectID] = ids
	}
	for _, id := range ids {
		if err := noteHost(ctx, tx, id, h, now); err != nil {
			return err
		}
	}
	return nil
}

// recordPresence stores the state of h and reports whether it was another
// one. It does nothing for a host that was deleted.
func recordPresence(ctx context.Context, tx *sql.Tx, h HostChange, now time.Time) (bool, error) {
	n, err := execCount(ctx, tx, `INSERT INTO host_presence (host_id, online, changed_at) SELECT id, CAST(? AS BIGINT), CAST(? AS BIGINT) FROM hosts WHERE id = ?
		ON CONFLICT (host_id) DO UPDATE SET online = excluded.online, changed_at = excluded.changed_at
		WHERE host_presence.online <> excluded.online`, boolInt(h.Online), now.UnixMilli(), h.ID)
	if err == nil && n > 0 && !h.Online {
		err = keepBefore(ctx, tx, h.ID)
	}
	return n > 0, err
}

func hostEventChannels(ctx context.Context, tx *sql.Tx, projectID string) ([]string, error) {
	rows, err := tx.QueryContext(ctx, `SELECT id FROM alert_channels WHERE (project_id = ? OR project_id IS NULL) AND enabled = 1 AND host_events = 1`, projectID)
	if err != nil {
		return nil, err
	}
	return scanStrings(rows)
}

// noteHost tells a channel of h with its next message. A notice that
// still waits is replaced, and keeps its turn.
func noteHost(ctx context.Context, tx *sql.Tx, channelID string, h HostChange, now time.Time) error {
	at := now
	if !h.Online {
		at = h.LastSeenAt
	}
	var told int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM host_notices WHERE channel_id = ? AND host_id = ? AND noted_at > ? AND delivery_id IS NOT NULL`,
		channelID, h.ID, now.Add(-hostNoticesWindow).UnixMilli()).Scan(&told); err != nil {
		return err
	}
	due := now
	if told >= hostNoticesFree {
		due = now.Add(hostNoticesWindow)
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO host_notices (channel_id, host_id, hostname, online, at, noted_at, due_at) VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (channel_id, host_id) WHERE delivery_id IS NULL
		DO UPDATE SET hostname = excluded.hostname, online = excluded.online, at = excluded.at, noted_at = excluded.noted_at`,
		channelID, h.ID, h.Name, boolInt(h.Online), at.UnixMilli(), now.UnixMilli(), due.UnixMilli())
	return err
}

// NoticedHost is a host in a message.
type NoticedHost struct {
	ID string
	// ProjectID is "" once the host is deleted.
	ProjectID string
	Name      string
	Online    bool
	// At is since when, in Unix milliseconds: the last contact of a host
	// that is offline.
	At int64
	// ChangedAt is when the host's state became another one than Online, 0
	// while it holds.
	ChangedAt int64
}

// HostCounts are the hosts of a message.
type HostCounts struct {
	Online  int
	Offline int
}

// DeliveryHosts returns up to limit hosts of a message, those that went
// offline first, and counts all.
func (r *AlertsRepo) DeliveryHosts(ctx context.Context, deliveryID string, limit int) ([]NoticedHost, HostCounts, error) {
	var n HostCounts
	if err := r.db.QueryRowContext(ctx, `SELECT COALESCE(SUM(online), 0), COALESCE(SUM(1 - online), 0) FROM host_notices WHERE delivery_id = ?`,
		deliveryID).Scan(&n.Online, &n.Offline); err != nil {
		return nil, n, fmt.Errorf("host_notices: count: %w", err)
	}
	if n == (HostCounts{}) {
		return nil, n, nil
	}
	rows, err := r.db.QueryContext(ctx, `SELECT n.host_id, COALESCE(h.project_id, ''), n.hostname, n.online, n.at, CASE WHEN p.online <> n.online THEN p.changed_at ELSE 0 END
		FROM host_notices n LEFT JOIN host_presence p ON p.host_id = n.host_id LEFT JOIN hosts h ON h.id = n.host_id
		WHERE n.delivery_id = ? ORDER BY n.online, n.hostname, n.host_id LIMIT ?`, deliveryID, limit)
	if err != nil {
		return nil, n, fmt.Errorf("host_notices: list: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []NoticedHost
	for rows.Next() {
		var h NoticedHost
		if err := rows.Scan(&h.ID, &h.ProjectID, &h.Name, &h.Online, &h.At, &h.ChangedAt); err != nil {
			return nil, n, err
		}
		out = append(out, h)
	}
	return out, n, rows.Err()
}

// ChannelDelivery is a message to a channel, with how much it tells.
type ChannelDelivery struct {
	AlertDelivery
	CreatedAt int64
	Opened    int
	Resolved  int
	Taken     int
	Released  int
	Hosts     HostCounts
	Events    int
	// Summary: it is a weekly summary, which tells nothing else.
	Summary bool
}

// ChannelDeliveries returns one page of a channel's messages, the latest
// first.
func (r *AlertsRepo) ChannelDeliveries(ctx context.Context, channelID string, page PageOpts) ([]*ChannelDelivery, string, error) {
	by := listOrder{name: "created", expr: "created_at", desc: true, parse: anyKey(keyInt)}
	const alerts, hosts = `(SELECT COUNT(*) FROM alert_notices n WHERE n.delivery_id = alert_deliveries.id AND n.event = `,
		`(SELECT COUNT(*) FROM host_notices h WHERE h.delivery_id = alert_deliveries.id AND h.online = `
	q, args := `SELECT id, channel_id, state, attempts, next_attempt_at, error, COALESCE(finished_at, 0), created_at,
		`+alerts+`'`+AlertEventOpened+`'), `+alerts+`'`+AlertEventResolved+`'), `+alerts+`'`+AlertEventTaken+`'), `+alerts+`'`+AlertEventReleased+`'),
		`+hosts+`1), `+hosts+`0),
		(SELECT COUNT(*) FROM event_notices e WHERE e.delivery_id = alert_deliveries.id), CASE WHEN summary = '' THEN 0 ELSE 1 END
		FROM alert_deliveries WHERE channel_id = ?`, []any{channelID}
	after, afterArgs, err := by.after(page.Cursor)
	if err != nil {
		return nil, "", err
	}
	if after != "" {
		q += ` AND ` + after
		args = append(args, afterArgs...)
	}
	out, next, err := queryPage(ctx, r.db, q+by.sql(), args, page.Size(), func(s rowScanner) (*ChannelDelivery, error) {
		d := &ChannelDelivery{}
		return d, s.Scan(&d.ID, &d.ChannelID, &d.State, &d.Attempts, &d.NextAttemptAt, &d.Error, &d.FinishedAt, &d.CreatedAt,
			&d.Opened, &d.Resolved, &d.Taken, &d.Released, &d.Hosts.Online, &d.Hosts.Offline, &d.Events, &d.Summary)
	}, func(d *ChannelDelivery) []string { return by.cursor(intKey(d.CreatedAt), d.ID) })
	if err != nil {
		return nil, "", fmt.Errorf("alert_deliveries: of a channel: %w", err)
	}
	return out, next, nil
}

// UnsentMessages is what the messages of a channel that did not arrive, or not
// yet, tell of.
type UnsentMessages struct {
	Alerts, Hosts, Summary bool
	Events                 []string
}

// Unsent returns what a channel has not sent, and could send again.
func (r *AlertsRepo) Unsent(ctx context.Context, channelID string) (UnsentMessages, error) {
	var out UnsentMessages
	var events string
	const unsent = ` FROM alert_deliveries d WHERE d.channel_id = ? AND d.state <> '` + DeliverySent + `'`
	const of = `n WHERE n.delivery_id IN (SELECT d.id` + unsent + `)`
	err := r.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM alert_notices `+of+`), EXISTS (SELECT 1 FROM host_notices `+of+`),
		EXISTS (SELECT 1`+unsent+` AND d.summary <> ''), COALESCE((SELECT string_agg(event, ',') FROM (SELECT DISTINCT n.event FROM event_notices `+of+`) e), '')`,
		channelID, channelID, channelID, channelID).Scan(&out.Alerts, &out.Hosts, &out.Summary, &events)
	if err != nil {
		return out, fmt.Errorf("alert_deliveries: not sent: %w", err)
	}
	out.Events = splitNames(events)
	return out, nil
}
