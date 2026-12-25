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
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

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

// AlertRule is a row of alert_rules. Times are Unix milliseconds.
type AlertRule struct {
	ID        string
	ProjectID string
	Kind      string
	// Builtin: the project's own rule of its kind, which cannot be
	// deleted.
	Builtin bool
	Name    string
	Enabled bool
	// ActiveFrom: what happened before does not count.
	ActiveFrom  int64
	Severity    string
	Params      string
	Scope       AlertScope
	CooldownSec int64
	CreatedBy   string
	CreatedAt   int64
	UpdatedBy   string
	UpdatedAt   int64
	// LastAlertAt is when the rule's latest alert was last seen, 0
	// without one. RulesPage and Rule fill it.
	LastAlertAt int64
}

// AlertScope selects the hosts of a rule: with Tag, unless it is empty,
// and without NotTag. A tag is a key, or key=value.
type AlertScope struct {
	Tag    string `json:"tag,omitempty"`
	NotTag string `json:"not_tag,omitempty"`
}

// ParseTagFilter reads a tag as AlertScope has it.
func ParseTagFilter(s string) TagFilter {
	key, value, _ := strings.Cut(s, "=")
	return TagFilter{Key: key, Value: value}
}

// Matches says whether a host with these tags is in the scope.
func (s AlertScope) Matches(tags []HostTag) bool {
	has := func(want string) bool {
		f := ParseTagFilter(want)
		return slices.ContainsFunc(tags, func(t HostTag) bool {
			return t.Key == f.Key && (f.Value == "" || t.Value == f.Value)
		})
	}
	return (s.Tag == "" || has(s.Tag)) && (s.NotTag == "" || !has(s.NotTag))
}

// sql is Matches as a WHERE fragment on hosts, starting with " AND".
func (s AlertScope) sql() (string, []any) {
	var q string
	var args []any
	if s.Tag != "" {
		q, args = tagFilterSQL([]TagFilter{ParseTagFilter(s.Tag)})
	}
	if s.NotTag != "" {
		not, a := tagFilterSQL([]TagFilter{ParseTagFilter(s.NotTag)})
		q += ` AND NOT (` + strings.TrimPrefix(not, " AND ") + `)`
		args = append(args, a...)
	}
	return q, args
}

// within is sql for the hosts of reach only.
func (s AlertScope) within(reach HostReach) (string, []any) {
	q, args := s.sql()
	reached, reachArgs := reach.ofHosts()
	return q + reached, append(args, reachArgs...)
}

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

// AlertsRepo stores alert rules, alerts and what they were evaluated on.
type AlertsRepo struct{ db *sql.DB }

// Alerts returns the alerts repository.
func (db *DB) Alerts() *AlertsRepo { return &AlertsRepo{db: db.DB} }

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

// ---------- rules ----------

const alertRuleCols = `id, project_id, kind, builtin IS NOT NULL, name, enabled, active_from, severity, params, scope,
	cooldown_sec, created_by, created_at, updated_by, updated_at`

// alertRuleLast follows alertRuleCols where LastAlertAt is wanted.
const alertRuleLast = `, COALESCE((SELECT MAX(a.last_seen_at) FROM alerts a WHERE a.rule_id = alert_rules.id), 0)`

func scanAlertRule(s rowScanner, extra ...any) (*AlertRule, error) {
	r := &AlertRule{}
	var scope string
	if err := s.Scan(append([]any{
		&r.ID, &r.ProjectID, &r.Kind, &r.Builtin, &r.Name, &r.Enabled, &r.ActiveFrom, &r.Severity, &r.Params, &scope,
		&r.CooldownSec, &r.CreatedBy, &r.CreatedAt, &r.UpdatedBy, &r.UpdatedAt,
	}, extra...)...); err != nil {
		return nil, err
	}
	if err := json.Unmarshal([]byte(scope), &r.Scope); err != nil {
		return nil, fmt.Errorf("scope of rule %s: %w", r.ID, err)
	}
	return r, nil
}

func scanAlertRuleLast(s rowScanner) (*AlertRule, error) {
	var last int64
	r, err := scanAlertRule(s, &last)
	if err == nil {
		r.LastAlertAt = last
	}
	return r, err
}

// EnsureBuiltinRules gives the project, or every project when projectID
// is "", the built-in rules it does not have yet, one per kind of rules.
func (r *AlertsRepo) EnsureBuiltinRules(ctx context.Context, projectID string, rules []AlertRule, now time.Time) error {
	rows, err := r.db.QueryContext(ctx, `SELECT p.id FROM projects p WHERE (? = '' OR p.id = ?)
		AND (SELECT COUNT(*) FROM alert_rules a WHERE a.project_id = p.id AND a.builtin IS NOT NULL) < ?`,
		projectID, projectID, len(rules))
	if err != nil {
		return fmt.Errorf("alert_rules: projects: %w", err)
	}
	projects, err := scanStrings(rows)
	if err != nil {
		return fmt.Errorf("alert_rules: projects: %w", err)
	}
	for _, pid := range projects {
		values := make([][]any, len(rules))
		for i, b := range rules {
			id, err := uuid.NewV7()
			if err != nil {
				return err
			}
			ms := now.UnixMilli()
			values[i] = []any{id.String(), pid, b.Kind, b.Kind, b.Name, boolInt(b.Enabled), ms, b.Severity, b.Params, `{}`, b.CooldownSec, ms, ms}
		}
		if err := r.inTx(ctx, "built-in rules", func(tx *sql.Tx) error {
			_, err := insertRows(ctx, tx, "alert_rules",
				"id, project_id, kind, builtin, name, enabled, active_from, severity, params, scope, cooldown_sec, created_at, updated_at",
				"ON CONFLICT DO NOTHING", values)
			return err
		}); err != nil {
			return err
		}
	}
	return nil
}

// scanStrings reads and closes rows of one text column.
func scanStrings(rows *sql.Rows) ([]string, error) {
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// RulesPage returns one page of the project's rules of these kinds, the
// oldest first, so the built-in ones lead.
func (r *AlertsRepo) RulesPage(ctx context.Context, projectID string, kinds []string, page PageOpts) ([]*AlertRule, string, error) {
	if len(kinds) == 0 {
		return []*AlertRule{}, "", nil
	}
	by := listOrder{name: "created", expr: "created_at", parse: anyKey(keyInt)}
	in, kindArgs := inList(kinds)
	q := `SELECT ` + alertRuleCols + alertRuleLast + ` FROM alert_rules WHERE project_id = ? AND kind IN (` + in + `)`
	args := append([]any{projectID}, kindArgs...)
	after, afterArgs, err := by.after(page.Cursor)
	if err != nil {
		return nil, "", err
	}
	if after != "" {
		q += ` AND ` + after
		args = append(args, afterArgs...)
	}
	rules, next, err := queryPage(ctx, r.db, q+by.sql(), args, page.Size(), scanAlertRuleLast,
		func(a *AlertRule) []string { return by.cursor(intKey(a.CreatedAt), a.ID) })
	if err != nil {
		return nil, "", fmt.Errorf("alert_rules: list: %w", err)
	}
	return rules, next, nil
}

// Rule returns a rule, or ErrNotFound.
func (r *AlertsRepo) Rule(ctx context.Context, id string) (*AlertRule, error) {
	rule, err := scanAlertRuleLast(r.db.QueryRowContext(ctx, `SELECT `+alertRuleCols+alertRuleLast+` FROM alert_rules WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("alert_rules: get: %w", err)
	}
	return rule, nil
}

// EnabledRules returns the rules that are on, of every project.
func (r *AlertsRepo) EnabledRules(ctx context.Context) ([]*AlertRule, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT `+alertRuleCols+` FROM alert_rules WHERE enabled = 1 ORDER BY created_at, id`)
	if err != nil {
		return nil, fmt.Errorf("alert_rules: enabled: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []*AlertRule
	for rows.Next() {
		rule, err := scanAlertRule(rows)
		if err != nil {
			return nil, fmt.Errorf("alert_rules: enabled: %w", err)
		}
		out = append(out, rule)
	}
	return out, rows.Err()
}

// ErrTooManyAlertRules: the project has as many rules as it may have.
var ErrTooManyAlertRules = errors.New("alert_rules: too many")

// CreateRule stores a new rule, active from now on, and sets its id. The
// project may have most rules in all. It is ErrUnknownChannel when one of
// channels is not the project's.
func (r *AlertsRepo) CreateRule(ctx context.Context, rule *AlertRule, channels []string, most int, by string, now time.Time) error {
	id, err := uuid.NewV7()
	if err != nil {
		return err
	}
	scope, err := json.Marshal(rule.Scope)
	if err != nil {
		return err
	}
	ms := now.UnixMilli()
	rule.ID = id.String()
	return r.inTx(ctx, "create rule", func(tx *sql.Tx) error {
		if err := mayWrite(ctx, tx); err != nil {
			return err
		}
		n, err := execCount(ctx, tx, `INSERT INTO alert_rules
			(id, project_id, kind, name, enabled, active_from, severity, params, scope, cooldown_sec, created_by, created_at, updated_by, updated_at)
			SELECT ?, id, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ? FROM projects
			 WHERE id = ? AND (SELECT COUNT(*) FROM alert_rules WHERE project_id = ?) < ?`,
			rule.ID, rule.Kind, rule.Name, boolInt(rule.Enabled), ms, rule.Severity, rule.Params, string(scope), rule.CooldownSec, by, ms, by, ms,
			rule.ProjectID, rule.ProjectID, most)
		if err != nil || n == 0 {
			return cmp.Or(err, ErrTooManyAlertRules)
		}
		return setRuleChannels(ctx, tx, rule, channels)
	})
}

// UpdateRule stores the name, severity, parameters, scope and Enabled of
// rule. Turning it on is for what happens from now on; turning it off
// resolves its active alerts. Other changes leave them as they are.
// channels replaces where it sends its alerts, unless it is nil.
func (r *AlertsRepo) UpdateRule(ctx context.Context, rule *AlertRule, channels *[]string, by string, now time.Time) error {
	scope, err := json.Marshal(rule.Scope)
	if err != nil {
		return err
	}
	return r.inTx(ctx, "update rule", func(tx *sql.Tx) error {
		if err := mayWrite(ctx, tx); err != nil {
			return err
		}
		ms, on := now.UnixMilli(), boolInt(rule.Enabled)
		if _, err := tx.ExecContext(ctx, `UPDATE alert_rules SET name = ?, severity = ?, params = ?, scope = ?, updated_by = ?, updated_at = ?,
			active_from = CASE WHEN enabled = 0 AND ? = 1 THEN ? ELSE active_from END, enabled = ? WHERE id = ?`,
			rule.Name, rule.Severity, rule.Params, string(scope), by, ms, on, ms, on, rule.ID); err != nil {
			return err
		}
		if channels != nil {
			if err := setRuleChannels(ctx, tx, rule, *channels); err != nil {
				return err
			}
		}
		if rule.Enabled {
			return nil
		}
		return resolveRule(ctx, tx, rule.ID, sentence.Of("rule_off", "The rule was turned off."), ms)
	})
}

// DeleteRule deletes a rule that is not built in and resolves its active
// alerts; its alerts stay. It is ErrNotFound without such a rule.
func (r *AlertsRepo) DeleteRule(ctx context.Context, id string, now time.Time) error {
	return r.inTx(ctx, "delete rule", func(tx *sql.Tx) error {
		n, err := execCount(ctx, tx, `DELETE FROM alert_rules WHERE id = ? AND builtin IS NULL`, id)
		if err != nil {
			return err
		}
		if n == 0 {
			return ErrNotFound
		}
		return resolveRule(ctx, tx, id, sentence.Of("rule_deleted", "The rule was deleted."), now.UnixMilli())
	})
}

func resolveRule(ctx context.Context, tx *sql.Tx, id string, reason sentence.Text, ms int64) error {
	return resolveWhere(ctx, tx, `rule_id = ? AND active_key IS NOT NULL`, []any{id}, reason, ms)
}

// ---------- alerts ----------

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

// ---------- evaluation ----------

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
