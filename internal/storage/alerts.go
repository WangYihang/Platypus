package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/WangYihang/Platypus/internal/sentence"
)

// Kinds of alert rules. internal/alerts has what each looks for.
const (
	AlertSSHKeyAdded        = "ssh_key_added"
	AlertLoginAfterFailures = "login_after_failures"
	AlertFindingNew         = "finding_new"
	AlertLoginFailures      = "login_failures"
	AlertHostOffline        = "host_offline"
	AlertUsageHigh          = "usage_high"
	AlertHostHealth         = "host_health"
	AlertOomKill            = "oom_kill"
	AlertItemNew            = "item_new"
	AlertMachineChanged     = "machine_changed"
	AlertFileChanged        = "file_changed"
	AlertServiceFailed      = "service_failed"
	// AlertScriptFailed: a scheduled run of a script failed. It is about a
	// script, which is the subject, and no host.
	AlertScriptFailed     = "script_failed"
	AlertBackupProblem    = "backup_problem"
	AlertHostIndirect     = "host_indirect"
	AlertVulnerabilityNew = "vulnerability_new"
	AlertDiskFilling      = "disk_filling"
)

// alertEventKinds is the SQL list of the kinds whose alerts are about
// something that happened and cannot end: acknowledging finishes them.
const alertEventKinds = `'` + AlertSSHKeyAdded + `', '` + AlertLoginAfterFailures + `', '` + AlertLoginFailures + `', '` + AlertItemNew + `', '` + AlertMachineChanged + `'`

// States of an alert.
const (
	AlertOpen         = "open"
	AlertAcknowledged = "acknowledged"
	AlertResolved     = "resolved"
)

// AlertStates lists every state of an alert.
var AlertStates = []string{AlertOpen, AlertAcknowledged, AlertResolved}

// Sources of alert_sources: the inventory kinds of the same name, the
// security scan, host_oom_kills, and every kind that HasFindings.
const (
	AlertSourceSSHAudit     = InventoryKindSSHAudit
	AlertSourceAuthEvents   = InventoryKindAuthEvents
	AlertSourceSecurityScan = "security_scan"
	AlertSourceOomKills     = "oom_kills"
	AlertSourceFiles        = InventoryKindFileIntegrity
	// AlertSourceMachine: a host runs on another machine (noteOtherMachine).
	AlertSourceMachine = "machine"
)

// ErrAlertSourceMoved: another server has evaluated the source since it
// was read.
var ErrAlertSourceMoved = errors.New("alert_sources: evaluated by another server meanwhile")

// Alert is a row of alerts. Times are Unix milliseconds, 0 when unset.
type Alert struct {
	ID        string
	ProjectID string
	RuleID    string
	RuleName  string
	Kind      string
	HostID    string
	Hostname  string
	// Subject is what it is about, unique within the rule.
	Subject        string
	State          string
	Severity       string
	Title          string
	Detail         string
	Count          int64
	OpenedAt       int64
	LastSeenAt     int64
	AcknowledgedAt int64
	AcknowledgedBy string
	FinishedAt     int64
	ResolvedReason string
	// TakenBy works on it since TakenAt, "" for nobody. It stays when the
	// alert ends.
	TakenBy string
	TakenAt int64
	Texts   AlertTexts
}

// AlertTexts are the texts of an alert by code, for the web UI. An alert
// that an older server stored has none.
type AlertTexts struct {
	Title          sentence.Text `json:"title,omitempty"`
	Detail         sentence.Text `json:"detail,omitempty"`
	ResolvedReason sentence.Text `json:"resolved_reason,omitempty"`
}

// AlertsRepo stores alert rules, alerts and what they were evaluated on.
type AlertsRepo struct{ db *Pool }

// Alerts returns the alerts repository.
func (db *DB) Alerts() *AlertsRepo { return &AlertsRepo{db: db.Pool} }

func (r *AlertsRepo) inTx(ctx context.Context, what string, fn func(tx *sql.Tx) error) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("alerts: %s: %w", what, err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := fn(tx); err != nil {
		return fmt.Errorf("alerts: %s: %w", what, err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("alerts: %s: commit: %w", what, err)
	}
	return nil
}

const alertCols = `id, project_id, rule_id, rule_name, kind, host_id, hostname, subject, state, severity, title, detail, count,
	opened_at, last_seen_at, COALESCE(acknowledged_at, 0), acknowledged_by, COALESCE(finished_at, 0), resolved_reason,
	taken_by, taken_at, texts, resolved_text`

func scanAlertRow(s rowScanner) (*Alert, error) { return scanAlert(s) }

func scanAlert(s rowScanner, extra ...any) (*Alert, error) {
	a := &Alert{}
	var texts, resolved string
	err := s.Scan(append([]any{&a.ID, &a.ProjectID, &a.RuleID, &a.RuleName, &a.Kind, &a.HostID, &a.Hostname, &a.Subject, &a.State, &a.Severity,
		&a.Title, &a.Detail, &a.Count, &a.OpenedAt, &a.LastSeenAt, &a.AcknowledgedAt, &a.AcknowledgedBy, &a.FinishedAt, &a.ResolvedReason,
		&a.TakenBy, &a.TakenAt, &texts, &resolved}, extra...)...)
	return a, errors.Join(err, sentence.Load(texts, &a.Texts), sentence.Load(resolved, &a.Texts.ResolvedReason))
}

// AlertFilter selects a project's alerts. Kinds are the kinds to list,
// none lists nothing; what else is empty selects all.
type AlertFilter struct {
	ProjectID  string
	Kinds      []string
	States     []string
	Severities []string
	HostID     string
	RuleID     string
	// SeenFrom and SeenBefore bound when an alert was last seen, in
	// Unix milliseconds.
	SeenFrom   int64
	SeenBefore int64
	// ByOpened orders and pages by when an alert opened, not by when it was
	// last seen. OpenedFrom bounds that, in Unix milliseconds.
	ByOpened   bool
	OpenedFrom int64
	// Query is a case-insensitive substring of the title.
	Query string
	PageOpts
}

func (f AlertFilter) order() (string, func(*Alert) []string) {
	if f.ByOpened {
		return "opened_at", (*Alert).openedKey
	}
	return "last_seen_at", func(a *Alert) []string { return []string{intKey(a.LastSeenAt), a.ID} }
}

func (a *Alert) openedKey() []string { return []string{intKey(a.OpenedAt), a.ID} }

func (f AlertFilter) where(reach HostReach) (string, []any) {
	reached, args := reach.ofRows("alerts")
	q, args := `project_id = ?`+reached, append([]any{f.ProjectID}, args...)
	for _, in := range [...]struct {
		col  string
		vals []string
	}{{"kind", f.Kinds}, {"state", f.States}, {"severity", f.Severities}} {
		if len(in.vals) > 0 {
			list, a := inList(in.vals)
			q += ` AND ` + in.col + ` IN (` + list + `)`
			args = append(args, a...)
		}
	}
	for _, eq := range [...]struct{ col, val string }{{"host_id", f.HostID}, {"rule_id", f.RuleID}} {
		if eq.val != "" {
			q += ` AND ` + eq.col + ` = ?`
			args = append(args, eq.val)
		}
	}
	if f.SeenFrom > 0 {
		q += ` AND last_seen_at >= ?`
		args = append(args, f.SeenFrom)
	}
	if f.SeenBefore > 0 {
		q += ` AND last_seen_at < ?`
		args = append(args, f.SeenBefore)
	}
	if f.OpenedFrom > 0 {
		q += ` AND opened_at >= ?`
		args = append(args, f.OpenedFrom)
	}
	return anyLike(q, args, f.Query, []string{"title"})
}

// List returns one page of f's alerts about hosts in reach, the last seen first, or the last opened.
func (r *AlertsRepo) List(ctx context.Context, reach HostReach, f AlertFilter) ([]*Alert, string, error) {
	if len(f.Kinds) == 0 {
		return []*Alert{}, "", nil
	}
	where, args := f.where(reach)
	col, key := f.order()
	after, afterArgs, err := afterKeyID(f.Cursor, col, "id", keyInt)
	if err != nil {
		return nil, "", err
	}
	if after != "" {
		where += ` AND ` + after
		args = append(args, afterArgs...)
	}
	alerts, next, err := queryPage(ctx, r.db,
		`SELECT `+alertCols+` FROM alerts WHERE `+where+` ORDER BY `+col+` DESC, id DESC`, args, f.Size(), scanAlertRow, key)
	if err != nil {
		return nil, "", fmt.Errorf("alerts: list: %w", err)
	}
	for _, a := range alerts {
		a.HideOtherHosts(reach)
	}
	return alerts, next, nil
}

// Count is how many alerts List has over all its pages.
func (r *AlertsRepo) Count(ctx context.Context, reach HostReach, f AlertFilter) (int, error) {
	if len(f.Kinds) == 0 {
		return 0, nil
	}
	where, args := f.where(reach)
	n := 0
	if err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM alerts WHERE `+where, args...).Scan(&n); err != nil {
		return 0, fmt.Errorf("alerts: count: %w", err)
	}
	return n, nil
}

// Get returns an alert, or ErrNotFound.
func (r *AlertsRepo) Get(ctx context.Context, id string) (*Alert, error) {
	a, err := scanAlert(r.db.QueryRowContext(ctx, `SELECT `+alertCols+` FROM alerts WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("alerts: get: %w", err)
	}
	return a, nil
}

// OpenBySeverity counts the project's open alerts of these kinds about hosts in
// reach.
func (r *AlertsRepo) OpenBySeverity(ctx context.Context, reach HostReach, projectID string, kinds []string) (map[string]int, error) {
	out := map[string]int{}
	if len(kinds) == 0 {
		return out, nil
	}
	where, args := AlertFilter{ProjectID: projectID, Kinds: kinds, States: []string{AlertOpen}}.where(reach)
	rows, err := r.db.QueryContext(ctx, `SELECT severity, COUNT(*) FROM alerts WHERE `+where+` GROUP BY severity`, args...) //nolint:gosec // G202: constant fragments, values bound
	if err != nil {
		return nil, fmt.Errorf("alerts: count: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var severity string
		var n int
		if err := rows.Scan(&severity, &n); err != nil {
			return nil, err
		}
		out[severity] = n
	}
	return out, rows.Err()
}

// HostAlerts are the open alerts of a host of one severity.
type HostAlerts struct {
	HostID   string
	Severity string
	Open     int
}

// OpenByHost counts the project's open alerts of these kinds that are about a
// host in reach, by host and severity.
func (r *AlertsRepo) OpenByHost(ctx context.Context, reach HostReach, projectID string, kinds []string) ([]HostAlerts, error) {
	if len(kinds) == 0 {
		return nil, nil
	}
	where, args := AlertFilter{ProjectID: projectID, Kinds: kinds, States: []string{AlertOpen}}.where(reach)
	rows, err := r.db.QueryContext(ctx, `SELECT host_id, severity, COUNT(*) FROM alerts WHERE `+where+` AND host_id <> '' GROUP BY host_id, severity`, args...) //nolint:gosec // G202: constant fragments, values bound
	if err != nil {
		return nil, fmt.Errorf("alerts: count by host: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []HostAlerts
	for rows.Next() {
		var a HostAlerts
		if err := rows.Scan(&a.HostID, &a.Severity, &a.Open); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// Worst are the n most severe open alerts of these kinds about hosts in reach,
// severities[0] first, and of one severity the last opened first.
func (r *AlertsRepo) Worst(ctx context.Context, reach HostReach, projectID string, kinds, severities []string, n int) ([]*Alert, error) {
	if len(kinds) == 0 {
		return nil, nil
	}
	where, args := AlertFilter{ProjectID: projectID, Kinds: kinds, States: []string{AlertOpen}}.where(reach)
	rank := `CASE severity`
	for i, severity := range severities {
		rank += ` WHEN ? THEN ` + strconv.Itoa(i)
		args = append(args, severity)
	}
	rank += ` ELSE ` + strconv.Itoa(len(severities)) + ` END`
	rows, err := r.db.QueryContext(ctx, `SELECT `+alertCols+` FROM alerts WHERE `+where+` ORDER BY `+rank+`, opened_at DESC, id DESC LIMIT `+strconv.Itoa(n), args...) //nolint:gosec // G202: constant fragments, values bound
	if err != nil {
		return nil, fmt.Errorf("alerts: worst: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []*Alert
	for rows.Next() {
		a, err := scanAlertRow(rows)
		if err != nil {
			return nil, fmt.Errorf("alerts: worst: %w", err)
		}
		a.HideOtherHosts(reach)
		out = append(out, a)
	}
	return out, rows.Err()
}

// Acknowledge marks the open ones of ids as seen by user and returns how
// many that were. Unless every id is an alert of the project, about a host in
// reach and of one of these kinds nothing changes, and the error is ErrNotFound.
func (r *AlertsRepo) Acknowledge(ctx context.Context, reach HostReach, projectID string, kinds, ids []string, user string, now time.Time) (int64, error) {
	in, idArgs := inList(ids)
	var n int64
	err := r.inTx(ctx, "acknowledge", func(tx *sql.Tx) error {
		if err := checkAlerts(ctx, tx, reach, projectID, kinds, ids); err != nil {
			return err
		}
		ms := now.UnixMilli()
		var err error
		n, err = execCount(ctx, tx, `UPDATE alerts SET state = '`+AlertAcknowledged+`', acknowledged_at = ?, acknowledged_by = ?,
			active_key  = CASE WHEN kind IN (`+alertEventKinds+`) THEN NULL ELSE active_key END,
			finished_at = CASE WHEN kind IN (`+alertEventKinds+`) THEN ? ELSE finished_at END
			WHERE state = '`+AlertOpen+`' AND id IN (`+in+`)`, append([]any{ms, user, ms}, idArgs...)...)
		return err
	})
	return n, err
}

// LastOfSubjects returns the latest alert of a rule by subject.
func (r *AlertsRepo) LastOfSubjects(ctx context.Context, ruleID string) (map[string]*Alert, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT `+alertCols+` FROM alerts a WHERE rule_id = ? AND id = (
		SELECT id FROM alerts WHERE rule_id = a.rule_id AND subject = a.subject ORDER BY opened_at DESC, id DESC LIMIT 1)`, ruleID)
	if err != nil {
		return nil, fmt.Errorf("alerts: last of subjects: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]*Alert{}
	for rows.Next() {
		a, err := scanAlert(rows)
		if err != nil {
			return nil, err
		}
		out[a.Subject] = a
	}
	return out, rows.Err()
}

// DeleteFinishedOlderThan deletes the alerts that finished before cutoff.
func (r *AlertsRepo) DeleteFinishedOlderThan(ctx context.Context, cutoff time.Time) (int64, error) {
	return deleteWhere(ctx, r.db, "alerts", `finished_at < ?`, []any{cutoff.UnixMilli()}, 0)
}

// LatestOpen returns when the last open alert of kind was last seen on each
// host, in Unix milliseconds: those since then, the newest limit hosts.
func (r *AlertsRepo) LatestOpen(ctx context.Context, kind string, since time.Time, limit int) (map[string]int64, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT host_id, MAX(last_seen_at) FROM alerts
		 WHERE kind = ? AND active_key IS NOT NULL AND state = '`+AlertOpen+`' AND last_seen_at > ?
		 GROUP BY host_id ORDER BY 2 DESC, host_id LIMIT ?`, kind, since.UnixMilli(), limit)
	if err != nil {
		return nil, fmt.Errorf("alerts: latest open: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]int64{}
	for rows.Next() {
		var host string
		var at int64
		if err := rows.Scan(&host, &at); err != nil {
			return nil, err
		}
		out[host] = at
	}
	return out, rows.Err()
}

// ResolveGone resolves the active alerts of hosts that were archived or
// deleted, and returns the projects that had some.
func (r *AlertsRepo) ResolveGone(ctx context.Context, now time.Time) ([]string, error) {
	const gone = `active_key IS NOT NULL AND host_id <> '' AND NOT EXISTS (SELECT 1 FROM hosts h WHERE h.id = alerts.host_id AND h.archived_at IS NULL)`
	// Looking first spares the write lock.
	rows, err := r.db.QueryContext(ctx, `SELECT DISTINCT project_id FROM alerts WHERE `+gone)
	if err != nil {
		return nil, fmt.Errorf("alerts: hosts that are gone: %w", err)
	}
	projects, err := scanStrings(rows)
	if err != nil || len(projects) == 0 {
		return nil, err
	}
	return projects, r.inTx(ctx, "hosts that are gone", func(tx *sql.Tx) error {
		return resolveWhere(ctx, tx, gone, nil, sentence.Of("host_archived", "The host was archived."), now.UnixMilli())
	})
}
