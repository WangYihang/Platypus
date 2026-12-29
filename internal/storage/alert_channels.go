package storage

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/WangYihang/Platypus/internal/translate"
)

// What a channel is told about an alert.
const (
	AlertEventOpened   = "opened"
	AlertEventResolved = "resolved"
	AlertEventTaken    = "taken"
	AlertEventReleased = "released"
)

// States of a delivery.
const (
	DeliveryPending = "pending"
	DeliverySent    = "sent"
	DeliveryFailed  = "failed"
)

// resolvedDelay is how long an alert must stay resolved before channels
// hear of it, so that a host that flaps is one message.
const resolvedDelay = 10 * time.Minute

// deliveryRetries is how long after each attempt the next one follows,
// about 12 hours in all. The attempt after the last one is the last.
var deliveryRetries = [...]time.Duration{
	time.Minute, 5 * time.Minute, 15 * time.Minute, 45 * time.Minute, 2 * time.Hour, 4 * time.Hour, 5 * time.Hour,
}

// DeliveryAttempts is how often a message is sent before it failed.
const DeliveryAttempts = len(deliveryRetries) + 1

var (
	// ErrTooManyAlertChannels: the project has as many channels as it may
	// have.
	ErrTooManyAlertChannels = errors.New("alert_channels: too many")
	// ErrUnknownChannel: a rule names a channel its project does not have.
	ErrUnknownChannel = errors.New("alert_rules: no such channel in the project")
	// ErrChannelSettings: the settings of a channel were sealed with another
	// key. Changing it needs all of them again.
	ErrChannelSettings = errors.New("alert_channels: the stored settings cannot be read")
)

// AlertChannel is a row of alert_channels. Times are Unix milliseconds,
// 0 when unset.
type AlertChannel struct {
	ID string
	// ProjectID is "" for a channel of the server, which is told of all
	// projects.
	ProjectID string
	Name      string
	// Kind is one of the alerts package's channel kinds.
	Kind string
	// Target says where it sends to, without what is secret.
	Target  string
	Enabled bool
	// Language is that of its messages.
	Language translate.Language
	// TimeZone is that of the times in its messages and of Summary, a name of
	// the IANA database.
	TimeZone string
	// LeastSeverity is from which severity on a channel of the server gets
	// alerts, "" for none. The others get those of their rules.
	LeastSeverity string
	// HostEvents: it is told of hosts that go online or offline.
	HostEvents bool
	// Events are those of ChannelEvents it is told of.
	Events []string
	// HostTemplate has the words of its messages about one host, empty for the
	// built-in ones.
	HostTemplate HostTemplate
	// Summary is when it is told what the project needs, empty for never.
	Summary Schedule
	// SummaryNextAt is 0 without one, and while the channel is off.
	SummaryNextAt int64
	// Settings are the names of the settings that are stored, sorted.
	Settings    []string
	LastOKAt    int64
	LastError   string
	LastErrorAt int64
	CreatedBy   string
	CreatedAt   int64
	UpdatedBy   string
	UpdatedAt   int64
}

// HostTemplate is what a channel says of a host that went online or offline.
type HostTemplate struct {
	Title string `json:"title"`
	Text  string `json:"text"`
}

func (t HostTemplate) column() (string, error) {
	if t == (HostTemplate{}) {
		return "", nil
	}
	raw, err := json.Marshal(t)
	return string(raw), err
}

// ChannelSettings are what a kind of channel needs to send, by name, such
// as a URL. They are stored sealed, and are not to be logged or returned.
type ChannelSettings map[string]string

func (c ChannelSettings) seal() (names, sealed string, err error) {
	raw, err := json.Marshal(c)
	if err != nil {
		return "", "", err
	}
	sealed, err = sealText(string(raw))
	return strings.Join(slices.Sorted(maps.Keys(c)), ","), sealed, err
}

func openSettings(sealed string) (ChannelSettings, error) {
	raw, err := openText(sealed)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrChannelSettings, err)
	}
	var c ChannelSettings
	if err := json.Unmarshal([]byte(raw), &c); err != nil {
		return nil, ErrChannelSettings
	}
	return c, nil
}

// merged is c with what change has: "" removes a setting. It is
// ErrChannelSettings when c could not be read and change lacks one of
// names, which are those that c has.
func (c ChannelSettings) merged(names []string, change ChannelSettings) (ChannelSettings, error) {
	out := ChannelSettings{}
	for _, name := range names {
		value, ok := c[name]
		if next, given := change[name]; given {
			value, ok = next, true
		}
		if !ok {
			return nil, ErrChannelSettings
		}
		out[name] = value
	}
	maps.Copy(out, change)
	maps.DeleteFunc(out, func(_, value string) bool { return value == "" })
	return out, nil
}

const alertChannelCols = `id, COALESCE(project_id, ''), name, kind, target, enabled, language, time_zone, least_severity, host_events, events, host_template, summary, summary_next_at, setting_names, last_ok_at, last_error, last_error_at,
	created_by, created_at, updated_by, updated_at`

func scanAlertChannel(s rowScanner) (*AlertChannel, error) {
	w := &AlertChannel{}
	var names, events, template, summary string
	err := s.Scan(&w.ID, &w.ProjectID, &w.Name, &w.Kind, &w.Target, &w.Enabled, &w.Language, &w.TimeZone, &w.LeastSeverity, &w.HostEvents, &events, &template, &summary, &w.SummaryNextAt, &names, &w.LastOKAt, &w.LastError, &w.LastErrorAt,
		&w.CreatedBy, &w.CreatedAt, &w.UpdatedBy, &w.UpdatedAt)
	w.Settings, w.Events = splitNames(names), splitNames(events)
	if summary != "" {
		err = errors.Join(err, json.Unmarshal([]byte(summary), &w.Summary))
	}
	if template != "" {
		err = errors.Join(err, json.Unmarshal([]byte(template), &w.HostTemplate))
	}
	return w, err
}

// splitNames reads names that are stored separated by commas.
func splitNames(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool { return r == ',' })
}

// ofProject is the condition that a channel is of a project, or for "" of the
// server.
const ofProject = `COALESCE(project_id, '') = ?`

// ChannelsPage returns one page of the project's channels, the oldest
// first, for "" those of the server.
func (r *AlertsRepo) ChannelsPage(ctx context.Context, projectID string, page PageOpts) ([]*AlertChannel, string, error) {
	by := listOrder{name: "created", expr: "created_at", parse: anyKey(keyInt)}
	q, args := `SELECT `+alertChannelCols+` FROM alert_channels WHERE `+ofProject, []any{projectID}
	after, afterArgs, err := by.after(page.Cursor)
	if err != nil {
		return nil, "", err
	}
	if after != "" {
		q += ` AND ` + after
		args = append(args, afterArgs...)
	}
	channels, next, err := queryPage(ctx, r.db, q+by.sql(), args, page.Size(), scanAlertChannel,
		func(w *AlertChannel) []string { return by.cursor(intKey(w.CreatedAt), w.ID) })
	if err != nil {
		return nil, "", fmt.Errorf("alert_channels: list: %w", err)
	}
	return channels, next, nil
}

// ChannelsLike returns the other channels of w's kind that may send to where w
// does: for one of a project those of the server, for one of the server all.
func (r *AlertsRepo) ChannelsLike(ctx context.Context, w *AlertChannel) ([]*AlertChannel, error) {
	q := `SELECT ` + alertChannelCols + ` FROM alert_channels WHERE kind = ? AND id <> ?`
	if w.ProjectID != "" {
		q += ` AND project_id IS NULL`
	}
	out, err := queryRows(ctx, r.db, q+` ORDER BY created_at, id`, []any{w.Kind, w.ID}, 0, scanAlertChannel)
	if err != nil {
		return nil, fmt.Errorf("alert_channels: like: %w", err)
	}
	return out, nil
}

// Channel returns a channel, or ErrNotFound.
func (r *AlertsRepo) Channel(ctx context.Context, id string) (*AlertChannel, error) {
	w, err := scanAlertChannel(r.db.QueryRowContext(ctx, `SELECT `+alertChannelCols+` FROM alert_channels WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("alert_channels: get: %w", err)
	}
	return w, nil
}

// ChannelSettings opens the settings of a channel. It is
// ErrChannelSettings when they were sealed with another key.
func (r *AlertsRepo) ChannelSettings(ctx context.Context, id string) (ChannelSettings, error) {
	var sealed string
	err := r.db.QueryRowContext(ctx, `SELECT settings FROM alert_channels WHERE id = ?`, id).Scan(&sealed)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("alert_channels: settings: %w", err)
	}
	return openSettings(sealed)
}

// CreateChannel stores a new channel and sets its id. The project, or the
// server, may have most in all.
func (r *AlertsRepo) CreateChannel(ctx context.Context, w *AlertChannel, settings ChannelSettings, most int, by string, now time.Time) error {
	id, err := uuid.NewV7()
	if err != nil {
		return err
	}
	names, sealed, err := settings.seal()
	if err != nil {
		return fmt.Errorf("alert_channels: create: %w", err)
	}
	summary, err := w.Summary.column()
	if err != nil {
		return err
	}
	template, err := w.HostTemplate.column()
	if err != nil {
		return err
	}
	ms := now.UnixMilli()
	res, err := checkedExec(ctx, r.db, `INSERT INTO alert_channels
		(id, project_id, name, kind, target, setting_names, settings, enabled, language, time_zone, least_severity, host_events, events, host_template, summary, summary_next_at, created_by, created_at, updated_by, updated_at)
		SELECT ?, p.id, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, CAST(? AS BIGINT), ?, ?, ?, ? FROM (SELECT 1 AS n) one LEFT JOIN projects p ON p.id = ?
		 WHERE COALESCE(p.id, '') = ? AND (SELECT COUNT(*) FROM alert_channels WHERE `+ofProject+`) < ?`,
		id.String(), w.Name, w.Kind, w.Target, names, sealed, boolInt(w.Enabled), string(w.Language), w.TimeZone, w.LeastSeverity, boolInt(w.HostEvents), strings.Join(w.Events, ","), template, summary, w.SummaryNextAt, by, ms, by, ms, w.ProjectID, w.ProjectID, w.ProjectID, most)
	if err != nil {
		return fmt.Errorf("alert_channels: create: %w", err)
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return cmp.Or(err, ErrTooManyAlertChannels)
	}
	w.ID = id.String()
	return noteAccountEventsChosen(ctx, r.db, w)
}

// UpdateChannel stores the name, target, Enabled, Language, TimeZone,
// LeastSeverity, HostEvents, Events, HostTemplate and Summary of w, and changes the settings that change has: "" removes one. Turning it,
// HostEvents or an event off gives up what was not sent yet. The time of the
// next summary stays unless Summary or Enabled changes: the leader may have
// moved it since w was read. how, unless it is nil, has the channel say goodbye
// where it sent until now.
func (r *AlertsRepo) UpdateChannel(ctx context.Context, w *AlertChannel, change ChannelSettings, by string, now time.Time, how *Silence) error {
	summary, err := w.Summary.column()
	if err != nil {
		return err
	}
	template, err := w.HostTemplate.column()
	if err != nil {
		return err
	}
	return r.inTx(ctx, "update channel", func(tx *sql.Tx) error {
		if err := mayWrite(ctx, tx); err != nil {
			return err
		}
		ms := now.UnixMilli()
		// First, so its row lock makes two changes take turns.
		if _, err := tx.ExecContext(ctx, `UPDATE alert_channels SET updated_at = ? WHERE id = ?`, ms, w.ID); err != nil {
			return err
		}
		if err := writeGoodbye(ctx, tx, w.ID, how, now); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE alert_channels SET name = ?, target = ?,
			summary_next_at = CASE WHEN summary = ? AND enabled = ? THEN summary_next_at ELSE CAST(? AS BIGINT) END, summary = ?,
			enabled = ?, language = ?, time_zone = ?, least_severity = ?, host_events = ?, events = ?, host_template = ?, updated_by = ?, updated_at = ? WHERE id = ?`,
			w.Name, w.Target, summary, boolInt(w.Enabled), w.SummaryNextAt, summary, boolInt(w.Enabled), string(w.Language), w.TimeZone, w.LeastSeverity, boolInt(w.HostEvents), strings.Join(w.Events, ","), template, by, ms, w.ID); err != nil {
			return err
		}
		if err := changeSettings(ctx, tx, w.ID, change); err != nil {
			return err
		}
		if err := noteAccountEventsChosen(ctx, tx, w); err != nil {
			return err
		}
		return dropUnwanted(ctx, tx, w, ms)
	})
}

// dropUnwanted gives up what w, just changed, no longer wants to be told.
func dropUnwanted(ctx context.Context, tx *sql.Tx, w *AlertChannel, ms int64) error {
	if !w.Enabled || !w.HostEvents {
		if _, err := tx.ExecContext(ctx, `DELETE FROM host_notices WHERE channel_id = ? AND delivery_id IS NULL`, w.ID); err != nil {
			return err
		}
	}
	if w.Enabled && w.ProjectID == "" && w.LeastSeverity == "" {
		if _, err := tx.ExecContext(ctx, `DELETE FROM alert_notices WHERE channel_id = ? AND delivery_id IS NULL`, w.ID); err != nil {
			return err
		}
	}
	if w.Enabled {
		return dropEvents(ctx, tx, w.ID, w.Events)
	}
	if err := dropEvents(ctx, tx, w.ID, nil); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM alert_notices WHERE channel_id = ? AND delivery_id IS NULL`, w.ID); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `UPDATE alert_deliveries SET state = '`+DeliveryFailed+`', finished_at = ?, error = ?
		WHERE channel_id = ? AND state = '`+DeliveryPending+`'`, ms, "the channel was turned off", w.ID)
	return err
}

func changeSettings(ctx context.Context, tx *sql.Tx, id string, change ChannelSettings) error {
	if len(change) == 0 {
		return nil
	}
	var names, sealed string
	if err := tx.QueryRowContext(ctx, `SELECT setting_names, settings FROM alert_channels WHERE id = ?`, id).Scan(&names, &sealed); err != nil {
		return err
	}
	stored, err := openSettings(sealed)
	if err != nil && !errors.Is(err, ErrChannelSettings) {
		return err
	}
	settings, err := stored.merged(splitNames(names), change)
	if err != nil {
		return err
	}
	if names, sealed, err = settings.seal(); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `UPDATE alert_channels SET setting_names = ?, settings = ? WHERE id = ?`, names, sealed, id)
	return err
}

// DeleteChannel deletes a channel with its deliveries. how is as for
// UpdateChannel.
func (r *AlertsRepo) DeleteChannel(ctx context.Context, id string, how *Silence, now time.Time) error {
	return r.inTx(ctx, "delete channel", func(tx *sql.Tx) error {
		if err := writeGoodbye(ctx, tx, id, how, now); err != nil {
			return err
		}
		n, err := execCount(ctx, tx, `DELETE FROM alert_channels WHERE id = ?`, id)
		if err != nil || n == 0 {
			return cmp.Or(err, ErrNotFound) // and there is no goodbye
		}
		return nil
	})
}

// FailingChannels counts the project's channels, for "" those of the server,
// that are on and whose last message did not arrive.
func (r *AlertsRepo) FailingChannels(ctx context.Context, projectID string) (int, error) {
	var n int
	if err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM alert_channels WHERE `+ofProject+` AND enabled = 1 AND last_error <> ''`,
		projectID).Scan(&n); err != nil {
		return 0, fmt.Errorf("alert_channels: failing: %w", err)
	}
	return n, nil
}

// RuleChannels returns the channels of each of these rules, with their
// ids and names only.
func (r *AlertsRepo) RuleChannels(ctx context.Context, ruleIDs []string) (map[string][]AlertChannel, error) {
	out := map[string][]AlertChannel{}
	if len(ruleIDs) == 0 {
		return out, nil
	}
	in, args := inList(ruleIDs)
	//nolint:gosec // G202: placeholders only
	rows, err := r.db.QueryContext(ctx, `SELECT r.rule_id, w.id, w.name FROM alert_rule_channels r JOIN alert_channels w ON w.id = r.channel_id
		WHERE r.rule_id IN (`+in+`) ORDER BY w.created_at, w.id`, args...)
	if err != nil {
		return nil, fmt.Errorf("alert_rule_channels: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var rule string
		var w AlertChannel
		if err := rows.Scan(&rule, &w.ID, &w.Name); err != nil {
			return nil, err
		}
		out[rule] = append(out[rule], w)
	}
	return out, rows.Err()
}

// setRuleChannels replaces where a rule sends its alerts.
func setRuleChannels(ctx context.Context, tx *sql.Tx, rule *AlertRule, ids []string) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM alert_rule_channels WHERE rule_id = ?`, rule.ID); err != nil || len(ids) == 0 {
		return err
	}
	in, args := inList(ids)
	//nolint:gosec // G202: placeholders only
	n, err := execCount(ctx, tx, `INSERT INTO alert_rule_channels (rule_id, channel_id)
		SELECT ?, id FROM alert_channels WHERE project_id = ? AND id IN (`+in+`)`, append([]any{rule.ID, rule.ProjectID}, args...)...)
	if err == nil && n != int64(len(ids)) {
		return ErrUnknownChannel
	}
	return err
}
