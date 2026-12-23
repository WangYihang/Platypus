package operations

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/alerts"
	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/sentence"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/storage/storagetest"
)

// alertFixture has an open alert of every kind on host web of project A.
func alertFixture(t *testing.T) (*fixture, map[string]string) {
	t.Helper()
	f := newFixtureOn(t, storagetest.OpenDB(t))
	ctx := context.Background()
	if err := f.db.Alerts().EnsureBuiltinRules(ctx, "", alerts.BuiltinRules(), time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.ExecContext(ctx, `UPDATE alert_rules SET enabled = 1`); err != nil {
		t.Fatal(err)
	}
	rules, err := f.db.Alerts().EnabledRules(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var changes storage.AlertChanges
	for _, r := range rules {
		if r.ProjectID == "A" {
			changes.Raise = append(changes.Raise, storage.AlertRaise{
				Rule: r, HostID: f.hostA.ID, Hostname: "web", Subject: f.hostA.ID, Severity: r.Severity, Title: r.Kind,
			})
		}
	}
	if err := f.db.Alerts().Apply(ctx, changes, time.Now()); err != nil {
		t.Fatal(err)
	}
	ids := map[string]string{}
	page, err := f.svc.ListAlerts.Do(ctx, f.callers["admin"], &ListAlertsRequest{Project: "A"})
	if err != nil || len(page.Alerts) != len(alerts.Kinds) {
		t.Fatalf("admin lists %v, %v", page, err)
	}
	for _, a := range page.Alerts {
		ids[a.Kind] = a.ID
	}
	return f, ids
}

// A caller sees the alerts and rules of the kinds whose source it may
// read, and may only acknowledge those.
func TestAlertPermissions(t *testing.T) {
	f, ids := alertFixture(t)
	ctx := context.Background()
	viewer := []string{storage.AlertBackupProblem, storage.AlertFileChanged, storage.AlertFindingNew, storage.AlertHostHealth, storage.AlertHostOffline, storage.AlertItemNew, storage.AlertOomKill, storage.AlertServiceFailed, storage.AlertSSHKeyAdded, storage.AlertUsageHigh, storage.AlertVulnerabilityNew}
	all := append([]string{storage.AlertLoginAfterFailures, storage.AlertLoginFailures}, viewer...)
	slices.Sort(all)
	for name, want := range map[string][]string{"viewer": viewer, "operator": all, "admin": all, "global-admin": all} {
		c := f.callers[name]
		page, err := f.svc.ListAlerts.Do(ctx, c, &ListAlertsRequest{Project: "A"})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		var got []string
		for _, a := range page.Alerts {
			got = append(got, a.Kind)
		}
		slices.Sort(got)
		if !slices.Equal(got, want) {
			t.Errorf("%s lists %v, want %v", name, got, want)
		}
		rules, err := f.svc.ListAlertRules.Do(ctx, c, &ListAlertRulesRequest{Project: "A"})
		if err != nil || len(rules.Rules) != len(want) {
			t.Errorf("%s lists %d rules, %v; want %d", name, len(rules.Rules), err, len(want))
		}
		sum, err := f.svc.AlertsSummary.Do(ctx, c, &ProjectRequest{Project: "A"})
		if err != nil || sum.Open != len(want) {
			t.Errorf("%s counts %+v, %v; want %d", name, sum, err, len(want))
		}
		_, err = f.svc.GetAlert.Do(ctx, c, &AlertRequest{Project: "A", ID: ids[storage.AlertLoginAfterFailures]})
		if visible := err == nil; visible != (name != "viewer") || (!visible && KindOf(err) != apierror.CodeNotFound) {
			t.Errorf("%s reads a login alert: %v", name, err)
		}
		if _, err := f.svc.GetAlert.Do(ctx, c, &AlertRequest{Project: "B", ID: ids[storage.AlertFindingNew]}); err == nil {
			t.Errorf("%s reads an alert through another project", name)
		}
	}
	if _, err := f.svc.ListAlerts.Do(ctx, f.callers["non-member"], &ListAlertsRequest{Project: "A"}); KindOf(err) != apierror.CodeForbidden {
		t.Errorf("non-member lists: %v", err)
	}
	ack := &AcknowledgeAlertsRequest{Project: "A", IDs: []string{ids[storage.AlertFindingNew]}}
	if _, err := f.svc.AcknowledgeAlerts.Do(ctx, f.callers["viewer"], ack); KindOf(err) != apierror.CodeForbidden {
		t.Errorf("viewer acknowledges: %v", err)
	}
	on := false
	rules, _ := f.svc.ListAlertRules.Do(ctx, f.callers["admin"], &ListAlertRulesRequest{Project: "A"})
	update := &UpdateAlertRuleRequest{Project: "A", ID: rules.Rules[0].ID, AlertRuleFields: AlertRuleFields{Enabled: &on}}
	if _, err := f.svc.UpdateAlertRule.Do(ctx, f.callers["operator"], update); KindOf(err) != apierror.CodeForbidden {
		t.Errorf("operator changes a rule: %v", err)
	}
}

func TestAcknowledgeAlerts(t *testing.T) {
	f, ids := alertFixture(t)
	ctx, op := context.Background(), f.callers["operator"]
	do := func(list ...string) (int64, error) {
		r, err := f.svc.AcknowledgeAlerts.Do(ctx, op, &AcknowledgeAlertsRequest{Project: "A", IDs: list})
		if err != nil {
			return 0, err
		}
		return r.Acknowledged, nil
	}
	if _, err := do(ids[storage.AlertFindingNew], "no-such"); KindOf(err) != apierror.CodeNotFound {
		t.Fatalf("unknown id: %v", err)
	}
	if _, err := do(); KindOf(err) != apierror.CodeInvalidArgument {
		t.Fatalf("no ids: %v", err)
	}
	many := make([]string, MaxAcknowledge+1)
	for i := range many {
		many[i] = fmt.Sprint(i)
	}
	if _, err := do(many...); KindOf(err) != apierror.CodeInvalidArgument {
		t.Fatalf("too many ids: %v", err)
	}
	pair := []string{ids[storage.AlertFindingNew], ids[storage.AlertSSHKeyAdded], ids[storage.AlertFindingNew]}
	if n, err := do(pair...); err != nil || n != 2 {
		t.Fatalf("acknowledged %d, %v; want 2", n, err)
	}
	if n, err := do(pair...); err != nil || n != 0 {
		t.Fatalf("again: %d, %v; want 0", n, err)
	}
	a, err := f.svc.GetAlert.Do(ctx, op, &AlertRequest{Project: "A", ID: pair[0]})
	if err != nil || a.State != storage.AlertAcknowledged || a.AcknowledgedByName != "a-operator" || a.AcknowledgedAtMs == 0 {
		t.Fatalf("acknowledged alert: %+v, %v", a, err)
	}
	page, err := f.svc.ListAlerts.Do(ctx, op, &ListAlertsRequest{Project: "A", State: "open", Severity: "critical,medium"})
	if err != nil || len(page.Alerts) != 6 {
		t.Fatalf("filtered: %d alerts, %v; want 6", len(page.Alerts), err)
	}
	for _, bad := range []ListAlertsRequest{{State: "closed"}, {Severity: "red"}, {Kind: "x"}, {ListPage: ListPage{Cursor: "x"}}} {
		bad.Project = "A"
		if _, err := f.svc.ListAlerts.Do(ctx, op, &bad); KindOf(err) != apierror.CodeInvalidArgument {
			t.Errorf("%+v: %v, want an invalid argument", bad, err)
		}
	}
}

func TestAlertsPages(t *testing.T) {
	f, _ := alertFixture(t)
	ctx, op := context.Background(), f.callers["operator"]
	seen := map[string]bool{}
	cursor := ""
	for range (len(alerts.Kinds) + 1) / 2 {
		page, err := f.svc.ListAlerts.Do(ctx, op, &ListAlertsRequest{Project: "A", ListPage: ListPage{Limit: "2", Cursor: cursor}})
		if err != nil {
			t.Fatal(err)
		}
		for _, a := range page.Alerts {
			seen[a.ID] = true
		}
		cursor = page.NextCursor
	}
	if len(seen) != len(alerts.Kinds) || cursor != "" {
		t.Fatalf("the pages of 2 have %d alerts, cursor %q", len(seen), cursor)
	}
	var kinds []string
	for more := true; more; more = cursor != "" {
		page, err := f.svc.ListAlertRules.Do(ctx, op, &ListAlertRulesRequest{Project: "A", ListPage: ListPage{Limit: "2", Cursor: cursor}})
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range page.Rules {
			kinds = append(kinds, r.Kind)
		}
		cursor = page.NextCursor
	}
	if want := alertKindNames(); !slices.Equal(kinds, want) {
		t.Fatalf("rules = %v, want the built-in ones in order %v", kinds, want)
	}
}

func TestUpdateAlertRule(t *testing.T) {
	f, ids := alertFixture(t)
	ctx, admin := context.Background(), f.callers["admin"]
	rules, err := f.svc.ListAlertRules.Do(ctx, admin, &ListAlertRulesRequest{Project: "A"})
	if err != nil {
		t.Fatal(err)
	}
	r := rules.Rules[0]
	if !r.Builtin || r.LastAlertAtMs == 0 {
		t.Fatalf("rule = %+v", r)
	}
	set := func(on bool) *AlertRuleView {
		t.Helper()
		v, err := f.svc.UpdateAlertRule.Do(ctx, admin, &UpdateAlertRuleRequest{Project: "A", ID: r.ID, AlertRuleFields: AlertRuleFields{Enabled: &on}})
		if err != nil || v.Enabled != on {
			t.Fatalf("set %v: %+v, %v", on, v, err)
		}
		return v
	}
	off := set(false)
	if off.UpdatedByName != "a-admin" || off.ActiveFromMs != r.ActiveFromMs {
		t.Fatalf("turned off: %+v", off)
	}
	a, err := f.svc.GetAlert.Do(ctx, admin, &AlertRequest{Project: "A", ID: ids[r.Kind]})
	if err != nil || a.State != storage.AlertResolved || a.ResolvedAtMs == 0 || a.ResolvedReason == "" {
		t.Fatalf("alert of a rule that is off: %+v, %v", a, err)
	}
	time.Sleep(2 * time.Millisecond)
	if on := set(true); on.ActiveFromMs <= r.ActiveFromMs {
		t.Fatalf("turned on, active from %d, before %d", on.ActiveFromMs, r.ActiveFromMs)
	}
	if _, err := f.svc.UpdateAlertRule.Do(ctx, admin, &UpdateAlertRuleRequest{Project: "A", ID: r.ID}); KindOf(err) != apierror.CodeInvalidArgument {
		t.Fatalf("empty change: %v", err)
	}
	if _, err := f.svc.UpdateAlertRule.Do(ctx, f.callers["global-admin"], &UpdateAlertRuleRequest{Project: "B", ID: r.ID}); err == nil {
		t.Fatal("changed through another project")
	}
}

func ptr[T any](v T) *T { return &v }

// The fields of a rule are checked, and a rule of one's own can be
// deleted, a built-in one cannot.
func TestOwnAlertRules(t *testing.T) {
	f, _ := alertFixture(t)
	ctx, admin := context.Background(), f.callers["admin"]
	create := func(kind string, fields AlertRuleFields) (*AlertRuleView, error) {
		return f.svc.CreateAlertRule.Do(ctx, admin, &CreateAlertRuleRequest{Project: "A", Kind: kind, AlertRuleFields: fields})
	}
	for name, bad := range map[string]struct {
		kind   string
		fields AlertRuleFields
	}{
		"unknown kind":        {"disk_full", AlertRuleFields{}},
		"no name":             {storage.AlertHostOffline, AlertRuleFields{Name: ptr(" ")}},
		"two lines":           {storage.AlertHostOffline, AlertRuleFields{Name: ptr("a\nb")}},
		"unknown severity":    {storage.AlertHostOffline, AlertRuleFields{Severity: ptr("urgent")}},
		"a finding's own":     {storage.AlertFindingNew, AlertRuleFields{Severity: ptr("low")}},
		"a health finding's":  {storage.AlertHostHealth, AlertRuleFields{Severity: ptr("low")}},
		"another's parameter": {storage.AlertHostOffline, AlertRuleFields{Params: &alerts.Params{Failures: 3}}},
		"out of range":        {storage.AlertHostOffline, AlertRuleFields{Params: &alerts.Params{OfflineMin: 1}}},
		"negative":            {storage.AlertLoginFailures, AlertRuleFields{Params: &alerts.Params{Failures: -1}}},
		"min severity":        {storage.AlertFindingNew, AlertRuleFields{Params: &alerts.Params{MinSeverity: "x"}}},
		"another's items":     {storage.AlertHostOffline, AlertRuleFields{Params: &alerts.Params{Items: []string{"port"}}}},
		"unknown item":        {storage.AlertItemNew, AlertRuleFields{Params: &alerts.Params{Items: []string{"port", "key"}}}},
		"bad tag":             {storage.AlertHostOffline, AlertRuleFields{Scope: &storage.AlertScope{Tag: "a b"}}},
		"no host":             {storage.AlertHostOffline, AlertRuleFields{Scope: &storage.AlertScope{Tag: "a", NotTag: "a="}}},
	} {
		if v, err := create(bad.kind, bad.fields); KindOf(err) != apierror.CodeInvalidArgument {
			t.Errorf("%s: %+v, %v", name, v, err)
		}
	}
	own, err := create(storage.AlertLoginFailures, AlertRuleFields{
		Name: ptr(" Prod logins "), Enabled: ptr(true), Severity: ptr("critical"), Params: &alerts.Params{Failures: 5}, Scope: &storage.AlertScope{Tag: "env=prod", NotTag: "alerts=off"},
	})
	want := alerts.Params{Failures: 5, WindowMin: 10}
	if err != nil || own.Builtin || !own.Enabled || own.Name != "Prod logins" || own.Severity != "critical" || !reflect.DeepEqual(own.Params, want) ||
		own.Scope != (storage.AlertScope{Tag: "env=prod", NotTag: "alerts=off"}) || own.UpdatedByName != "a-admin" {
		t.Fatalf("created %+v, %v", own, err)
	}
	// What a change leaves out stays.
	v, err := f.svc.UpdateAlertRule.Do(ctx, admin, &UpdateAlertRuleRequest{Project: "A", ID: own.ID, AlertRuleFields: AlertRuleFields{Name: ptr("Prod")}})
	if err != nil || v.Name != "Prod" || !reflect.DeepEqual(v.Params, want) || v.Scope != own.Scope || !v.Enabled || v.ActiveFromMs != own.ActiveFromMs {
		t.Fatalf("renamed %+v, %v", v, err)
	}
	page, err := f.svc.ListAlertRules.Do(ctx, admin, &ListAlertRulesRequest{Project: "A"})
	if err != nil || len(page.Rules) != len(alerts.Kinds)+1 || page.Rules[len(alerts.Kinds)].ID != own.ID {
		t.Fatalf("rules %+v, %v", page, err)
	}
	remove := func(project, id string) error {
		_, err := f.svc.DeleteAlertRule.Do(ctx, f.callers["global-admin"], &AlertRuleRequest{Project: project, ID: id})
		return err
	}
	if err := remove("A", page.Rules[0].ID); KindOf(err) != apierror.CodeConflict {
		t.Fatalf("deleted a built-in rule: %v", err)
	}
	if err := remove("B", own.ID); KindOf(err) != apierror.CodeNotFound {
		t.Fatalf("deleted through another project: %v", err)
	}
	if err := remove("A", own.ID); err != nil {
		t.Fatal(err)
	}
	if err := remove("A", own.ID); KindOf(err) != apierror.CodeNotFound {
		t.Fatalf("deleted twice: %v", err)
	}
	for range MaxAlertRules - len(alerts.Kinds) {
		if _, err := create(storage.AlertHostOffline, AlertRuleFields{}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := create(storage.AlertHostOffline, AlertRuleFields{}); KindOf(err) != apierror.CodeConflict {
		t.Fatalf("one rule too many: %v", err)
	}
	if _, err := f.svc.PreviewAlertRule.Do(ctx, f.callers["operator"], &PreviewAlertRuleRequest{Project: "A", Kind: storage.AlertHostOffline}); KindOf(err) != apierror.CodeForbidden {
		t.Fatalf("operator previews: %v", err)
	}
	if p, err := f.svc.PreviewAlertRule.Do(ctx, admin, &PreviewAlertRuleRequest{Project: "A", Kind: storage.AlertFindingNew}); err != nil || p.Found != 0 {
		t.Fatalf("preview: %+v, %v", p, err)
	}
}

// A project that had as many rules as it may before a release brings a new
// built-in one gets that one on top; it can be changed, but none be added.
func TestBuiltinRuleOverTheLimit(t *testing.T) {
	f, _ := alertFixture(t)
	ctx, admin := context.Background(), f.callers["admin"]
	if _, err := f.db.ExecContext(ctx, `DELETE FROM alert_rules WHERE project_id = 'A' AND builtin = ?`, storage.AlertUsageHigh); err != nil {
		t.Fatal(err)
	}
	k := alerts.KindOf(storage.AlertHostOffline)
	for range MaxAlertRules - len(alerts.Kinds) + 1 {
		r := alerts.NewRule("A", k, k.Params, storage.AlertScope{})
		if err := f.db.Alerts().CreateRule(ctx, &r, nil, MaxAlertRules, admin.UserID, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	for range 2 { // the second time there is nothing to add
		if err := f.db.Alerts().EnsureBuiltinRules(ctx, "", alerts.BuiltinRules(), time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	page, err := f.svc.ListAlertRules.Do(ctx, admin, &ListAlertRulesRequest{Project: "A", ListPage: ListPage{Limit: "200"}})
	if err != nil || len(page.Rules) != MaxAlertRules+1 {
		t.Fatalf("%+v, %v", page, err)
	}
	added := page.Rules[MaxAlertRules]
	if added.Kind != storage.AlertUsageHigh || !added.Builtin {
		t.Fatalf("the last rule is %+v", added)
	}
	if v, err := f.svc.UpdateAlertRule.Do(ctx, admin, &UpdateAlertRuleRequest{Project: "A", ID: added.ID, AlertRuleFields: AlertRuleFields{Enabled: ptr(true)}}); err != nil || !v.Enabled {
		t.Fatalf("turned on: %+v, %v", v, err)
	}
	if _, err := f.svc.CreateAlertRule.Do(ctx, admin, &CreateAlertRuleRequest{Project: "A", Kind: storage.AlertHostOffline}); KindOf(err) != apierror.CodeConflict {
		t.Fatalf("one rule more: %v", err)
	}
}

// An open alert about a login says what is collected every hour because of
// it, as the policy allows; the status of the host agrees.
func TestAlertCollecting(t *testing.T) {
	f, ids := alertFixture(t)
	ctx, admin := context.Background(), f.callers["admin"]
	get := func(kind string) *AlertCollecting {
		t.Helper()
		one, err := f.svc.GetAlert.Do(ctx, admin, &AlertRequest{Project: "A", ID: ids[kind]})
		if err != nil {
			t.Fatal(err)
		}
		page, err := f.svc.ListAlerts.Do(ctx, admin, &ListAlertsRequest{Project: "A", Kind: kind})
		if err != nil || len(page.Alerts) != 1 || !reflect.DeepEqual(page.Alerts[0].Collecting, one.Collecting) {
			t.Fatalf("the list has %+v, %v; the alert %+v", page, err, one.Collecting)
		}
		return one.Collecting
	}
	interval := func(kind string) int64 {
		t.Helper()
		st, err := f.svc.GetInventoryStatus.Do(ctx, admin, &InventoryStatusRequest{HostTarget{Project: "A", HostID: f.hostA.ID}})
		if err != nil {
			t.Fatal(err)
		}
		for _, k := range st.Kinds {
			if k.Kind == kind {
				return k.IntervalSeconds
			}
		}
		return -1
	}
	login := storage.AlertLoginAfterFailures
	c := get(login)
	if c == nil || !slices.Equal(c.Kinds, []string{"command_history", "autostart", "containers"}) ||
		time.Until(time.UnixMilli(c.UntilMs)).Round(time.Hour) != 24*time.Hour {
		t.Errorf("collecting %+v", c)
	}
	if got := get(storage.AlertSSHKeyAdded); got != nil {
		t.Errorf("a new key collects %+v", got)
	}
	if a, e := interval("autostart"), interval("environment"); a != 3600 || e != 86400 {
		t.Errorf("intervals %d and %d", a, e)
	}
	if err := f.db.InventoryPolicies().Put(ctx, &storage.InventoryPolicy{
		ProjectID: "A", Mode: storage.InventoryModeFull, UpdatedAtUnix: 1, Skip: map[string]bool{"command_history": true, "containers": true},
	}); err != nil {
		t.Fatal(err)
	}
	if c := get(login); c == nil || !slices.Equal(c.Kinds, []string{"autostart"}) {
		t.Errorf("with a policy: %+v", c)
	}
	if err := f.db.InventoryPolicies().Put(ctx, &storage.InventoryPolicy{ProjectID: "A", Mode: storage.InventoryModeDisabled, UpdatedAtUnix: 2}); err != nil {
		t.Fatal(err)
	}
	if c := get(login); c != nil {
		t.Errorf("collection disabled: %+v", c)
	}
	if _, err := f.svc.AcknowledgeAlerts.Do(ctx, admin, &AcknowledgeAlertsRequest{Project: "A", IDs: []string{ids[login]}}); err != nil {
		t.Fatal(err)
	}
	if got := interval("autostart"); got != 86400 {
		t.Errorf("acknowledged: every %d s", got)
	}
}

// The web UI gets the texts of an alert by code, too; those of an alert that
// an older server stored are absent.
func TestAlertTexts(t *testing.T) {
	f, ids := alertFixture(t)
	ctx, admin, kind := context.Background(), f.callers["admin"], storage.AlertHostOffline
	get := func() *AlertView {
		t.Helper()
		v, err := f.svc.GetAlert.Do(ctx, admin, &AlertRequest{Project: "A", ID: ids[kind]})
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	old := get()
	if old.Texts != nil || !old.DefaultName {
		t.Errorf("an alert without texts: %+v", old)
	}

	title, detail := sentence.Of("offline", "Host is offline"), sentence.Of("last_seen", "Last seen %s.", "time", "today")
	rule, err := f.db.Alerts().Rule(ctx, old.RuleID)
	if err != nil {
		t.Fatal(err)
	}
	apply := func(c storage.AlertChanges) {
		t.Helper()
		if err := f.db.Alerts().Apply(ctx, c, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	raise := storage.AlertRaise{
		Rule: rule, HostID: f.hostA.ID, Hostname: "web", Subject: f.hostA.ID, Severity: rule.Severity,
		Title: title.String(), Detail: detail.String(), Texts: storage.AlertTexts{Title: title, Detail: detail},
	}
	apply(storage.AlertChanges{Raise: []storage.AlertRaise{raise}})
	apply(storage.AlertChanges{Resolve: []storage.AlertResolve{{RuleID: rule.ID, Subject: f.hostA.ID, Reason: sentence.Of("back_online", "The host is back online.")}}})
	v := get()
	raw, err := json.Marshal(v.Texts)
	want := `{"title":[{"code":"offline"}],"detail":[{"code":"last_seen","values":{"time":"today"}}],"resolved_reason":[{"code":"back_online"}]}`
	if err != nil || string(raw) != want || v.ResolvedReason != "The host is back online." {
		t.Errorf("texts %s, resolved %q, %v", raw, v.ResolvedReason, err)
	}

	apply(storage.AlertChanges{Raise: []storage.AlertRaise{raise}})
	if v := get(); v.State != storage.AlertOpen || v.Texts.ResolvedReason != nil {
		t.Errorf("the alert that opened again: %+v", v.Texts)
	}
}
