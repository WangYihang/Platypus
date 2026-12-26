package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/WangYihang/Platypus/internal/sentence"
)

// AlertRaise says that a rule found Subject, which is unique within the
// rule.
type AlertRaise struct {
	Rule     *AlertRule
	HostID   string
	Hostname string
	Subject  string
	Severity string
	Title    string
	Detail   string
	// Texts are Title and Detail by code.
	Texts AlertTexts
	// Count is how often it was found, 1 when 0.
	Count int64
	// Once leaves an alert that is already active as it is.
	Once bool
}

// AlertResolve says that what a rule found is over.
type AlertResolve struct {
	RuleID  string
	Subject string
	Reason  sentence.Text
}

// AlertChanges is what one evaluation came to.
type AlertChanges struct {
	Raise   []AlertRaise
	Resolve []AlertResolve
	// Items is what is known of the source's items now, nil when that is
	// as before; without State only its time is new. Changed is what
	// changed since. Only CommitSource stores them.
	Items   *SourceItems
	Changed []InventoryChange
}

func (c *AlertChanges) empty() bool { return len(c.Raise)+len(c.Resolve)+len(c.Changed) == 0 }

// AlertSource is a row of alert_sources without its baseline.
type AlertSource struct {
	HostID       string
	Source       string
	ProjectID    string
	Rev          int64
	EvaluatedRev int64
}

// resolveWhere resolves the active alerts that match where, a constant.
func resolveWhere(ctx context.Context, tx *sql.Tx, where string, args []any, reason sentence.Text, ms int64) error {
	text, err := sentence.Store(reason)
	if err != nil {
		return err
	}
	if err := noteResolved(ctx, tx, where, args, ms); err != nil {
		return err
	}
	//nolint:gosec // G202: constant fragments, values bound
	_, err = tx.ExecContext(ctx, `UPDATE alerts SET state = '`+AlertResolved+`', active_key = NULL, finished_at = ?, resolved_reason = ?, resolved_text = ? WHERE `+where,
		append([]any{ms, reason.String(), text}, args...)...)
	return err
}

// PendingSources returns up to limit sources written since they were
// evaluated, in key order after the one given (nil: from the start).
func (r *AlertsRepo) PendingSources(ctx context.Context, after *AlertSource, limit int) ([]AlertSource, error) {
	if after == nil {
		after = &AlertSource{}
	}
	rows, err := r.db.QueryContext(ctx, `SELECT host_id, source, project_id, rev, evaluated_rev FROM alert_sources
		WHERE rev <> evaluated_rev AND (host_id, source) > (?, ?) ORDER BY host_id, source LIMIT ?`, after.HostID, after.Source, limit)
	if err != nil {
		return nil, fmt.Errorf("alert_sources: pending: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []AlertSource
	for rows.Next() {
		var s AlertSource
		if err := rows.Scan(&s.HostID, &s.Source, &s.ProjectID, &s.Rev, &s.EvaluatedRev); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// Baseline returns what was known of s when it was evaluated, "" before
// the first time. ErrAlertSourceMoved: that is not s.EvaluatedRev.
func (r *AlertsRepo) Baseline(ctx context.Context, s AlertSource) (string, error) {
	var baseline string
	err := r.db.QueryRowContext(ctx, `SELECT baseline FROM alert_sources WHERE host_id = ? AND source = ? AND evaluated_rev = ?`,
		s.HostID, s.Source, s.EvaluatedRev).Scan(&baseline)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrAlertSourceMoved
	}
	if err != nil {
		return "", fmt.Errorf("alert_sources: baseline: %w", err)
	}
	return baseline, nil
}

// CommitSource stores an evaluation of s: the changes, the new baseline
// (nil: as before) and that s.Rev was seen, all or nothing. It is
// ErrAlertSourceMoved when another server was first.
func (r *AlertsRepo) CommitSource(ctx context.Context, s AlertSource, baseline *string, changes AlertChanges, now time.Time) error {
	q, args := `UPDATE alert_sources SET evaluated_rev = ?`, []any{s.Rev}
	if baseline != nil {
		q += `, baseline = ?`
		args = append(args, *baseline)
	}
	set, setArgs, err := changes.Items.set()
	if err != nil {
		return fmt.Errorf("alert_sources: items: %w", err)
	}
	q += set + ` WHERE host_id = ? AND source = ? AND evaluated_rev = ?`
	args = append(append(args, setArgs...), s.HostID, s.Source, s.EvaluatedRev)
	moved := func(res sql.Result, err error) error {
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil || n > 0 {
			return err
		}
		return ErrAlertSourceMoved
	}
	if changes.empty() {
		return moved(r.db.ExecContext(ctx, q, args...))
	}
	return r.inTx(ctx, "evaluate", func(tx *sql.Tx) error {
		if err := moved(tx.ExecContext(ctx, q, args...)); err != nil {
			return err
		}
		if len(changes.Changed) > 0 {
			if err := insertInventoryChanges(ctx, tx, s, changes.Items.At, changes.Changed); err != nil {
				return err
			}
		}
		return applyAlerts(ctx, tx, changes, now)
	})
}

// Apply stores changes that no source brought.
func (r *AlertsRepo) Apply(ctx context.Context, changes AlertChanges, now time.Time) error {
	if changes.empty() {
		return nil
	}
	return r.inTx(ctx, "apply", func(tx *sql.Tx) error { return applyAlerts(ctx, tx, changes, now) })
}

func applyAlerts(ctx context.Context, tx *sql.Tx, changes AlertChanges, now time.Time) error {
	byRule := map[string][]AlertRaise{}
	for _, c := range changes.Raise {
		byRule[c.Rule.ID] = append(byRule[c.Rule.ID], c)
	}
	// In one order, so that two servers cannot wait for each other.
	for _, id := range slices.Sorted(maps.Keys(byRule)) {
		// A rule that was turned off or deleted since it was read raises
		// nothing. Writing it holds off whoever is about to do that, who
		// then resolves what is raised here.
		on, err := execCount(ctx, tx, `UPDATE alert_rules SET enabled = 1 WHERE id = ? AND enabled = 1`, id)
		if err != nil {
			return err
		}
		if on == 0 {
			continue
		}
		for chunk := range slices.Chunk(byRule[id], historyChunk) {
			if err := raiseAlerts(ctx, tx, chunk, now); err != nil {
				return err
			}
		}
	}
	return resolveAlerts(ctx, tx, changes.Resolve, now)
}

func resolveAlerts(ctx context.Context, tx *sql.Tx, resolved []AlertResolve, now time.Time) error {
	type group struct{ rule, reason string }
	subjects, reasons := map[group][]string{}, map[group]sentence.Text{}
	for _, c := range resolved {
		g := group{c.RuleID, c.Reason.String()}
		reasons[g] = c.Reason
		subjects[g] = append(subjects[g], c.Subject)
	}
	for g, all := range subjects {
		for chunk := range slices.Chunk(all, historyChunk) {
			in, args := inList(chunk)
			if err := resolveWhere(ctx, tx, `rule_id = ? AND active_key IN (`+in+`)`, append([]any{g.rule}, args...), reasons[g], now.UnixMilli()); err != nil {
				return err
			}
		}
	}
	return nil
}

// raiseAlerts stores what one rule found: on the active alert of the
// same subject, on one that finished within the cooldown, which opens
// again, or as a new alert.
func raiseAlerts(ctx context.Context, tx *sql.Tx, raised []AlertRaise, now time.Time) error {
	rule, ms := raised[0].Rule, now.UnixMilli()
	subjects := make([]string, len(raised))
	for i, c := range raised {
		subjects[i] = c.Subject
	}
	known, err := knownAlerts(ctx, tx, rule.ID, subjects, ms-rule.CooldownSec*1000)
	if err != nil {
		return err
	}
	var rows [][]any
	var added []string
	for _, c := range raised {
		if k := known[c.Subject]; k != nil {
			if err := continueAlert(ctx, tx, k, c, ms); err != nil {
				return err
			}
			continue
		}
		id, err := uuid.NewV7()
		if err != nil {
			return err
		}
		texts, err := sentence.Store(c.Texts)
		if err != nil {
			return err
		}
		rows = append(rows, []any{
			id.String(), rule.ProjectID, rule.ID, rule.Name, rule.Kind, c.HostID, plainText(c.Hostname), c.Subject, c.Subject,
			AlertOpen, c.Severity, plainText(c.Title), plainText(c.Detail), texts, max(c.Count, 1), ms, ms,
		})
		added = append(added, id.String())
	}
	if len(added) == 0 {
		return nil
	}
	_, err = insertRows(ctx, tx, "alerts", `id, project_id, rule_id, rule_name, kind, host_id, hostname, subject, active_key,
		state, severity, title, detail, texts, count, opened_at, last_seen_at`, "ON CONFLICT DO NOTHING", rows)
	if err != nil {
		return err
	}
	return noteOpened(ctx, tx, added, ms)
}

// continueAlert stores c on k, and opens k again when it had finished.
func continueAlert(ctx context.Context, tx *sql.Tx, k *knownAlert, c AlertRaise, ms int64) error {
	if k.active && c.Once {
		return nil
	}
	// An acknowledged alert stays so until it finishes or gets worse.
	state, unack := AlertOpen, `, acknowledged_at = NULL, acknowledged_by = ''`
	if k.active && k.state == AlertAcknowledged && severityRank(c.Severity) >= severityRank(k.severity) {
		state, unack = AlertAcknowledged, ``
	}
	if k.state == AlertAcknowledged && state == AlertOpen {
		unack += `, taken_by = '', taken_at = 0` // whoever had it was done with it
	}
	texts, err := sentence.Store(c.Texts)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE alerts SET active_key = subject, finished_at = NULL, resolved_reason = '', resolved_text = '', state = ?,
		severity = ?, title = ?, detail = ?, texts = ?, count = count + ?, last_seen_at = ?`+unack+` WHERE id = ?`,
		state, c.Severity, plainText(c.Title), plainText(c.Detail), texts, max(c.Count, 1), ms, k.id); err != nil || k.active {
		return err
	}
	return noteReopened(ctx, tx, k.id, ms)
}

type knownAlert struct {
	id, state, severity string
	active              bool
}

// knownAlerts finds the alert to continue per subject: the active one,
// else the last that finished at finishedFrom or later.
func knownAlerts(ctx context.Context, tx *sql.Tx, ruleID string, subjects []string, finishedFrom int64) (map[string]*knownAlert, error) {
	in, args := inList(subjects)
	//nolint:gosec // G202: placeholders only
	rows, err := tx.QueryContext(ctx, `SELECT subject, id, state, severity, finished_at IS NULL FROM alerts
		WHERE rule_id = ? AND subject IN (`+in+`) AND (finished_at IS NULL OR finished_at >= ?)
		ORDER BY COALESCE(finished_at, 0) DESC`, append(append([]any{ruleID}, args...), finishedFrom)...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := map[string]*knownAlert{}
	for rows.Next() {
		var subject string
		k := &knownAlert{}
		if err := rows.Scan(&subject, &k.id, &k.state, &k.severity, &k.active); err != nil {
			return nil, err
		}
		if out[subject] == nil || k.active {
			out[subject] = k
		}
	}
	return out, rows.Err()
}

// OfflineHost is a host and when it was last seen.
type OfflineHost struct {
	ID         string
	Name       string
	LastSeenAt time.Time
}

// OfflineHosts returns up to limit approved hosts in rule's scope that
// were last seen in [from, before) and have no active alert of the rule,
// in the order of their ids after the one given.
func (r *AlertsRepo) OfflineHosts(ctx context.Context, rule *AlertRule, from, before time.Time, after string, limit int) ([]OfflineHost, error) {
	scope, scopeArgs := rule.Scope.sql()
	args := append([]any{rule.ProjectID, after, from.UTC(), before.UTC(), rule.ID}, scopeArgs...)
	//nolint:gosec // G202: constant fragments, values bound
	rows, err := r.db.QueryContext(ctx, `SELECT id, `+hostNameExpr+`, last_seen_at FROM hosts
		WHERE project_id = ? AND id > ? AND archived_at IS NULL AND approval_status = 'approved' AND last_seen_at >= ? AND last_seen_at < ?
		AND NOT EXISTS (SELECT 1 FROM alerts a WHERE a.rule_id = ? AND a.active_key = hosts.id)`+scope+` ORDER BY id LIMIT ?`,
		append(args, limit)...)
	if err != nil {
		return nil, fmt.Errorf("alerts: offline hosts: %w", err)
	}
	return scanOfflineHosts(rows)
}

func scanOfflineHosts(rows *sql.Rows) ([]OfflineHost, error) {
	defer func() { _ = rows.Close() }()
	var out []OfflineHost
	for rows.Next() {
		var h OfflineHost
		if err := rows.Scan(&h.ID, &h.Name, &h.LastSeenAt); err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

// ReturnedHosts returns the hosts with an active alert of the offline
// rule that were seen at seenFrom or later.
func (r *AlertsRepo) ReturnedHosts(ctx context.Context, ruleID string, seenFrom time.Time) ([]string, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT h.id FROM alerts a JOIN hosts h ON h.id = a.host_id
		WHERE a.kind = '`+AlertHostOffline+`' AND a.active_key IS NOT NULL AND a.rule_id = ? AND h.last_seen_at >= ?`,
		ruleID, seenFrom.UTC())
	if err != nil {
		return nil, fmt.Errorf("alerts: returned hosts: %w", err)
	}
	return scanStrings(rows)
}

// DirectHosts returns the hosts with an active alert of a host_indirect rule
// whose last link went to the server directly.
func (r *AlertsRepo) DirectHosts(ctx context.Context, ruleID string) ([]string, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT a.host_id FROM alerts a JOIN host_relay h ON h.host_id = a.host_id
		WHERE a.active_key IS NOT NULL AND a.rule_id = ? AND h.next_agent_id = ''`, ruleID)
	if err != nil {
		return nil, fmt.Errorf("alerts: direct hosts: %w", err)
	}
	return scanStrings(rows)
}

// ActiveSubjects returns the subjects of the active alerts of a rule, by
// host.
func (r *AlertsRepo) ActiveSubjects(ctx context.Context, ruleID string) (map[string][]string, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT host_id, active_key FROM alerts WHERE rule_id = ? AND active_key IS NOT NULL`, ruleID)
	if err != nil {
		return nil, fmt.Errorf("alerts: active subjects: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string][]string{}
	for rows.Next() {
		var host, subject string
		if err := rows.Scan(&host, &subject); err != nil {
			return nil, err
		}
		out[host] = append(out[host], subject)
	}
	return out, rows.Err()
}
