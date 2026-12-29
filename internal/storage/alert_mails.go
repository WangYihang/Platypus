package storage

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"time"
)

// Mails are N mails that a project wants to send. Limit is the most it may
// send in an hour of the clock.
type Mails struct {
	ProjectID string // "" for the server
	N, Limit  int
}

// MailLimitError says that a project may send no more mails before Until.
type MailLimitError struct {
	Until time.Time
	Limit int
}

func (e *MailLimitError) Error() string {
	return "alert_mails: limit reached until " + e.Until.UTC().Format(time.RFC3339)
}

// ReserveMails counts mails. When they are too many it counts none and
// returns a MailLimitError.
func (r *AlertsRepo) ReserveMails(ctx context.Context, mails Mails, now time.Time) error {
	return r.inTx(ctx, "reserve mails", func(tx *sql.Tx) error { return reserveMails(ctx, tx, mails, now) })
}

// reserveMails always lets the first mails of an hour through, so that a
// limit below N does not stop a channel for good.
func reserveMails(ctx context.Context, tx *sql.Tx, m Mails, now time.Time) error {
	hour := now.Unix() / 3600
	n, err := execCount(ctx, tx, `INSERT INTO alert_mails (project_id, hour, mails) VALUES (NULLIF(CAST(? AS TEXT), ''), ?, ?)
		ON CONFLICT ((COALESCE(project_id, ''))) DO UPDATE SET hour = excluded.hour,
			mails = CASE WHEN alert_mails.hour = excluded.hour THEN alert_mails.mails ELSE 0 END + excluded.mails
		WHERE alert_mails.hour <> excluded.hour OR alert_mails.mails + excluded.mails <= ?`, m.ProjectID, hour, m.N, m.Limit)
	if err == nil && n == 0 {
		return &MailLimitError{Until: time.Unix((hour+1)*3600, 0), Limit: m.Limit}
	}
	return err
}

// HoldChannel sends nothing to a channel before until and stores why, and
// since when that is so.
func (r *AlertsRepo) HoldChannel(ctx context.Context, id, reason string, until, since time.Time) error {
	if err := r.inTx(ctx, "hold channel", func(tx *sql.Tx) error { return holdChannel(ctx, tx, id, until.UnixMilli()) }); err != nil {
		return err
	}
	return r.NoteChannelResult(ctx, id, reason, since)
}

// mailSpacing is longer than a channel for mails waits between two of them. One
// that waits longer has reached the limit.
const mailSpacing = 6 * time.Minute

// endMailHold has a channel that waits for the limit of mails try again: what is
// new is about accounts, which have a share of their own.
func endMailHold(ctx context.Context, tx *sql.Tx, channelID string, now time.Time) error {
	_, err := tx.ExecContext(ctx, `UPDATE alert_channels SET next_send_at = ? WHERE id = ? AND kind = 'email' AND next_send_at > ?`,
		now.UnixMilli(), channelID, now.Add(mailSpacing).UnixMilli())
	return err
}

// DueSince returns when the oldest of what a message tells was due.
func (r *AlertsRepo) DueSince(ctx context.Context, deliveryID string) (time.Time, error) {
	var ms sql.NullInt64
	err := r.db.QueryRowContext(ctx, `SELECT MIN(due_at) FROM (SELECT due_at FROM alert_notices WHERE delivery_id = ?
		UNION ALL SELECT due_at FROM host_notices WHERE delivery_id = ?
		UNION ALL SELECT due_at FROM event_notices WHERE delivery_id = ?
		UNION ALL SELECT created_at FROM alert_deliveries WHERE id = ? AND summary <> '') n`, deliveryID, deliveryID, deliveryID, deliveryID).Scan(&ms)
	if err != nil {
		return time.Time{}, fmt.Errorf("alert_deliveries: due since: %w", err)
	}
	return time.UnixMilli(ms.Int64), nil
}

// ToldIn returns the latest messages, up to limit, in which the same
// channel told of the alerts that a message has more news of, the oldest
// first.
func (r *AlertsRepo) ToldIn(ctx context.Context, deliveryID string, limit int) ([]string, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT id FROM alert_deliveries WHERE state = '`+DeliverySent+`' AND id IN (
			SELECT o.delivery_id FROM alert_notices n JOIN alert_notices o ON o.alert_id = n.alert_id AND o.channel_id = n.channel_id
			WHERE n.delivery_id = ? AND n.event <> '`+AlertEventOpened+`' AND o.event = '`+AlertEventOpened+`')
		ORDER BY created_at DESC, id DESC LIMIT ?`, deliveryID, limit)
	if err != nil {
		return nil, fmt.Errorf("alert_deliveries: told in: %w", err)
	}
	ids, err := scanStrings(rows)
	slices.Reverse(ids)
	return ids, err
}
