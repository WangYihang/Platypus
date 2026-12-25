package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"
)

// WeeklySummary is what a project needs, told once a week. It is stored with
// its message, and a webhook gets it as it is here.
type WeeklySummary struct {
	From     time.Time `json:"from"`
	To       time.Time `json:"to"`
	TimeZone string    `json:"time_zone"`
	// Hosts are the approved ones that are not archived.
	Hosts           int          `json:"hosts"`
	DisksNearlyFull SummaryHosts `json:"disks_nearly_full"`
	SecurityUpdates SummaryHosts `json:"security_updates"`
	Alerts          WeekAlerts   `json:"alerts"`
	// Offline ones are in none of the other lists.
	Offline SummaryHosts `json:"offline"`
	// WithoutData are those of which the disks or the updates are not known.
	WithoutData SummaryHosts `json:"without_data"`
}

// Quiet reports whether there is nothing to tell.
func (s *WeeklySummary) Quiet() bool {
	return s.DisksNearlyFull.Count+s.SecurityUpdates.Count+s.Alerts.Opened+s.Offline.Count+s.WithoutData.Count == 0
}

// SummaryHosts counts hosts and has the first of them.
type SummaryHosts struct {
	Count int           `json:"count"`
	First []SummaryHost `json:"first"`
}

// SummaryHost has, besides its name, the field of the list that it is in.
type SummaryHost struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	Disk       string     `json:"disk,omitempty"`
	Percent    int        `json:"percent,omitempty"`
	Updates    int        `json:"updates,omitempty"`
	LastSeenAt *time.Time `json:"last_seen_at,omitempty"`
}

// WeekAlerts counts the alerts that opened in a week.
type WeekAlerts struct {
	Opened int `json:"opened"`
	// Active ones are not over.
	Active     int            `json:"active"`
	BySeverity map[string]int `json:"by_severity"`
	// MostFrequent is the rule with the most of them, absent without any.
	MostFrequent *WeekRule `json:"most_frequent,omitempty"`
}

// WeekRule is a rule and how many alerts it opened.
type WeekRule struct {
	Name  string `json:"name"`
	Kind  string `json:"kind"`
	Count int    `json:"count"`
	// Active ones are not over; a webhook does not get them by rule.
	Active int `json:"-"`
}

// AlertsBetween counts the alerts of a project that opened at since or later
// and before until, all together and by rule, those with the most first.
func (r *AlertsRepo) AlertsBetween(ctx context.Context, projectID string, since, until time.Time) (WeekAlerts, []WeekRule, error) {
	out := WeekAlerts{BySeverity: map[string]int{}}
	rows, err := r.db.QueryContext(ctx, `SELECT rule_name, kind, severity, COUNT(*), SUM(CASE WHEN finished_at IS NULL THEN 1 ELSE 0 END)
		FROM alerts WHERE project_id = ? AND opened_at >= ? AND opened_at < ? GROUP BY rule_name, kind, severity ORDER BY rule_name, kind`,
		projectID, since.UnixMilli(), until.UnixMilli())
	if err != nil {
		return out, nil, fmt.Errorf("alerts: between: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var rules []WeekRule
	for rows.Next() {
		var of WeekRule
		var severity string
		if err := rows.Scan(&of.Name, &of.Kind, &severity, &of.Count, &of.Active); err != nil {
			return out, nil, err
		}
		out.Opened += of.Count
		out.Active += of.Active
		out.BySeverity[severity] += of.Count
		if last := len(rules) - 1; last >= 0 && rules[last].Name == of.Name && rules[last].Kind == of.Kind {
			rules[last].Count += of.Count
			rules[last].Active += of.Active
			continue
		}
		rules = append(rules, of)
	}
	if len(rules) > 0 {
		slices.SortStableFunc(rules, func(a, b WeekRule) int { return b.Count - a.Count })
		out.MostFrequent = &rules[0]
	}
	return out, rules, rows.Err()
}

// OpenedCount is how many alerts of a severity opened within alertStep.
type OpenedCount struct {
	At       time.Time
	Severity string
	Count    int
}

// alertStep divides the days of every time zone.
const alertStep = 15 * time.Minute

// AlertsOverTime counts the alerts of a project from since until before until.
func (r *AlertsRepo) AlertsOverTime(ctx context.Context, projectID string, since, until time.Time) ([]OpenedCount, error) {
	step := alertStep.Milliseconds()
	return queryRows(ctx, r.db, `SELECT step, severity, COUNT(*) FROM (
			SELECT opened_at / ? AS step, severity FROM alerts WHERE project_id = ? AND opened_at >= ? AND opened_at < ?) a
		GROUP BY step, severity ORDER BY step`, []any{step, projectID, since.UnixMilli(), until.UnixMilli()}, 0,
		func(s rowScanner) (o OpenedCount, err error) {
			var n int64
			err = s.Scan(&n, &o.Severity, &o.Count)
			o.At = time.UnixMilli(n * step)
			return o, err
		})
}

// UnfinishedAlerts returns up to limit alerts of a project that opened before
// until and are not over, the worst first, and how many there are.
func (r *AlertsRepo) UnfinishedAlerts(ctx context.Context, projectID string, until time.Time, limit int) ([]NoticedAlert, int, error) {
	const where = ` FROM alerts WHERE project_id = ? AND opened_at < ? AND finished_at IS NULL`
	all := 0
	if err := r.db.QueryRowContext(ctx, `SELECT COUNT(*)`+where, projectID, until.UnixMilli()).Scan(&all); err != nil {
		return nil, 0, fmt.Errorf("alerts: unfinished: %w", err)
	}
	out, err := queryRows(ctx, r.db, `SELECT `+alertCols+`, `+takenByName+where+` ORDER BY `+worstFirst+`, opened_at, id LIMIT ?`,
		[]any{projectID, until.UnixMilli(), limit}, 0, func(s rowScanner) (n NoticedAlert, err error) {
			n.Alert, err = scanAlert(s, &n.TakenByName)
			return n, err
		})
	return out, all, err
}

// DueSummaries returns the channels whose weekly summary is due.
func (r *AlertsRepo) DueSummaries(ctx context.Context, now time.Time) ([]*AlertChannel, error) {
	out, err := queryRows(ctx, r.db, `SELECT `+alertChannelCols+` FROM alert_channels
		WHERE enabled = 1 AND summary_next_at > 0 AND summary_next_at <= ? ORDER BY summary_next_at, id`, []any{now.UnixMilli()}, 0, scanAlertChannel)
	if err != nil {
		return nil, fmt.Errorf("alert_channels: due summaries: %w", err)
	}
	return out, nil
}

// AddSummary makes s, nil for one that is left out, a message to w and moves
// the time of the next one to next. It does nothing when that time is not
// that of w any more: then another server did it, or a user changed it.
func (r *AlertsRepo) AddSummary(ctx context.Context, w *AlertChannel, s *WeeklySummary, next, now time.Time) error {
	id, err := uuid.NewV7()
	if err != nil {
		return err
	}
	raw, err := json.Marshal(s)
	if err != nil {
		return err
	}
	return r.inTx(ctx, "add summary", func(tx *sql.Tx) error {
		n, err := execCount(ctx, tx, `UPDATE alert_channels SET summary_next_at = ? WHERE id = ? AND enabled = 1 AND summary_next_at = ?`,
			next.UnixMilli(), w.ID, w.SummaryNextAt)
		if err != nil || n == 0 || s == nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO alert_deliveries (id, channel_id, state, next_attempt_at, created_at, summary) VALUES (?, ?, '`+DeliveryPending+`', ?, ?, ?)`,
			id.String(), w.ID, now.UnixMilli(), now.UnixMilli(), string(raw))
		return err
	})
}

// HasUnsentSummary reports whether the channel has a weekly summary in a
// message not yet sent (pending or failed) that could be sent again to a new
// address: its text is a stored snapshot, not made anew at send.
func (r *AlertsRepo) HasUnsentSummary(ctx context.Context, channelID string) (bool, error) {
	var has bool
	err := r.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM alert_deliveries
		WHERE channel_id = ? AND state <> '`+DeliverySent+`' AND summary <> '')`, channelID).Scan(&has)
	if err != nil {
		return false, fmt.Errorf("alert_deliveries: unsent summary: %w", err)
	}
	return has, nil
}

// DeliverySummary returns the weekly summary that a message is, nil for
// another message.
func (r *AlertsRepo) DeliverySummary(ctx context.Context, deliveryID string) (*WeeklySummary, error) {
	var raw string
	if err := r.db.QueryRowContext(ctx, `SELECT summary FROM alert_deliveries WHERE id = ?`, deliveryID).Scan(&raw); err != nil {
		return nil, fmt.Errorf("alert_deliveries: summary: %w", err)
	}
	if raw == "" {
		return nil, nil
	}
	s := &WeeklySummary{}
	return s, json.Unmarshal([]byte(raw), s)
}
