package storage

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/WangYihang/Platypus/internal/sentence"
)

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
	return r.enabledRules(ctx, "")
}

// ChannelRules returns the rules that are on and send to a channel.
func (r *AlertsRepo) ChannelRules(ctx context.Context, channelID string) ([]*AlertRule, error) {
	return r.enabledRules(ctx, ` AND id IN (SELECT rule_id FROM alert_rule_channels WHERE channel_id = ?)`, channelID)
}

func (r *AlertsRepo) enabledRules(ctx context.Context, where string, args ...any) ([]*AlertRule, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT `+alertRuleCols+` FROM alert_rules WHERE enabled = 1`+where+` ORDER BY created_at, id`, args...)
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
