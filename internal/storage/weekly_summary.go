package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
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
	// Active ones are not resolved.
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
}

// AlertsSince counts the alerts of a project that opened at since or later.
func (r *AlertsRepo) AlertsSince(ctx context.Context, projectID string, since time.Time) (WeekAlerts, error) {
	out := WeekAlerts{BySeverity: map[string]int{}}
	rows, err := r.db.QueryContext(ctx, `SELECT rule_name, kind, severity, COUNT(*), SUM(CASE WHEN state = '`+AlertResolved+`' THEN 0 ELSE 1 END)
		FROM alerts WHERE project_id = ? AND opened_at >= ? GROUP BY rule_name, kind, severity ORDER BY rule_name, kind`, projectID, since.UnixMilli())
	if err != nil {
		return out, fmt.Errorf("alerts: since: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var rule WeekRule
	for rows.Next() {
		var of WeekRule
		var severity string
		var active int
		if err := rows.Scan(&of.Name, &of.Kind, &severity, &of.Count, &active); err != nil {
			return out, err
		}
		out.Opened += of.Count
		out.Active += active
		out.BySeverity[severity] += of.Count
		if of.Name == rule.Name && of.Kind == rule.Kind {
			of.Count += rule.Count
		}
		rule = of
		if out.MostFrequent == nil || rule.Count > out.MostFrequent.Count {
			most := rule
			out.MostFrequent = &most
		}
	}
	return out, rows.Err()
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
