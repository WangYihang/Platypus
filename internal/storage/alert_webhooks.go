package storage

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
)

// Formats of the messages of a webhook.
const (
	WebhookGeneric = "generic"
	WebhookSlack   = "slack"
	WebhookFeishu  = "feishu"
)

// What a webhook is told about an alert.
const (
	AlertEventOpened   = "opened"
	AlertEventResolved = "resolved"
)

// States of a delivery.
const (
	DeliveryPending = "pending"
	DeliverySent    = "sent"
	DeliveryFailed  = "failed"
)

// webhookSpacing is the least time between two messages to a webhook.
const webhookSpacing = 30 * time.Second

// deliveryRetries is how long after each attempt the next one follows,
// about 12 hours in all. The attempt after the last one is the last.
var deliveryRetries = [...]time.Duration{
	time.Minute, 5 * time.Minute, 15 * time.Minute, 45 * time.Minute, 2 * time.Hour, 4 * time.Hour, 5 * time.Hour,
}

// DeliveryAttempts is how often a message is sent before it failed.
const DeliveryAttempts = len(deliveryRetries) + 1

var (
	// ErrTooManyAlertWebhooks: the project has as many webhooks as it may
	// have.
	ErrTooManyAlertWebhooks = errors.New("alert_webhooks: too many")
	// ErrUnknownWebhook: a rule names a webhook its project does not have.
	ErrUnknownWebhook = errors.New("alert_rules: no such webhook in the project")
)

// AlertWebhook is a row of alert_webhooks. Times are Unix milliseconds,
// 0 when unset.
type AlertWebhook struct {
	ID        string
	ProjectID string
	Name      string
	Format    string
	// Host is the part of the URL that is shown.
	Host    string
	Enabled bool
	// Signed: it has a signing key.
	Signed      bool
	LastOKAt    int64
	LastError   string
	LastErrorAt int64
	CreatedBy   string
	CreatedAt   int64
	UpdatedBy   string
	UpdatedAt   int64
}

// WebhookSecrets are what is stored sealed of a webhook. It is not to be
// logged or returned.
type WebhookSecrets struct {
	URL        string
	SigningKey string
}

// AlertDelivery is a message to a webhook, as one alert sees it.
type AlertDelivery struct {
	// ID is "" while the notice waits for its message.
	ID          string
	WebhookID   string
	WebhookName string
	Event       string
	State       string
	Attempts    int
	// NextAttemptAt is when it is sent, at the earliest, while it is
	// pending.
	NextAttemptAt int64
	Error         string
	FinishedAt    int64
}

const alertWebhookCols = `id, project_id, name, format, host, enabled, signing_key <> '', last_ok_at, last_error, last_error_at,
	created_by, created_at, updated_by, updated_at`

func scanAlertWebhook(s rowScanner) (*AlertWebhook, error) {
	w := &AlertWebhook{}
	return w, s.Scan(&w.ID, &w.ProjectID, &w.Name, &w.Format, &w.Host, &w.Enabled, &w.Signed, &w.LastOKAt, &w.LastError, &w.LastErrorAt,
		&w.CreatedBy, &w.CreatedAt, &w.UpdatedBy, &w.UpdatedAt)
}

// WebhooksPage returns one page of the project's webhooks, the oldest
// first.
func (r *AlertsRepo) WebhooksPage(ctx context.Context, projectID string, page PageOpts) ([]*AlertWebhook, string, error) {
	by := listOrder{name: "created", expr: "created_at", parse: anyKey(keyInt)}
	q, args := `SELECT `+alertWebhookCols+` FROM alert_webhooks WHERE project_id = ?`, []any{projectID}
	after, afterArgs, err := by.after(page.Cursor)
	if err != nil {
		return nil, "", err
	}
	if after != "" {
		q += ` AND ` + after
		args = append(args, afterArgs...)
	}
	hooks, next, err := queryPage(ctx, r.db, q+by.sql(), args, page.Size(), scanAlertWebhook,
		func(w *AlertWebhook) []string { return by.cursor(intKey(w.CreatedAt), w.ID) })
	if err != nil {
		return nil, "", fmt.Errorf("alert_webhooks: list: %w", err)
	}
	return hooks, next, nil
}

// Webhook returns a webhook, or ErrNotFound.
func (r *AlertsRepo) Webhook(ctx context.Context, id string) (*AlertWebhook, error) {
	w, err := scanAlertWebhook(r.db.QueryRowContext(ctx, `SELECT `+alertWebhookCols+` FROM alert_webhooks WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("alert_webhooks: get: %w", err)
	}
	return w, nil
}

// WebhookSecrets opens what is sealed of a webhook.
func (r *AlertsRepo) WebhookSecrets(ctx context.Context, id string) (WebhookSecrets, error) {
	var s WebhookSecrets
	var url, key string
	err := r.db.QueryRowContext(ctx, `SELECT url, signing_key FROM alert_webhooks WHERE id = ?`, id).Scan(&url, &key)
	if errors.Is(err, sql.ErrNoRows) {
		return s, ErrNotFound
	}
	if err == nil {
		s.URL, err = openText(url)
	}
	if err == nil {
		s.SigningKey, err = openText(key)
	}
	if err != nil {
		return WebhookSecrets{}, fmt.Errorf("alert_webhooks: secrets: %w", err)
	}
	return s, nil
}

// CreateWebhook stores a new webhook and sets its id. The project may
// have most in all.
func (r *AlertsRepo) CreateWebhook(ctx context.Context, w *AlertWebhook, secrets WebhookSecrets, most int, by string, now time.Time) error {
	id, err := uuid.NewV7()
	if err != nil {
		return err
	}
	url, err := sealText(secrets.URL)
	if err != nil {
		return fmt.Errorf("alert_webhooks: create: %w", err)
	}
	key, err := sealText(secrets.SigningKey)
	if err != nil {
		return fmt.Errorf("alert_webhooks: create: %w", err)
	}
	ms := now.UnixMilli()
	res, err := r.db.ExecContext(ctx, `INSERT INTO alert_webhooks
		(id, project_id, name, format, host, url, signing_key, enabled, created_by, created_at, updated_by, updated_at)
		SELECT ?, id, ?, ?, ?, ?, ?, ?, ?, ?, ?, ? FROM projects
		 WHERE id = ? AND (SELECT COUNT(*) FROM alert_webhooks WHERE project_id = ?) < ?`,
		id.String(), w.Name, w.Format, w.Host, url, key, boolInt(w.Enabled), by, ms, by, ms, w.ProjectID, w.ProjectID, most)
	if err != nil {
		return fmt.Errorf("alert_webhooks: create: %w", err)
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return cmp.Or(err, ErrTooManyAlertWebhooks)
	}
	w.ID = id.String()
	return nil
}

// UpdateWebhook stores the name, host and Enabled of w, and of its URL
// and signing key those that are not nil. Turning it off gives up what was
// not sent yet.
func (r *AlertsRepo) UpdateWebhook(ctx context.Context, w *AlertWebhook, url, key *string, by string, now time.Time) error {
	var sealed [2]sql.NullString
	for i, text := range []*string{url, key} {
		if text == nil {
			continue
		}
		s, err := sealText(*text)
		if err != nil {
			return fmt.Errorf("alert_webhooks: update: %w", err)
		}
		sealed[i] = sql.NullString{String: s, Valid: true}
	}
	return r.inTx(ctx, "update webhook", func(tx *sql.Tx) error {
		ms := now.UnixMilli()
		if _, err := tx.ExecContext(ctx, `UPDATE alert_webhooks SET name = ?, host = ?, url = COALESCE(?, url),
			signing_key = COALESCE(?, signing_key), enabled = ?, updated_by = ?, updated_at = ? WHERE id = ?`, w.Name, w.Host, sealed[0], sealed[1], boolInt(w.Enabled), by, ms, w.ID); err != nil || w.Enabled {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM alert_notices WHERE webhook_id = ? AND delivery_id IS NULL`, w.ID); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `UPDATE alert_deliveries SET state = '`+DeliveryFailed+`', finished_at = ?, error = ?
			WHERE webhook_id = ? AND state = '`+DeliveryPending+`'`, ms, "the webhook was turned off", w.ID)
		return err
	})
}

// DeleteWebhook deletes a webhook with its deliveries.
func (r *AlertsRepo) DeleteWebhook(ctx context.Context, id string) error {
	res, err := r.db.ExecContext(ctx, `DELETE FROM alert_webhooks WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("alert_webhooks: delete: %w", err)
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return cmp.Or(err, ErrNotFound)
	}
	return nil
}

// FailingWebhooks counts the project's webhooks that are on and whose
// last message did not arrive.
func (r *AlertsRepo) FailingWebhooks(ctx context.Context, projectID string) (int, error) {
	var n int
	if err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM alert_webhooks WHERE project_id = ? AND enabled = 1 AND last_error <> ''`,
		projectID).Scan(&n); err != nil {
		return 0, fmt.Errorf("alert_webhooks: failing: %w", err)
	}
	return n, nil
}

// RuleWebhooks returns the webhooks of each of these rules, with their
// ids and names only.
func (r *AlertsRepo) RuleWebhooks(ctx context.Context, ruleIDs []string) (map[string][]AlertWebhook, error) {
	out := map[string][]AlertWebhook{}
	if len(ruleIDs) == 0 {
		return out, nil
	}
	in, args := inList(ruleIDs)
	//nolint:gosec // G202: placeholders only
	rows, err := r.db.QueryContext(ctx, `SELECT r.rule_id, w.id, w.name FROM alert_rule_webhooks r JOIN alert_webhooks w ON w.id = r.webhook_id
		WHERE r.rule_id IN (`+in+`) ORDER BY w.created_at, w.id`, args...)
	if err != nil {
		return nil, fmt.Errorf("alert_rule_webhooks: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var rule string
		var w AlertWebhook
		if err := rows.Scan(&rule, &w.ID, &w.Name); err != nil {
			return nil, err
		}
		out[rule] = append(out[rule], w)
	}
	return out, rows.Err()
}

// setRuleWebhooks replaces where a rule sends its alerts.
func setRuleWebhooks(ctx context.Context, tx *sql.Tx, rule *AlertRule, ids []string) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM alert_rule_webhooks WHERE rule_id = ?`, rule.ID); err != nil || len(ids) == 0 {
		return err
	}
	in, args := inList(ids)
	//nolint:gosec // G202: placeholders only
	n, err := execCount(ctx, tx, `INSERT INTO alert_rule_webhooks (rule_id, webhook_id)
		SELECT ?, id FROM alert_webhooks WHERE project_id = ? AND id IN (`+in+`)`, append([]any{rule.ID, rule.ProjectID}, args...)...)
	if err == nil && n != int64(len(ids)) {
		return ErrUnknownWebhook
	}
	return err
}

// ---------- notices, written with the alerts ----------

// noteOpened tells the webhooks of its rule about each new alert.
func noteOpened(ctx context.Context, tx *sql.Tx, alertIDs []string, ms int64) error {
	in, args := inList(alertIDs)
	//nolint:gosec // G202: placeholders only
	_, err := tx.ExecContext(ctx, `INSERT INTO alert_notices (alert_id, event, webhook_id, due_at)
		SELECT a.id, '`+AlertEventOpened+`', w.id, ? FROM alerts a
		  JOIN alert_rule_webhooks r ON r.rule_id = a.rule_id JOIN alert_webhooks w ON w.id = r.webhook_id
		 WHERE w.enabled = 1 AND a.id IN (`+in+`)`, append([]any{ms}, args...)...)
	return err
}

// noteResolved tells the webhooks that heard of an alert that it is over.
// It runs before the alerts that match where are resolved. The notice
// waits for the rule's cooldown, within which the same alert may open
// again: nobody is told then, so it must not have been called over.
func noteResolved(ctx context.Context, tx *sql.Tx, where string, args []any, ms int64) error {
	//nolint:gosec // G202: constant fragments, values bound
	_, err := tx.ExecContext(ctx, `INSERT INTO alert_notices (alert_id, event, webhook_id, due_at)
		SELECT alerts.id, '`+AlertEventResolved+`', n.webhook_id,
		       ? + 1000 * COALESCE((SELECT r.cooldown_sec FROM alert_rules r WHERE r.id = alerts.rule_id), 0)
		  FROM alerts JOIN alert_notices n ON n.alert_id = alerts.id AND n.event = '`+AlertEventOpened+`'
		  JOIN alert_webhooks w ON w.id = n.webhook_id AND w.enabled = 1
		 WHERE `+where+` ON CONFLICT DO NOTHING`, append([]any{ms}, args...)...)
	return err
}

// forgetResolved takes back that an alert is over.
func forgetResolved(ctx context.Context, tx *sql.Tx, alertID string) error {
	_, err := tx.ExecContext(ctx, `DELETE FROM alert_notices WHERE alert_id = ? AND event = '`+AlertEventResolved+`' AND delivery_id IS NULL`, alertID)
	return err
}

// ---------- sending ----------

// DueWebhooks returns the webhooks that have something to send now.
func (r *AlertsRepo) DueWebhooks(ctx context.Context, now time.Time) ([]string, error) {
	ms := now.UnixMilli()
	rows, err := r.db.QueryContext(ctx, `SELECT id FROM alert_webhooks w WHERE enabled = 1 AND last_attempt_at <= ?
		AND (EXISTS (SELECT 1 FROM alert_notices n WHERE n.webhook_id = w.id AND n.delivery_id IS NULL AND n.due_at <= ?)
		  OR EXISTS (SELECT 1 FROM alert_deliveries d WHERE d.webhook_id = w.id AND d.state = '`+DeliveryPending+`' AND d.next_attempt_at <= ?))`,
		ms-webhookSpacing.Milliseconds(), ms, ms)
	if err != nil {
		return nil, fmt.Errorf("alert_webhooks: due: %w", err)
	}
	return scanStrings(rows)
}

// ClaimDelivery puts what is due for a webhook into one new message and
// returns the message to send now, "" when there is none: the least tried
// first, so that news does not wait for what failed before. The attempt
// counts from here on, so a server that stops while it sends does not try
// for ever, and a second server finds nothing to do.
func (r *AlertsRepo) ClaimDelivery(ctx context.Context, webhookID string, now time.Time) (string, error) {
	id, err := uuid.NewV7()
	if err != nil {
		return "", err
	}
	ms := now.UnixMilli()
	claimed := ""
	err = r.inTx(ctx, "claim delivery", func(tx *sql.Tx) error {
		n, err := execCount(ctx, tx, `UPDATE alert_webhooks SET last_attempt_at = ? WHERE id = ? AND enabled = 1 AND last_attempt_at <= ?`,
			ms, webhookID, ms-webhookSpacing.Milliseconds())
		if err != nil || n == 0 {
			return err
		}
		if err := bundleNotices(ctx, tx, webhookID, id.String(), ms); err != nil {
			return err
		}
		var attempts int
		err = tx.QueryRowContext(ctx, `SELECT id, attempts FROM alert_deliveries
			WHERE webhook_id = ? AND state = '`+DeliveryPending+`' AND next_attempt_at <= ? ORDER BY attempts, created_at, id LIMIT 1`,
			webhookID, ms).Scan(&claimed, &attempts)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		next := now.Add(deliveryRetries[min(attempts, len(deliveryRetries)-1)])
		_, err = tx.ExecContext(ctx, `UPDATE alert_deliveries SET attempts = attempts + 1, next_attempt_at = ? WHERE id = ?`, next.UnixMilli(), claimed)
		return err
	})
	if err != nil {
		return "", err
	}
	return claimed, nil
}

func bundleNotices(ctx context.Context, tx *sql.Tx, webhookID, deliveryID string, ms int64) error {
	const due = ` FROM alert_notices WHERE webhook_id = ? AND delivery_id IS NULL AND due_at <= ?`
	n, err := execCount(ctx, tx, `INSERT INTO alert_deliveries (id, webhook_id, state, next_attempt_at, created_at)
		SELECT ?, ?, '`+DeliveryPending+`', ?, ? WHERE EXISTS (SELECT 1`+due+`)`, deliveryID, webhookID, ms, ms, webhookID, ms)
	if err != nil || n == 0 {
		return err
	}
	_, err = tx.ExecContext(ctx, `UPDATE alert_notices SET delivery_id = ? WHERE webhook_id = ? AND delivery_id IS NULL AND due_at <= ?`,
		deliveryID, webhookID, ms)
	return err
}

// NoticedAlert is an alert in a message.
type NoticedAlert struct {
	Event string
	*Alert
}

// DeliveryAlerts returns up to limit alerts of a message, what opened
// before what is over and the worst first, and counts all by event.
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
	listed, err := r.db.QueryContext(ctx, `SELECT `+alertCols+`, event FROM alerts JOIN (
			SELECT alert_id, event FROM alert_notices WHERE delivery_id = ?) n ON n.alert_id = alerts.id
		ORDER BY event, CASE severity WHEN 'critical' THEN 0 WHEN 'high' THEN 1 WHEN 'medium' THEN 2 WHEN 'low' THEN 3 ELSE 4 END, hostname, id
		LIMIT ?`, deliveryID, limit)
	if err != nil {
		return nil, nil, fmt.Errorf("alert_notices: list: %w", err)
	}
	defer func() { _ = listed.Close() }()
	var out []NoticedAlert
	for listed.Next() {
		var n NoticedAlert
		if n.Alert, err = scanAlert(listed, &n.Event); err != nil {
			return nil, nil, err
		}
		out = append(out, n)
	}
	return out, total, listed.Err()
}

// DeliveryResult is how an attempt went.
type DeliveryResult struct {
	// Error is "" when the message arrived.
	Error      string
	StatusCode int
	// Retry: it may work later.
	Retry bool
}

// FinishAttempt stores how sending a claimed delivery went. A message
// that arrived has those that wait for another attempt follow soon.
func (r *AlertsRepo) FinishAttempt(ctx context.Context, webhookID, deliveryID string, res DeliveryResult, now time.Time) error {
	ms := now.UnixMilli()
	return r.inTx(ctx, "finish attempt", func(tx *sql.Tx) error {
		if err := noteWebhookResult(ctx, tx, webhookID, res.Error, ms); err != nil {
			return err
		}
		if res.Error == "" {
			if _, err := tx.ExecContext(ctx, `UPDATE alert_deliveries SET state = '`+DeliverySent+`', finished_at = ?, status_code = ?, error = ''
				WHERE id = ?`, ms, res.StatusCode, deliveryID); err != nil {
				return err
			}
			_, err := tx.ExecContext(ctx, `UPDATE alert_deliveries SET next_attempt_at = ? WHERE webhook_id = ? AND state = '`+DeliveryPending+`'
				AND next_attempt_at > ?`, ms, webhookID, ms)
			return err
		}
		// One that was given up meanwhile stays so.
		const pending = ` WHERE id = ? AND state = '` + DeliveryPending + `'`
		if _, err := tx.ExecContext(ctx, `UPDATE alert_deliveries SET status_code = ?, error = ?`+pending, res.StatusCode, res.Error, deliveryID); err != nil {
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

// NoteWebhookResult stores how a message to a webhook went that is no
// delivery, a test. reason is "" when it arrived.
func (r *AlertsRepo) NoteWebhookResult(ctx context.Context, id, reason string, now time.Time) error {
	return r.inTx(ctx, "webhook result", func(tx *sql.Tx) error { return noteWebhookResult(ctx, tx, id, reason, now.UnixMilli()) })
}

func noteWebhookResult(ctx context.Context, tx *sql.Tx, id, reason string, ms int64) error {
	at := `last_error_at`
	if reason == "" {
		at = `last_ok_at`
	}
	_, err := tx.ExecContext(ctx, `UPDATE alert_webhooks SET last_error = ?, `+at+` = ? WHERE id = ?`, reason, ms, id)
	return err
}

// Delivery returns the project and the webhook of a delivery and its
// state, or ErrNotFound.
func (r *AlertsRepo) Delivery(ctx context.Context, id string) (projectID string, d *AlertDelivery, err error) {
	d = &AlertDelivery{ID: id}
	err = r.db.QueryRowContext(ctx, `SELECT w.project_id, w.id, w.name, d.state FROM alert_deliveries d JOIN alert_webhooks w ON w.id = d.webhook_id
		WHERE d.id = ?`, id).Scan(&projectID, &d.WebhookID, &d.WebhookName, &d.State)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil, ErrNotFound
	}
	if err != nil {
		return "", nil, fmt.Errorf("alert_deliveries: get: %w", err)
	}
	return projectID, d, nil
}

// RetryDelivery has a failed message sent again, with all its attempts.
// It is ErrNotFound when it has not failed or its webhook is off.
func (r *AlertsRepo) RetryDelivery(ctx context.Context, id string, now time.Time) error {
	res, err := r.db.ExecContext(ctx, `UPDATE alert_deliveries SET state = '`+DeliveryPending+`', attempts = 0, next_attempt_at = ?, finished_at = NULL
		WHERE id = ? AND state = '`+DeliveryFailed+`' AND webhook_id IN (SELECT id FROM alert_webhooks WHERE enabled = 1)`, now.UnixMilli(), id)
	if err != nil {
		return fmt.Errorf("alert_deliveries: retry: %w", err)
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return cmp.Or(err, ErrNotFound)
	}
	return nil
}

// AlertDeliveries returns what the webhooks were told, or will be, about
// an alert.
func (r *AlertsRepo) AlertDeliveries(ctx context.Context, alertID string) ([]AlertDelivery, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT COALESCE(d.id, ''), w.id, w.name, n.event, COALESCE(d.state, '`+DeliveryPending+`'),
			COALESCE(d.attempts, 0), COALESCE(d.next_attempt_at, n.due_at), COALESCE(d.error, ''), COALESCE(d.finished_at, 0)
		FROM alert_notices n JOIN alert_webhooks w ON w.id = n.webhook_id LEFT JOIN alert_deliveries d ON d.id = n.delivery_id
		WHERE n.alert_id = ? ORDER BY n.event, w.created_at, w.id`, alertID)
	if err != nil {
		return nil, fmt.Errorf("alert_deliveries: of an alert: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []AlertDelivery
	for rows.Next() {
		var d AlertDelivery
		if err := rows.Scan(&d.ID, &d.WebhookID, &d.WebhookName, &d.Event, &d.State, &d.Attempts, &d.NextAttemptAt, &d.Error, &d.FinishedAt); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// DeleteDeliveriesOlderThan deletes the messages that ended before cutoff
// and whose alerts are all deleted.
func (r *AlertsRepo) DeleteDeliveriesOlderThan(ctx context.Context, cutoff time.Time) (int64, error) {
	return deleteWhere(ctx, r.db, "alert_deliveries",
		`finished_at < ? AND NOT EXISTS (SELECT 1 FROM alert_notices n WHERE n.delivery_id = alert_deliveries.id)`, []any{cutoff.UnixMilli()}, 0)
}
