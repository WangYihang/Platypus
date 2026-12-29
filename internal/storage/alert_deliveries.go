package storage

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

// AlertDelivery is a message to a channel, as one alert sees it.
type AlertDelivery struct {
	// ID is "" while the notice waits for its message.
	ID          string
	ChannelID   string
	ChannelName string
	// OfServer is whether the channel is one of the server.
	OfServer bool
	Event    string
	State    string
	Attempts int
	// NextAttemptAt is when it is sent, at the earliest, while it is
	// pending.
	NextAttemptAt int64
	Error         string
	FinishedAt    int64
}

// Each time an alert opens anew for a channel is a round: one "opened"
// and, once the alert has stayed resolved, one "resolved". What noteHolder tells
// has rounds of its own.

// channelsOfAlerts joins the channels c that are told of alert a: those of its
// rule, and those of the server that want its severity.
const channelsOfAlerts = ` JOIN alert_channels c ON c.enabled = 1 AND (
	c.id IN (SELECT r.channel_id FROM alert_rule_channels r WHERE r.rule_id = a.rule_id)
	OR (c.project_id IS NULL AND c.least_severity <> '' AND CASE a.severity` + severityOrder + ` <= CASE c.least_severity` + severityOrder + `))`

// severityOrder ends a CASE of a severity: 0 for the worst.
const severityOrder = ` WHEN 'critical' THEN 0 WHEN 'high' THEN 1 WHEN 'medium' THEN 2 WHEN 'low' THEN 3 ELSE 4 END`

// noteOpened tells its channels about each new alert.
func noteOpened(ctx context.Context, tx *sql.Tx, alertIDs []string, ms int64) error {
	in, args := inList(alertIDs)
	//nolint:gosec // G202: placeholders only
	_, err := tx.ExecContext(ctx, `INSERT INTO alert_notices (alert_id, event, channel_id, round, due_at)
		SELECT a.id, '`+AlertEventOpened+`', c.id, 1, CAST(? AS BIGINT) FROM alerts a`+channelsOfAlerts+`
		 WHERE a.id IN (`+in+`)`, append([]any{ms}, args...)...)
	return err
}

// noteResolved tells the channels that heard of an alert that it is over,
// after resolvedDelay. It runs before the alerts that match where are
// resolved.
func noteResolved(ctx context.Context, tx *sql.Tx, where string, args []any, ms int64) error {
	//nolint:gosec // G202: constant fragments, values bound
	_, err := tx.ExecContext(ctx, `INSERT INTO alert_notices (alert_id, event, channel_id, round, due_at)
		SELECT alerts.id, '`+AlertEventResolved+`', n.channel_id, MAX(n.round), CAST(? AS BIGINT)
		  FROM alerts JOIN alert_notices n ON n.alert_id = alerts.id AND n.event = '`+AlertEventOpened+`'
		  JOIN alert_channels c ON c.id = n.channel_id AND c.enabled = 1
		 WHERE `+where+` GROUP BY alerts.id, n.channel_id ON CONFLICT DO NOTHING`,
		append([]any{ms + resolvedDelay.Milliseconds()}, args...)...)
	return err
}

// noteReopened takes back that an alert is over. A channel that may have
// heard it is told that the alert is open again. So is a channel that was
// added to the rule since.
func noteReopened(ctx context.Context, tx *sql.Tx, alertID string, ms int64) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM alert_notices WHERE alert_id = ? AND event = '`+AlertEventResolved+`' AND delivery_id IS NULL`, alertID); err != nil {
		return err
	}
	// Not where the last "opened" still holds: nothing told since that the
	// alert is over.
	if _, err := tx.ExecContext(ctx, `INSERT INTO alert_notices (alert_id, event, channel_id, round, due_at)
		SELECT a.id, '`+AlertEventOpened+`', c.id, 1 + COALESCE((SELECT MAX(n.round) FROM alert_notices n WHERE n.alert_id = a.id AND n.channel_id = c.id), 0), CAST(? AS BIGINT)
		  FROM alerts a`+channelsOfAlerts+`
		 WHERE a.id = ? AND NOT EXISTS (
		       SELECT 1 FROM alert_notices o WHERE o.alert_id = a.id AND o.channel_id = c.id AND o.event = '`+AlertEventOpened+`' AND NOT EXISTS (
		              SELECT 1 FROM alert_notices x WHERE x.alert_id = a.id AND x.channel_id = c.id AND x.event = '`+AlertEventResolved+`' AND x.round >= o.round))`,
		ms, alertID); err != nil {
		return err
	}
	// "resolved" in a message that did not arrive must not be tried again:
	// it would come after the new "opened".
	return dropUnsent(ctx, tx, []string{alertID}, AlertEventResolved)
}

// dropUnsent forgets an event of these alerts where it has not arrived, and the
// messages that had nothing else.
func dropUnsent(ctx context.Context, tx *sql.Tx, alertIDs []string, event string) error {
	in, args := inList(alertIDs)
	where := ` WHERE event = '` + event + `' AND alert_id IN (` + in + `) AND (delivery_id IS NULL
		OR delivery_id IN (SELECT id FROM alert_deliveries WHERE state <> '` + DeliverySent + `'))`
	//nolint:gosec // G202: constant fragments, values bound
	rows, err := tx.QueryContext(ctx, `SELECT DISTINCT delivery_id FROM alert_notices`+where+` AND delivery_id IS NOT NULL`, args...)
	if err != nil {
		return err
	}
	deliveries, err := scanStrings(rows)
	if err != nil {
		return err
	}
	//nolint:gosec // G202: constant fragments, values bound
	if _, err := tx.ExecContext(ctx, `DELETE FROM alert_notices`+where, args...); err != nil || len(deliveries) == 0 {
		return err
	}
	in, args = inList(deliveries)
	//nolint:gosec // G202: placeholders only
	_, err = tx.ExecContext(ctx, `DELETE FROM alert_deliveries WHERE id IN (`+in+`) AND NOT EXISTS (
		SELECT 1 FROM alert_notices n WHERE n.delivery_id = alert_deliveries.id) AND NOT EXISTS (
		SELECT 1 FROM host_notices h WHERE h.delivery_id = alert_deliveries.id) AND NOT EXISTS (
		SELECT 1 FROM event_notices e WHERE e.delivery_id = alert_deliveries.id)`, args...)
	return err
}

// ---------- sending ----------

// DueChannels returns the channels that have something to send now.
func (r *AlertsRepo) DueChannels(ctx context.Context, now time.Time) ([]string, error) {
	ms := now.UnixMilli()
	q, args := `SELECT id FROM alert_channels w WHERE enabled = 1 AND next_send_at <= ? AND (`, []any{ms}
	for _, table := range noticeTables {
		//nolint:gosec // G202: constant fragments, values bound
		q += `EXISTS (SELECT 1 FROM ` + table + ` WHERE ` + table + `.channel_id = w.id AND ` + noticeDue(table) + `) OR `
		args = append(args, dueArgs(table, ms)...)
	}
	q += `EXISTS (SELECT 1 FROM alert_deliveries d WHERE d.channel_id = w.id AND d.state = '` + DeliveryPending + `' AND d.next_attempt_at <= ?))`
	rows, err := r.db.QueryContext(ctx, q, append(args, ms)...)
	if err != nil {
		return nil, fmt.Errorf("alert_channels: due: %w", err)
	}
	return scanStrings(rows)
}

// ClaimDelivery puts what is due for a channel into one message and returns
// it, "" for none: the least tried first, so that news does not wait for what
// failed. The attempt counts from here, so a server that stops while sending
// does not try for ever, and a second one finds nothing. The next message
// waits for spacing. When there are too many mails it claims nothing and
// returns a MailLimitError.
func (r *AlertsRepo) ClaimDelivery(ctx context.Context, channelID string, spacing time.Duration, mails *Mails, now time.Time) (string, error) {
	id, err := uuid.NewV7()
	if err != nil {
		return "", err
	}
	ms := now.UnixMilli()
	claimed := ""
	err = r.inTx(ctx, "claim delivery", func(tx *sql.Tx) error {
		n, err := execCount(ctx, tx, `UPDATE alert_channels SET next_send_at = ? WHERE id = ? AND enabled = 1 AND next_send_at <= ?`,
			ms+spacing.Milliseconds(), channelID, ms)
		if err != nil || n == 0 {
			return err
		}
		if err := bundleNotices(ctx, tx, channelID, id.String(), ms); err != nil {
			return err
		}
		var attempts int
		err = tx.QueryRowContext(ctx, `SELECT id, attempts FROM alert_deliveries
			WHERE channel_id = ? AND state = '`+DeliveryPending+`' AND next_attempt_at <= ? ORDER BY attempts, created_at, id LIMIT 1`,
			channelID, ms).Scan(&claimed, &attempts)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		next := now.Add(deliveryRetries[min(attempts, len(deliveryRetries)-1)])
		if _, err = tx.ExecContext(ctx, `UPDATE alert_deliveries SET attempts = attempts + 1, next_attempt_at = ? WHERE id = ?`, next.UnixMilli(), claimed); err != nil || mails == nil {
			return err
		}
		return reserveFor(ctx, tx, channelID, claimed, *mails, now)
	})
	if err != nil {
		return "", err
	}
	return claimed, nil
}

// reserveFor counts the mails of a delivery. One about accounts and rights has a
// share of its own.
func reserveFor(ctx context.Context, tx *sql.Tx, channelID, deliveryID string, mails Mails, now time.Time) error {
	var accounts bool
	err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM event_notices WHERE delivery_id = ? AND event LIKE 'account.%')`, deliveryID).Scan(&accounts)
	if err != nil {
		return err
	}
	if accounts {
		return reserveAccountMails(ctx, tx, channelID, mails, now)
	}
	return reserveMails(ctx, tx, mails, now)
}

// noticeTables have what waits to join a message.
var noticeTables = []string{"alert_notices", "host_notices", "event_notices"}

func bundleNotices(ctx context.Context, tx *sql.Tx, channelID, deliveryID string, ms int64) error {
	if err := dropMuted(ctx, tx, channelID, ms); err != nil {
		return err
	}
	var waiting []string
	args := []any{deliveryID, channelID, ms, ms}
	of := func(table string) (string, []any) {
		return ` WHERE ` + table + `.channel_id = ? AND ` + noticeDue(table), append([]any{channelID}, dueArgs(table, ms)...)
	}
	for _, table := range noticeTables {
		where, a := of(table)
		waiting, args = append(waiting, `EXISTS (SELECT 1 FROM `+table+where+`)`), append(args, a...)
	}
	//nolint:gosec // G202: constant fragments, values bound
	n, err := execCount(ctx, tx, `INSERT INTO alert_deliveries (id, channel_id, state, next_attempt_at, created_at)
		SELECT ?, ?, '`+DeliveryPending+`', ?, ? WHERE `+strings.Join(waiting, ` OR `), args...)
	if err != nil || n == 0 {
		return err
	}
	for _, table := range []string{"alert_notices", "host_notices"} {
		where, args := of(table)
		//nolint:gosec // G202: constant fragments, values bound
		if _, err := tx.ExecContext(ctx, `UPDATE `+table+` SET delivery_id = ?`+where, append([]any{deliveryID}, args...)...); err != nil {
			return err
		}
	}
	where, args := of("event_notices")
	//nolint:gosec // G202: constant fragments, values bound
	_, err = tx.ExecContext(ctx, `UPDATE event_notices SET delivery_id = ? WHERE channel_id = ? AND id IN (
		SELECT id FROM event_notices`+where+` ORDER BY CASE WHEN event LIKE 'account.%' THEN 0 ELSE 1 END, at, id LIMIT ?)`, append(append([]any{deliveryID, channelID}, args...), maxMessageEvents)...)
	return err
}

// NoticedAlert is an alert in a message.
type NoticedAlert struct {
	Event string
	// TakenByName is the name of whoever has it now. One with an @ is left
	// out, because it may be an address.
	TakenByName string
	*Alert
}

const (
	takenByName = `COALESCE((SELECT u.username FROM users u WHERE u.id = alerts.taken_by AND u.username NOT LIKE '%@%'), '')`
	worstFirst  = `CASE severity` + severityOrder
)

// DeliveryAlerts returns up to limit alerts of a message, what opened
// before the rest and the worst first, and counts all by event.
func (r *AlertsRepo) DeliveryAlerts(ctx context.Context, deliveryID string, limit int) ([]NoticedAlert, map[string]int, error) {
	total := map[string]int{}
	rows, err := r.db.QueryContext(ctx, `SELECT event, COUNT(*) FROM alert_notices WHERE delivery_id = ? GROUP BY event`, deliveryID)
	if err != nil {
		return nil, nil, fmt.Errorf("alert_notices: count: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var event string
		var n int
		if err := rows.Scan(&event, &n); err != nil {
			return nil, nil, err
		}
		total[event] = n
	}
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	listed, err := r.db.QueryContext(ctx, `SELECT `+alertCols+`, event,
			`+takenByName+` FROM alerts JOIN (
			SELECT alert_id, event FROM alert_notices WHERE delivery_id = ?) n ON n.alert_id = alerts.id
		ORDER BY event, `+worstFirst+`, hostname, id
		LIMIT ?`, deliveryID, limit)
	if err != nil {
		return nil, nil, fmt.Errorf("alert_notices: list: %w", err)
	}
	defer func() { _ = listed.Close() }()
	var out []NoticedAlert
	for listed.Next() {
		var n NoticedAlert
		if n.Alert, err = scanAlert(listed, &n.Event, &n.TakenByName); err != nil {
			return nil, nil, err
		}
		out = append(out, n)
	}
	return out, total, listed.Err()
}

// DeliveryResult is how an attempt went.
type DeliveryResult struct {
	// Error is "" when the message arrived.
	Error string
	// Retry: it may work later.
	Retry bool
	// Wait is how long the receiver asks to be left alone.
	Wait time.Duration
}

// FinishAttempt stores how sending a claimed delivery went. A message
// that arrived has those that wait for another attempt follow soon.
func (r *AlertsRepo) FinishAttempt(ctx context.Context, channelID, deliveryID string, res DeliveryResult, now time.Time) error {
	ms := now.UnixMilli()
	return r.inTx(ctx, "finish attempt", func(tx *sql.Tx) error {
		if err := noteChannelResult(ctx, tx, channelID, res.Error, ms); err != nil {
			return err
		}
		if res.Error == "" {
			if _, err := tx.ExecContext(ctx, `UPDATE alert_deliveries SET state = '`+DeliverySent+`', finished_at = ?, error = ''
				WHERE id = ?`, ms, deliveryID); err != nil {
				return err
			}
			_, err := tx.ExecContext(ctx, `UPDATE alert_deliveries SET next_attempt_at = ? WHERE channel_id = ? AND state = '`+DeliveryPending+`'
				AND next_attempt_at > ?`, ms, channelID, ms)
			return err
		}
		// One that was given up meanwhile stays so.
		const pending = ` WHERE id = ? AND state = '` + DeliveryPending + `'`
		if _, err := tx.ExecContext(ctx, `UPDATE alert_deliveries SET error = ?`+pending, res.Error, deliveryID); err != nil {
			return err
		}
		if err := holdChannel(ctx, tx, channelID, now.Add(res.Wait).UnixMilli()); err != nil {
			return err
		}
		last := DeliveryAttempts
		if !res.Retry {
			last = 0
		}
		_, err := tx.ExecContext(ctx, `UPDATE alert_deliveries SET state = '`+DeliveryFailed+`', finished_at = ?`+pending+` AND attempts >= ?`,
			ms, deliveryID, last)
		return err
	})
}

// holdChannel sends nothing to a channel before until.
func holdChannel(ctx context.Context, tx *sql.Tx, id string, until int64) error {
	_, err := tx.ExecContext(ctx, `UPDATE alert_channels SET next_send_at = ? WHERE id = ? AND next_send_at < ?`, until, id, until)
	return err
}

// NoteChannelResult stores how a message to a channel went that is no
// delivery, a test. reason is "" when it arrived.
func (r *AlertsRepo) NoteChannelResult(ctx context.Context, id, reason string, now time.Time) error {
	return r.inTx(ctx, "channel result", func(tx *sql.Tx) error { return noteChannelResult(ctx, tx, id, reason, now.UnixMilli()) })
}

func noteChannelResult(ctx context.Context, tx *sql.Tx, id, reason string, ms int64) error {
	q, args := `last_ok_at = ?, failing_since = 0`, []any{reason, ms, id}
	if reason != "" {
		q, args = `last_error_at = ?, failing_since = CASE WHEN last_error = '' THEN ? ELSE failing_since END`, []any{reason, ms, ms, id}
	}
	_, err := tx.ExecContext(ctx, `UPDATE alert_channels SET last_error = ?, `+q+` WHERE id = ?`, args...) //nolint:gosec // G202: literal clauses
	return err
}

// ChannelHealth is how sending to a channel goes.
type ChannelHealth struct {
	ID string
	// ProjectID is "" for a channel of the server, as are the slug and the
	// name of the project.
	ProjectID, ProjectSlug, ProjectName string
	Name                                string
	// LastOKAt is 0 when nothing arrived yet.
	LastOKAt  int64
	LastError string
	// FailingSince is 0 when it is not known.
	FailingSince int64
	// Unsent are the messages since LastOKAt that did not arrive.
	Unsent int
}

// ChannelsHealth returns how sending goes to all channels that are switched on.
func (r *AlertsRepo) ChannelsHealth(ctx context.Context) ([]ChannelHealth, error) {
	return queryRows(ctx, r.db, `SELECT c.id, COALESCE(c.project_id, ''), COALESCE(p.slug, ''), COALESCE(p.name, ''), c.name, c.last_ok_at, c.last_error, c.failing_since,
			CASE WHEN c.last_error = '' THEN 0 ELSE (SELECT COUNT(*) FROM alert_deliveries d WHERE d.channel_id = c.id
				AND d.created_at > c.last_ok_at AND (d.state = '`+DeliveryFailed+`' OR d.state = '`+DeliveryPending+`' AND d.attempts > 0)) END
		FROM alert_channels c LEFT JOIN projects p ON p.id = c.project_id WHERE c.enabled = 1 ORDER BY c.created_at, c.id`, nil, 0, func(s rowScanner) (ChannelHealth, error) {
		var h ChannelHealth
		err := s.Scan(&h.ID, &h.ProjectID, &h.ProjectSlug, &h.ProjectName, &h.Name, &h.LastOKAt, &h.LastError, &h.FailingSince, &h.Unsent)
		return h, err
	})
}

// Delivery returns the project, "" for the server, and the channel of a delivery and its
// state, or ErrNotFound.
func (r *AlertsRepo) Delivery(ctx context.Context, id string) (projectID string, d *AlertDelivery, err error) {
	d = &AlertDelivery{ID: id}
	err = r.db.QueryRowContext(ctx, `SELECT COALESCE(w.project_id, ''), w.id, w.name, d.state FROM alert_deliveries d JOIN alert_channels w ON w.id = d.channel_id
		WHERE d.id = ?`, id).Scan(&projectID, &d.ChannelID, &d.ChannelName, &d.State)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil, ErrNotFound
	}
	if err != nil {
		return "", nil, fmt.Errorf("alert_deliveries: get: %w", err)
	}
	return projectID, d, nil
}

// RetryDelivery has a failed message sent again, with all its attempts.
// It is ErrNotFound when it has not failed or its channel is off.
func (r *AlertsRepo) RetryDelivery(ctx context.Context, id string, now time.Time) error {
	res, err := r.db.ExecContext(ctx, `UPDATE alert_deliveries SET state = '`+DeliveryPending+`', attempts = 0, next_attempt_at = ?, finished_at = NULL
		WHERE id = ? AND state = '`+DeliveryFailed+`' AND channel_id IN (SELECT id FROM alert_channels WHERE enabled = 1)`, now.UnixMilli(), id)
	if err != nil {
		return fmt.Errorf("alert_deliveries: retry: %w", err)
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return cmp.Or(err, ErrNotFound)
	}
	return nil
}

// AlertDeliveries returns the last limit things the channels were told, or
// will be, about an alert, the latest first, and counts all of them.
func (r *AlertsRepo) AlertDeliveries(ctx context.Context, alertID string, limit int) (out []AlertDelivery, total int, err error) {
	rows, err := r.db.QueryContext(ctx, `SELECT COALESCE(d.id, ''), w.id, w.name, w.project_id IS NULL, n.event, COALESCE(d.state, '`+DeliveryPending+`'),
			COALESCE(d.attempts, 0), COALESCE(d.next_attempt_at, n.due_at), COALESCE(d.error, ''), COALESCE(d.finished_at, 0), COUNT(*) OVER ()
		FROM alert_notices n JOIN alert_channels w ON w.id = n.channel_id LEFT JOIN alert_deliveries d ON d.id = n.delivery_id
		WHERE n.alert_id = ? ORDER BY n.due_at DESC, n.round DESC, n.event DESC, w.created_at, w.id LIMIT ?`, alertID, limit)
	if err != nil {
		return nil, 0, fmt.Errorf("alert_deliveries: of an alert: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var d AlertDelivery
		if err := rows.Scan(&d.ID, &d.ChannelID, &d.ChannelName, &d.OfServer, &d.Event, &d.State, &d.Attempts, &d.NextAttemptAt, &d.Error, &d.FinishedAt, &total); err != nil {
			return nil, 0, err
		}
		out = append(out, d)
	}
	return out, total, rows.Err()
}

// DeleteDeliveriesOlderThan deletes the messages that ended before cutoff
// and whose alerts are all deleted, so also those about hosts only.
func (r *AlertsRepo) DeleteDeliveriesOlderThan(ctx context.Context, cutoff time.Time) (int64, error) {
	return deleteWhere(ctx, r.db, "alert_deliveries",
		`finished_at < ? AND NOT EXISTS (SELECT 1 FROM alert_notices n WHERE n.delivery_id = alert_deliveries.id)`, []any{cutoff.UnixMilli()}, 0)
}
