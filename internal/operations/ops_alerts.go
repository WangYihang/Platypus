package operations

import (
	"context"
	"errors"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/WangYihang/Platypus/internal/alerts"
	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/inventory"
	"github.com/WangYihang/Platypus/internal/settings"
	"github.com/WangYihang/Platypus/internal/storage"
)

// Alerts and alert rules. internal/alerts opens and resolves the
// alerts; these read them, acknowledge them and turn rules on and off.
// Every one of them covers only the kinds whose source the caller may
// read (alerts.Kind.Reads): an alert about a login says who logged in.

// MaxAcknowledge is how many alerts one request may acknowledge, take or give
// back.
const MaxAcknowledge = 200

// ListAlertsRequest lists a project's alerts, the last seen first.
type ListAlertsRequest struct {
	Project  string `json:"project" jsonschema:"Project id."`
	State    string `json:"state,omitempty" jsonschema:"Only these states, separated by commas: open, acknowledged, resolved. Default: all."`
	Severity string `json:"severity,omitempty" jsonschema:"Only these severities, separated by commas: critical, high, medium, low, info."`
	Kind     string `json:"kind,omitempty" jsonschema:"Only alerts of these kinds of rules, separated by commas: ssh_key_added, login_after_failures, finding_new, login_failures, host_offline, host_indirect, usage_high, disk_filling, host_health, service_failed, backup_problem, vulnerability_new, oom_kill, item_new, file_changed, machine_changed, script_failed."`
	HostID   string `json:"host_id,omitempty" jsonschema:"Only alerts about this host."`
	RuleID   string `json:"rule_id,omitempty" jsonschema:"Only alerts of this rule."`
	// SeenFromMs and SeenBeforeMs bound when an alert was last seen.
	SeenFromMs   int64 `json:"seen_from_ms,omitempty" jsonschema:"Only alerts last seen at this time or later, in Unix milliseconds."`
	SeenBeforeMs int64 `json:"seen_before_ms,omitempty" jsonschema:"Only alerts last seen before this time, in Unix milliseconds."`
	ListPage
}

func (r *ListAlertsRequest) scope() Scope { return Scope{Project: r.Project} }

// AlertView is an alert as the API shows it. Times are Unix
// milliseconds, absent when unset.
type AlertView struct {
	ID        string `json:"id"`
	ProjectID string `json:"project_id"`
	RuleID    string `json:"rule_id"`
	// RuleName and Hostname are the names when the alert opened.
	RuleName string `json:"rule_name"`
	// DefaultName: the rule had the name that its kind gives it.
	DefaultName bool   `json:"default_name,omitempty"`
	Kind        string `json:"kind" enums:"ssh_key_added,login_after_failures,finding_new,login_failures,host_offline,host_indirect,usage_high,disk_filling,host_health,service_failed,backup_problem,vulnerability_new,oom_kill,item_new,file_changed,machine_changed,script_failed"`
	// HostID is empty for an alert about no host (script_failed).
	HostID string `json:"host_id"`
	// The host's name when the alert opened.
	Hostname string `json:"hostname"`
	// ScriptID is the script that an alert script_failed is about.
	ScriptID string `json:"script_id,omitempty"`
	// State is open until someone acknowledges the alert or what it is
	// about ends (resolved).
	State    string `json:"state" enums:"open,acknowledged,resolved"`
	Severity string `json:"severity" enums:"critical,high,medium,low,info"`
	Title    string `json:"title"`
	Detail   string `json:"detail,omitempty"`
	// Texts are title, detail and resolved_reason by code, for the web UI in
	// other languages; absent for an alert that an older server stored.
	Texts *storage.AlertTexts `json:"texts,omitempty"`
	// Count is how often it happened.
	Count              int64  `json:"count"`
	OpenedAtMs         int64  `json:"opened_at_ms"`
	LastSeenAtMs       int64  `json:"last_seen_at_ms"`
	AcknowledgedAtMs   int64  `json:"acknowledged_at_ms,omitempty"`
	AcknowledgedBy     string `json:"acknowledged_by,omitempty"`
	AcknowledgedByName string `json:"acknowledged_by_name,omitempty"`
	// TakenBy works on it since TakenAtMs, absent for nobody. Both stay when
	// the alert ends.
	TakenBy        string `json:"taken_by,omitempty"`
	TakenByName    string `json:"taken_by_name,omitempty"`
	TakenAtMs      int64  `json:"taken_at_ms,omitempty"`
	ResolvedAtMs   int64  `json:"resolved_at_ms,omitempty"`
	ResolvedReason string `json:"resolved_reason,omitempty"`
	// MutedUntilMs is set while messages about the alert are held back.
	MutedUntilMs int64 `json:"muted_until_ms,omitempty"`
	// Collecting is set while the alert has its host collected every hour.
	Collecting *AlertCollecting `json:"collecting,omitempty"`
	// Deliveries are what channels were told about it, or will be: the last
	// 50, the latest first. DeliveriesTotal counts all. A list of alerts
	// leaves them out.
	Deliveries []AlertDeliveryView `json:"deliveries,omitempty"`
	// Of these, deliveries has the last 50.
	DeliveriesTotal int `json:"deliveries_total,omitempty"`
	// Comments are what people wrote about it, the oldest first. A list of
	// alerts has only their number.
	Comments      []AlertCommentView `json:"comments,omitempty"`
	CommentsTotal int                `json:"comments_total,omitempty"`
	// LastTime is the newest earlier alert of the same rule about the same thing
	// that has comments. A list of alerts leaves it out.
	LastTime *AlertLastTime `json:"last_time,omitempty"`
}

// AlertCollecting says what is collected every hour on the host of an open
// alert login_after_failures, while the host is online.
type AlertCollecting struct {
	// Kinds are inventory kinds, without those the policy turns off.
	Kinds   []string `json:"kinds" enums:"environment,command_history,ssh_audit,auth_events,autostart,containers,credential_files,network_security,package_audit,hardware,developer_tools,git_repositories,file_integrity,neighbours,services,backups,vulnerabilities"`
	UntilMs int64    `json:"until_ms"`
}

// maxAlertDeliveries is how many deliveries come with an alert.
const maxAlertDeliveries = 50

// AlertsPage is one page of alerts.
type AlertsPage struct {
	Alerts     []AlertView `json:"alerts"`
	NextCursor string      `json:"next_cursor,omitempty"`
}

// AlertRequest names an alert of a project.
type AlertRequest struct {
	Project string `json:"project" jsonschema:"Project id."`
	ID      string `json:"id" jsonschema:"Alert id."`
}

func (r *AlertRequest) scope() Scope { return alertScope(r.Project, r.ID) }

// AlertsSummary counts a project's open alerts.
type AlertsSummary struct {
	Open int `json:"open"`
	// BySeverity has only the severities that occur.
	BySeverity map[string]int `json:"by_severity"`
	// FailingChannels counts the channels that are on and whose last
	// message did not arrive.
	FailingChannels int `json:"failing_channels"`
}

// AcknowledgeAlertsRequest acknowledges alerts by id. Those that are not
// open stay as they are.
type AcknowledgeAlertsRequest struct {
	Project string
	IDs     []string
}

func (r *AcknowledgeAlertsRequest) scope() Scope { return Scope{Project: r.Project} }

// AcknowledgedAlerts is how many alerts were open and no longer are.
type AcknowledgedAlerts struct {
	Acknowledged int64 `json:"acknowledged"`
}

// ListAlertRulesRequest lists a project's rules, the built-in ones first.
type ListAlertRulesRequest struct {
	Project string `json:"project" jsonschema:"Project id."`
	ListPage
}

func (r *ListAlertRulesRequest) scope() Scope { return Scope{Project: r.Project} }

// AlertRuleView is an alert rule as the API shows it.
type AlertRuleView struct {
	ID        string `json:"id"`
	ProjectID string `json:"project_id"`
	Kind      string `json:"kind" enums:"ssh_key_added,login_after_failures,finding_new,login_failures,host_offline,host_indirect,usage_high,disk_filling,host_health,service_failed,backup_problem,vulnerability_new,oom_kill,item_new,file_changed,machine_changed,script_failed"`
	// Builtin rules cannot be deleted.
	Builtin bool `json:"builtin"`
	// DefaultName: Name is the one that the kind gives a rule.
	DefaultName bool   `json:"default_name,omitempty"`
	Name        string `json:"name"`
	Enabled     bool   `json:"enabled"`
	// ActiveFromMs: what happened before does not open an alert.
	ActiveFromMs int64 `json:"active_from_ms"`
	// Severity of the rule's alerts; those of finding_new and host_health have the
	// severity of their finding.
	Severity string             `json:"severity" enums:"critical,high,medium,low,info"`
	Params   alerts.Params      `json:"params"`
	Scope    storage.AlertScope `json:"scope"`
	// CooldownSec: what comes back this soon after its alert finished
	// opens the same alert again.
	CooldownSec   int64  `json:"cooldown_sec"`
	UpdatedAtMs   int64  `json:"updated_at_ms"`
	UpdatedBy     string `json:"updated_by,omitempty"`
	UpdatedByName string `json:"updated_by_name,omitempty"`
	// LastAlertAtMs is when its latest alert was last seen; absent
	// without one.
	LastAlertAtMs int64 `json:"last_alert_at_ms,omitempty"`
	// Channels are where it sends its alerts.
	Channels []AlertRuleChannel `json:"channels"`
}

// AlertRuleChannel names a channel of a rule.
type AlertRuleChannel struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// AlertRulesPage is one page of rules.
type AlertRulesPage struct {
	Rules      []AlertRuleView `json:"rules"`
	NextCursor string          `json:"next_cursor,omitempty"`
	// CollectionIntervalSec is how often logins and the SSH audit are
	// collected on a schedule; 0 when they are not.
	CollectionIntervalSec int64 `json:"collection_interval_sec"`
}

// MaxAlertRules is how many rules a project may have, the built-in ones
// included. Each one is evaluated for every host.
const MaxAlertRules = 50

const maxAlertRuleName = 100

// AlertRuleFields are what a user chooses of a rule. In a change, absent
// fields stay; in a new rule they are as in the built-in rule of its
// kind.
type AlertRuleFields struct {
	Name *string `json:"name,omitempty"`
	// Enabled turns the rule on, for what happens from now on, or off,
	// which resolves its active alerts.
	Enabled *bool `json:"enabled,omitempty"`
	// Severity of the rule's alerts. A rule on findings has none: its
	// alerts have the severity of their finding.
	Severity *string `json:"severity,omitempty" enums:"critical,high,medium,low,info"`
	// Params and Scope are replaced as a whole.
	Params *alerts.Params      `json:"params,omitempty"`
	Scope  *storage.AlertScope `json:"scope,omitempty"`
	// ChannelIDs are where the rule sends its alerts, replaced as a
	// whole.
	ChannelIDs *[]string `json:"channel_ids,omitempty"`
}

// apply checks the fields and sets them on r, a rule of kind k.
func (f *AlertRuleFields) apply(k *alerts.Kind, r *storage.AlertRule) error {
	if f.Name != nil {
		name, err := checkName(*f.Name)
		if err != nil {
			return err
		}
		r.Name = name
	}
	if f.Enabled != nil {
		r.Enabled = *f.Enabled
	}
	if f.Severity != nil {
		if err := checkAlertSeverity(k, *f.Severity); err != nil {
			return err
		}
		r.Severity = *f.Severity
	}
	if f.Params != nil {
		p, err := k.Check(*f.Params)
		if err != nil {
			return Errorf(apierror.CodeInvalidArgument, "params: %v", err)
		}
		r.Params = p.JSON()
	}
	if f.Scope != nil {
		scope, err := checkRuleScope(k, *f.Scope)
		if err != nil {
			return err
		}
		r.Scope = scope
	}
	if f.ChannelIDs != nil {
		*f.ChannelIDs = distinct(*f.ChannelIDs, func(id string) string { return id })
	}
	return nil
}

// checkName returns the name of a rule or an inspection without the blanks
// around it.
func checkName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > maxAlertRuleName || strings.ContainsFunc(name, unicode.IsControl) {
		return "", Errorf(apierror.CodeInvalidArgument, "name must be 1 to %d characters on one line", maxAlertRuleName)
	}
	return name, nil
}

func checkAlertSeverity(k *alerts.Kind, severity string) error {
	if k.Params.MinSeverity != "" {
		return Errorf(apierror.CodeInvalidArgument, "a rule on findings has no severity: its alerts have that of their finding")
	}
	if !slices.Contains(alerts.Severities, severity) {
		return Errorf(apierror.CodeInvalidArgument, "severity %q is not one of %s", severity, strings.Join(alerts.Severities, ", "))
	}
	return nil
}

func checkRuleScope(k *alerts.Kind, scope storage.AlertScope) (storage.AlertScope, error) {
	scope, err := checkAlertScope(scope)
	if err == nil && k.NoHost && scope != (storage.AlertScope{}) {
		err = Errorf(apierror.CodeInvalidArgument, "a rule of this kind is about no hosts and has no scope")
	}
	return scope, err
}

// checkAlertScope returns the scope with its tags as ParseTagFilters
// reads them.
func checkAlertScope(scope storage.AlertScope) (storage.AlertScope, error) {
	for _, tag := range []*string{&scope.Tag, &scope.NotTag} {
		tags, err := ParseTagFilters([]string{*tag})
		if err != nil {
			return scope, err
		}
		*tag = ""
		for _, t := range tags {
			if err := validateTagValue(t.Value); err != nil {
				return scope, Errorf(apierror.CodeInvalidArgument, "tag %q: value: %v", t.Key, err)
			}
			*tag = strings.TrimSuffix(t.Key+"="+t.Value, "=")
		}
	}
	if scope.Tag != "" && scope.Tag == scope.NotTag {
		return scope, Errorf(apierror.CodeInvalidArgument, "no host is with the tag %s and without it", scope.Tag)
	}
	return scope, nil
}

// CreateAlertRuleRequest adds a rule.
type CreateAlertRuleRequest struct {
	Project string
	Kind    string
	AlertRuleFields
}

func (r *CreateAlertRuleRequest) scope() Scope { return Scope{Project: r.Project} }

// PreviewAlertRuleRequest asks what a rule finds in the data stored now.
type PreviewAlertRuleRequest struct {
	Project string
	Kind    string
	Params  *alerts.Params
	Scope   *storage.AlertScope
}

func (r *PreviewAlertRuleRequest) scope() Scope { return Scope{Project: r.Project} }

// AlertRuleRequest names an alert rule of a project.
type AlertRuleRequest struct {
	Project string
	ID      string
}

func (r *AlertRuleRequest) scope() Scope {
	return Scope{Project: r.Project, Object: &ObjectRef{Kind: ObjectAlertRule, ID: r.ID}}
}

// DeletedAlertRule is the answer to deleting a rule.
type DeletedAlertRule struct {
	Deleted bool `json:"deleted"`
}

// UpdateAlertRuleRequest changes a rule.
type UpdateAlertRuleRequest struct {
	Project string
	ID      string
	AlertRuleFields
}

func (r *UpdateAlertRuleRequest) scope() Scope {
	return Scope{Project: r.Project, Object: &ObjectRef{Kind: ObjectAlertRule, ID: r.ID}}
}

func (s *Service) registerAlerts() {
	audit := func(action string) *AuditSpec {
		return &AuditSpec{Category: storage.CategoryAdmin, Action: action, Target: TargetProject}
	}
	reads := func(action string) *AuditSpec {
		return &AuditSpec{Category: storage.CategoryProject, Action: action, Reads: true}
	}
	s.ListAlerts = define(s, Spec{Name: "list_alerts", Action: authz.HostsRead, Reach: ReachFiltered, Audit: reads("alert.list")}, s.listAlerts)
	s.GetAlert = define(s, Spec{Name: "get_alert", Action: authz.HostsRead, Reach: ReachHost, Audit: reads("alert.get")}, s.getAlert)
	s.AlertsSummary = define(s, Spec{Name: "alerts_summary", Action: authz.HostsRead, Reach: ReachFiltered}, s.alertsSummary)
	s.AcknowledgeAlerts = define(s, Spec{
		Name: "acknowledge_alerts", Action: authz.AlertsAck, Reach: ReachFiltered, SideEffect: Additive, Audit: audit("alert.acknowledge"),
	}, s.acknowledgeAlerts)
	s.ListAlertRules = define(s, Spec{Name: "list_alert_rules", Action: authz.HostsRead, Reach: ReachRefused, Audit: reads("alert_rule.list")}, s.listAlertRules)
	s.UpdateAlertRule = define(s, Spec{
		Name: "update_alert_rule", Action: authz.AlertsManage, Reach: ReachRefused, SideEffect: Destructive, Audit: audit("alert_rule.update"),
	}, s.updateAlertRule)
	s.CreateAlertRule = define(s, Spec{
		Name: "create_alert_rule", Action: authz.AlertsManage, Reach: ReachRefused, SideEffect: Additive, Audit: audit("alert_rule.create"),
	}, s.createAlertRule)
	s.DeleteAlertRule = define(s, Spec{
		Name: "delete_alert_rule", Action: authz.AlertsManage, Reach: ReachRefused, SideEffect: Destructive, Audit: audit("alert_rule.delete"),
	}, s.deleteAlertRule)
	s.PreviewAlertRule = define(s, Spec{
		Name: "preview_alert_rule", Action: authz.AlertsManage, Reach: ReachRefused, Audit: reads("alert_rule.preview"),
	}, s.previewAlertRule)
}

// visibleAlertKinds lists the kinds of rules (of only, when set) whose
// source the caller may read in the call's project.
func (s *Service) visibleAlertKinds(ctx context.Context, c *Call, only ...string) ([]string, error) {
	var kinds []string
	for _, k := range alerts.Kinds {
		if len(only) > 0 && !slices.Contains(only, k.Name) {
			continue
		}
		ok, err := s.allowed(ctx, c, k.Reads)
		if err != nil {
			return nil, err
		}
		if ok {
			kinds = append(kinds, k.Name)
		}
	}
	return kinds, nil
}

// alertKindVisible is the error of a call about an object of a kind the
// caller may not see: there is none.
func (s *Service) alertKindVisible(ctx context.Context, c *Call, kind, object string) error {
	kinds, err := s.visibleAlertKinds(ctx, c, kind)
	if err == nil && len(kinds) == 0 {
		return Errorf(apierror.CodeNotFound, "%s not found", object)
	}
	return err
}

// oneOf splits a comma-separated filter and checks its terms.
func oneOf(name, list string, allowed []string) ([]string, error) {
	if list == "" {
		return nil, nil
	}
	terms := strings.Split(list, ",")
	for _, term := range terms {
		if !slices.Contains(allowed, term) {
			return nil, Errorf(apierror.CodeInvalidArgument, "%s %q is not one of %s", name, term, strings.Join(allowed, ", "))
		}
	}
	return terms, nil
}

func alertKindNames() []string {
	out := make([]string, len(alerts.Kinds))
	for i, k := range alerts.Kinds {
		out[i] = k.Name
	}
	return out
}

func (s *Service) listAlerts(ctx context.Context, c *Call, req *ListAlertsRequest) (*AlertsPage, error) {
	page, err := req.page()
	if err != nil {
		return nil, err
	}
	f := storage.AlertFilter{
		ProjectID: c.Resource.ProjectID, HostID: req.HostID, RuleID: req.RuleID,
		SeenFrom: req.SeenFromMs, SeenBefore: req.SeenBeforeMs, PageOpts: page,
	}
	if f.States, err = oneOf("state", req.State, storage.AlertStates); err != nil {
		return nil, err
	}
	if f.Severities, err = oneOf("severity", req.Severity, alerts.Severities); err != nil {
		return nil, err
	}
	kinds, err := oneOf("kind", req.Kind, alertKindNames())
	if err != nil {
		return nil, err
	}
	if f.Kinds, err = s.visibleAlertKinds(ctx, c, kinds...); err != nil {
		return nil, err
	}
	rows, next, err := s.db.Alerts().List(ctx, c.visible(), f)
	if err != nil {
		return nil, listError("list alerts", err)
	}
	names := map[string]string{}
	out := &AlertsPage{Alerts: make([]AlertView, len(rows)), NextCursor: next}
	for i, a := range rows {
		out.Alerts[i] = s.alertView(ctx, a, names)
	}
	if err := s.addCollecting(ctx, out.Alerts); err != nil {
		return nil, err
	}
	if err := s.addMuted(ctx, out.Alerts); err != nil {
		return nil, err
	}
	if err := s.addCommentCounts(ctx, out.Alerts); err != nil {
		return nil, err
	}
	return out, nil
}

// alertView projects a. names caches usernames by id.
func (s *Service) alertView(ctx context.Context, a *storage.Alert, names map[string]string) AlertView {
	v := AlertView{
		ID: a.ID, ProjectID: a.ProjectID, RuleID: a.RuleID, RuleName: a.RuleName, Kind: a.Kind,
		HostID: a.HostID, Hostname: a.Hostname, State: a.State, Severity: a.Severity, Title: a.Title, Detail: a.Detail,
		Count: a.Count, OpenedAtMs: a.OpenedAt, LastSeenAtMs: a.LastSeenAt,
		AcknowledgedAtMs: a.AcknowledgedAt, AcknowledgedBy: a.AcknowledgedBy, ResolvedReason: a.ResolvedReason,
		AcknowledgedByName: s.username(ctx, a.AcknowledgedBy, names), DefaultName: alerts.DefaultName(a.Kind, a.RuleName),
		TakenBy: a.TakenBy, TakenByName: s.username(ctx, a.TakenBy, names), TakenAtMs: a.TakenAt,
	}
	if a.Texts.Title != nil {
		v.Texts = &a.Texts
	}
	if a.HostID == "" {
		v.ScriptID = alerts.ScriptOf(a.Subject)
	}
	if a.State == storage.AlertResolved {
		v.ResolvedAtMs = a.FinishedAt
	}
	return v
}

func (s *Service) getAlert(ctx context.Context, c *Call, _ *AlertRequest) (*AlertView, error) {
	a := c.Object.(*storage.Alert)
	if err := s.alertKindVisible(ctx, c, a.Kind, ObjectAlert); err != nil {
		return nil, err
	}
	a.HideOtherHosts(c.visible())
	views := []AlertView{s.alertView(ctx, a, map[string]string{})}
	if err := s.addCollecting(ctx, views); err != nil {
		return nil, err
	}
	if err := s.addMuted(ctx, views); err != nil {
		return nil, err
	}
	v := &views[0]
	rows, total, err := s.db.Alerts().AlertDeliveries(ctx, a.ID, maxAlertDeliveries)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "list deliveries", Err: err}
	}
	for _, d := range rows {
		if d.ID == "" {
			d.NextAttemptAt = max(d.NextAttemptAt, v.MutedUntilMs)
		}
		v.Deliveries = append(v.Deliveries, alertDeliveryView(d))
	}
	v.DeliveriesTotal = total
	return v, s.addComments(ctx, a, v)
}

// addCollecting says for which of the alerts the host is collected every
// hour.
func (s *Service) addCollecting(ctx context.Context, views []AlertView) error {
	starts := func(v AlertView) bool {
		return v.Kind == storage.AlertLoginAfterFailures && v.State == storage.AlertOpen
	}
	if !slices.ContainsFunc(views, starts) {
		return nil
	}
	sooner, err := inventory.LoadSooner(ctx, s.db, s.now())
	if err != nil {
		return &Error{Kind: apierror.CodeInternal, Msg: "load what is collected sooner", Err: err}
	}
	policies, err := s.db.InventoryPolicies().All(ctx)
	if err != nil {
		return &Error{Kind: apierror.CodeInternal, Msg: "load inventory policies", Err: err}
	}
	schedule := settings.New(s.db, nil)
	for i := range views {
		v := &views[i]
		until := sooner.Until(v.HostID)
		if !starts(*v) || until.IsZero() {
			continue
		}
		policy := policies.Effective(v.ProjectID, v.HostID)
		kinds := slices.DeleteFunc(slices.Clone(inventory.SoonerKinds), func(kind string) bool {
			return !policy.AutoCollects(kind) || inventory.Interval(schedule, kind) == 0
		})
		if len(kinds) > 0 {
			v.Collecting = &AlertCollecting{Kinds: kinds, UntilMs: until.UnixMilli()}
		}
	}
	return nil
}

func (s *Service) alertsSummary(ctx context.Context, c *Call, _ *ProjectRequest) (*AlertsSummary, error) {
	kinds, err := s.visibleAlertKinds(ctx, c)
	if err != nil {
		return nil, err
	}
	out := &AlertsSummary{}
	if out.BySeverity, err = s.db.Alerts().OpenBySeverity(ctx, c.visible(), c.Resource.ProjectID, kinds); err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "count alerts", Err: err}
	}
	for _, n := range out.BySeverity {
		out.Open += n
	}
	if c.visible().Limited() {
		return out, nil // the channels are the project's
	}
	if out.FailingChannels, err = s.db.Alerts().FailingChannels(ctx, c.Resource.ProjectID); err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "count channels", Err: err}
	}
	return out, nil
}

func (s *Service) alertsChanged(c *Call) {
	if s.hooks.AlertsChanged != nil {
		s.hooks.AlertsChanged(c.Resource.ProjectID)
	}
}

func (s *Service) acknowledgeAlerts(ctx context.Context, c *Call, req *AcknowledgeAlertsRequest) (*AcknowledgedAlerts, error) {
	out := &AcknowledgedAlerts{}
	err := s.changeAlerts(ctx, c, req.IDs, "acknowledge alerts", func(kinds, ids []string) (err error) {
		out.Acknowledged, err = s.db.Alerts().Acknowledge(ctx, c.visible(), c.Resource.ProjectID, kinds, ids, c.Caller.UserID, s.now())
		return err
	})
	if err != nil {
		return nil, err
	}
	c.setMeta("acknowledged", out.Acknowledged)
	return out, nil
}

func (s *Service) listAlertRules(ctx context.Context, c *Call, req *ListAlertRulesRequest) (*AlertRulesPage, error) {
	page, err := req.page()
	if err != nil {
		return nil, err
	}
	kinds, err := s.visibleAlertKinds(ctx, c)
	if err != nil {
		return nil, err
	}
	// The engine does this too, but a new project should not look as if
	// it had no rules until then.
	if err := s.db.Alerts().EnsureBuiltinRules(ctx, c.Resource.ProjectID, alerts.BuiltinRules(), s.now()); err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "create the built-in alert rules", Err: err}
	}
	rows, next, err := s.db.Alerts().RulesPage(ctx, c.Resource.ProjectID, kinds, page)
	if err != nil {
		return nil, listError("list alert rules", err)
	}
	views, err := s.db.Alerts().RuleChannels(ctx, distinct(rows, func(r *storage.AlertRule) string { return r.ID }))
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "list the channels of alert rules", Err: err}
	}
	names := map[string]string{}
	every := inventory.Interval(settings.New(s.db, nil), storage.InventoryKindSSHAudit)
	out := &AlertRulesPage{Rules: make([]AlertRuleView, len(rows)), NextCursor: next, CollectionIntervalSec: int64(every.Seconds())}
	for i, r := range rows {
		v, err := s.alertRuleView(ctx, r, views[r.ID], names)
		if err != nil {
			return nil, err
		}
		out.Rules[i] = *v
	}
	return out, nil
}

func (s *Service) alertRuleView(ctx context.Context, r *storage.AlertRule, views []storage.AlertChannel, names map[string]string) (*AlertRuleView, error) {
	params, err := alerts.RuleParams(r)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "read alert rule", Err: err}
	}
	channels := make([]AlertRuleChannel, len(views))
	for i, w := range views {
		channels[i] = AlertRuleChannel{ID: w.ID, Name: w.Name}
	}
	return &AlertRuleView{
		ID: r.ID, ProjectID: r.ProjectID, Kind: r.Kind, Builtin: r.Builtin, DefaultName: alerts.DefaultName(r.Kind, r.Name), Name: r.Name, Enabled: r.Enabled,
		ActiveFromMs: r.ActiveFrom, Severity: r.Severity, Params: params, Scope: r.Scope, CooldownSec: r.CooldownSec,
		UpdatedAtMs: r.UpdatedAt, UpdatedBy: r.UpdatedBy, UpdatedByName: s.username(ctx, r.UpdatedBy, names),
		LastAlertAtMs: r.LastAlertAt, Channels: channels,
	}, nil
}

func (s *Service) updateAlertRule(ctx context.Context, c *Call, req *UpdateAlertRuleRequest) (*AlertRuleView, error) {
	r := c.Object.(*storage.AlertRule)
	if err := s.alertKindVisible(ctx, c, r.Kind, ObjectAlertRule); err != nil {
		return nil, err
	}
	c.setTarget("alert_rule", r.ID, r.Name)
	if req.AlertRuleFields == (AlertRuleFields{}) {
		return nil, Errorf(apierror.CodeInvalidArgument, "nothing to change")
	}
	if err := req.apply(alerts.KindOf(r.Kind), r); err != nil {
		return nil, err
	}
	c.setMeta("changed", req.AlertRuleFields)
	err := s.db.Alerts().UpdateRule(ctx, r, req.ChannelIDs, c.Caller.UserID, s.now())
	if errors.Is(err, storage.ErrUnknownChannel) {
		return nil, unknownChannel()
	}
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "update alert rule", Err: err}
	}
	return s.changedAlertRule(ctx, c, r.ID)
}

// changedAlertRule announces a rule that was stored and returns it.
func (s *Service) changedAlertRule(ctx context.Context, c *Call, id string) (*AlertRuleView, error) {
	s.alertsChanged(c)
	r, err := s.db.Alerts().Rule(ctx, id)
	if err != nil {
		return nil, lookupError(err, ObjectAlertRule, "read alert rule")
	}
	views, err := s.db.Alerts().RuleChannels(ctx, []string{id})
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "list the channels of the alert rule", Err: err}
	}
	return s.alertRuleView(ctx, r, views[id], map[string]string{})
}

// newAlertRule is a rule of the project that is not stored, of a kind
// whose source the caller may read.
func (s *Service) newAlertRule(ctx context.Context, c *Call, kind string, fields *AlertRuleFields) (*storage.AlertRule, error) {
	k := alerts.KindOf(kind)
	if k == nil {
		return nil, Errorf(apierror.CodeInvalidArgument, "kind %q is not one of %s", kind, strings.Join(alertKindNames(), ", "))
	}
	if err := s.mayInProject(ctx, c.Caller, k.Reads, c.Resource.ProjectID); err != nil {
		return nil, fromAuthz(err)
	}
	r := alerts.NewRule(c.Resource.ProjectID, k, k.Params, storage.AlertScope{})
	return &r, fields.apply(k, &r)
}

func (s *Service) createAlertRule(ctx context.Context, c *Call, req *CreateAlertRuleRequest) (*AlertRuleView, error) {
	r, err := s.newAlertRule(ctx, c, req.Kind, &req.AlertRuleFields)
	if err != nil {
		return nil, err
	}
	var channels []string
	if req.ChannelIDs != nil {
		channels = *req.ChannelIDs
	}
	// The built-in ones come first, in age too.
	if err := s.db.Alerts().EnsureBuiltinRules(ctx, c.Resource.ProjectID, alerts.BuiltinRules(), s.now()); err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "create the built-in alert rules", Err: err}
	}
	err = s.db.Alerts().CreateRule(ctx, r, channels, MaxAlertRules, c.Caller.UserID, s.now())
	if errors.Is(err, storage.ErrUnknownChannel) {
		return nil, unknownChannel()
	}
	if errors.Is(err, storage.ErrTooManyAlertRules) {
		return nil, Errorf(apierror.CodeConflict, "the project has %d alert rules, which is the most it may have: delete one first", MaxAlertRules)
	}
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "create alert rule", Err: err}
	}
	c.setTarget("alert_rule", r.ID, r.Name)
	c.setMeta("kind", r.Kind)
	c.setMeta("rule", req.AlertRuleFields)
	return s.changedAlertRule(ctx, c, r.ID)
}

func (s *Service) deleteAlertRule(ctx context.Context, c *Call, _ *AlertRuleRequest) (*DeletedAlertRule, error) {
	r := c.Object.(*storage.AlertRule)
	if err := s.alertKindVisible(ctx, c, r.Kind, ObjectAlertRule); err != nil {
		return nil, err
	}
	c.setTarget("alert_rule", r.ID, r.Name)
	if r.Builtin {
		return nil, Errorf(apierror.CodeConflict, "a built-in rule cannot be deleted: turn it off instead")
	}
	if err := s.db.Alerts().DeleteRule(ctx, r.ID, s.now()); err != nil {
		return nil, lookupError(err, ObjectAlertRule, "delete alert rule")
	}
	s.alertsChanged(c)
	return &DeletedAlertRule{Deleted: true}, nil
}

func (s *Service) previewAlertRule(ctx context.Context, c *Call, req *PreviewAlertRuleRequest) (*alerts.Preview, error) {
	r, err := s.newAlertRule(ctx, c, req.Kind, &AlertRuleFields{Params: req.Params, Scope: req.Scope})
	if err != nil {
		return nil, err
	}
	out, err := alerts.PreviewRule(ctx, s.db, *r, s.now(), s.metricsEvery())
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "preview alert rule", Err: err}
	}
	return out, nil
}
