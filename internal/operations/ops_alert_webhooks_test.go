package operations

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/activity"
	"github.com/WangYihang/Platypus/internal/alerts"
	"github.com/WangYihang/Platypus/internal/notify"
	"github.com/WangYihang/Platypus/internal/storage"
)

func TestAlertWebhooks(t *testing.T) {
	f, ids := alertFixture(t)
	ctx, admin := context.Background(), f.callers["admin"]
	rec := activity.New(f.db)
	activity.SetRecorder(rec)
	t.Cleanup(func() { activity.SetRecorder(nil) })
	status := http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(status) }))
	defer srv.Close()
	allowed, err := notify.ParseAllowed([]string{"127.0.0.0/8"})
	if err != nil {
		t.Fatal(err)
	}
	f.svc.webhooks = alerts.NewWebhooks(f.db, notify.NewWebhookClient(allowed), "https://p.example", nil)
	create := func(format string, fields AlertWebhookFields) (*AlertWebhookView, error) {
		return f.svc.CreateAlertWebhook.Do(ctx, admin, &CreateAlertWebhookRequest{Project: "A", Format: format, AlertWebhookFields: fields})
	}
	good := srv.URL + "/token-in-the-path"
	for name, bad := range map[string]struct {
		format string
		fields AlertWebhookFields
	}{
		"unknown format": {"discord", AlertWebhookFields{Name: ptr("x"), URL: &good}},
		"no name":        {"slack", AlertWebhookFields{URL: &good}},
		"no url":         {"slack", AlertWebhookFields{Name: ptr("x")}},
		"internal":       {"slack", AlertWebhookFields{Name: ptr("x"), URL: ptr("https://10.0.0.1/")}},
		"slack key":      {"slack", AlertWebhookFields{Name: ptr("x"), URL: &good, SigningKey: ptr("k")}},
	} {
		if v, err := create(bad.format, bad.fields); KindOf(err) != KindInvalidArgument {
			t.Errorf("%s: %+v, %v", name, v, err)
		}
	}
	hook, err := create("generic", AlertWebhookFields{Name: ptr(" Pager "), URL: ptr(" " + good), SigningKey: ptr("the-signing-key")})
	if err != nil || hook.Name != "Pager" || !hook.Enabled || !hook.Signed || hook.Host != strings.TrimPrefix(srv.URL, "http://") || hook.UpdatedByName != "a-admin" {
		t.Fatalf("created %+v, %v", hook, err)
	}
	update := func(fields AlertWebhookFields) *AlertWebhookView {
		t.Helper()
		v, err := f.svc.UpdateAlertWebhook.Do(ctx, admin, &UpdateAlertWebhookRequest{Project: "A", ID: hook.ID, AlertWebhookFields: fields})
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	secrets := func() storage.WebhookSecrets {
		t.Helper()
		s, err := f.db.Alerts().WebhookSecrets(ctx, hook.ID)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	// What a change leaves out stays.
	if v := update(AlertWebhookFields{Name: ptr("On call")}); v.Name != "On call" || !v.Signed || secrets() != (storage.WebhookSecrets{URL: good, SigningKey: "the-signing-key"}) {
		t.Fatalf("renamed %+v", v)
	}

	// A rule names its webhooks, those of its project only.
	rules, err := f.svc.ListAlertRules.Do(ctx, admin, &ListAlertRulesRequest{Project: "A"})
	if err != nil {
		t.Fatal(err)
	}
	route := func(ids ...string) (*AlertRuleView, error) {
		return f.svc.UpdateAlertRule.Do(ctx, admin, &UpdateAlertRuleRequest{Project: "A", ID: rules.Rules[0].ID, AlertRuleFields: AlertRuleFields{WebhookIDs: &ids}})
	}
	if v, err := route(hook.ID, hook.ID); err != nil || len(v.Webhooks) != 1 || v.Webhooks[0].Name != "On call" {
		t.Fatalf("rule %+v, %v", v, err)
	}
	other := &storage.AlertWebhook{ProjectID: "B", Name: "other", Format: "slack", Enabled: true}
	if err := f.db.Alerts().CreateWebhook(ctx, other, storage.WebhookSecrets{URL: good}, 5, "u", time.Now()); err != nil {
		t.Fatal(err)
	}
	if v, err := route(hook.ID, other.ID); KindOf(err) != KindInvalidArgument {
		t.Fatalf("a webhook of another project: %+v, %v", v, err)
	}
	if _, err := f.svc.DeleteAlertWebhook.Do(ctx, f.callers["global-admin"], &AlertWebhookRequest{Project: "A", ID: other.ID}); KindOf(err) != KindNotFound {
		t.Fatalf("deleted through another project: %v", err)
	}

	// A failed message shows on the webhook, in the summary and on the
	// alert, from which it is sent again.
	status = http.StatusForbidden
	rule, err := f.db.Alerts().Rule(ctx, rules.Rules[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.db.Alerts().Apply(ctx, storage.AlertChanges{Raise: []storage.AlertRaise{{Rule: rule, HostID: f.hostA.ID, Hostname: "web", Subject: "new", Severity: "high", Title: "new"}}}, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.webhooks.Send(ctx); err != nil {
		t.Fatal(err)
	}
	page, err := f.svc.ListAlerts.Do(ctx, admin, &ListAlertsRequest{Project: "A", RuleID: rule.ID})
	if err != nil || len(page.Alerts) != 2 {
		t.Fatalf("alerts %+v, %v", page, err)
	}
	a, err := f.svc.GetAlert.Do(ctx, admin, &AlertRequest{Project: "A", ID: page.Alerts[0].ID})
	if err != nil || len(a.Deliveries) != 1 || a.Deliveries[0].State != "failed" || a.Deliveries[0].WebhookName != "On call" || !strings.Contains(a.Deliveries[0].Error, "403") {
		t.Fatalf("alert %+v, %v", a, err)
	}
	if s, err := f.svc.AlertsSummary.Do(ctx, admin, &ProjectRequest{Project: "A"}); err != nil || s.FailingWebhooks != 1 {
		t.Fatalf("summary %+v, %v", s, err)
	}
	retry := func() error {
		_, err := f.svc.RetryAlertDelivery.Do(ctx, admin, &RetryAlertDeliveryRequest{Project: "A", ID: a.Deliveries[0].ID})
		return err
	}
	if err := retry(); err != nil {
		t.Fatal(err)
	}
	if err := retry(); KindOf(err) != KindConflict {
		t.Fatalf("retried a pending message: %v", err)
	}
	test := func() *AlertWebhookTest {
		t.Helper()
		v, err := f.svc.TestAlertWebhook.Do(ctx, admin, &AlertWebhookRequest{Project: "A", ID: hook.ID})
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	if v := test(); v.OK || !strings.Contains(v.Error, "403") {
		t.Fatalf("test %+v", v)
	}
	status = http.StatusNoContent
	if v := test(); !v.OK {
		t.Fatalf("test %+v", v)
	}
	if v := update(AlertWebhookFields{SigningKey: ptr(""), Enabled: ptr(false)}); v.Signed || v.Enabled || secrets().URL != good {
		t.Fatalf("turned off %+v", v)
	}
	if v, err := f.svc.GetAlert.Do(ctx, admin, &AlertRequest{Project: "A", ID: ids[storage.AlertHostOffline]}); err != nil || v.Deliveries != nil {
		t.Fatalf("an alert that was not sent: %+v, %v", v, err)
	}
	for range MaxAlertWebhooks - 1 {
		if _, err := create("slack", AlertWebhookFields{Name: ptr("x"), URL: &good}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := create("slack", AlertWebhookFields{Name: ptr("x"), URL: &good}); KindOf(err) != KindConflict {
		t.Fatalf("one webhook too many: %v", err)
	}
	if _, err := f.svc.DeleteAlertWebhook.Do(ctx, admin, &AlertWebhookRequest{Project: "A", ID: hook.ID}); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"viewer", "operator"} {
		if _, err := f.svc.ListAlertWebhooks.Do(ctx, f.callers[name], &ListAlertWebhooksRequest{Project: "A"}); KindOf(err) != KindForbidden {
			t.Errorf("%s lists webhooks: %v", name, err)
		}
	}

	// Neither the URL nor the key is in the audit log or stored readable.
	rec.Close()
	rows, _, err := f.db.Activities().List(ctx, storage.ActivityFilter{Limit: 200})
	if err != nil {
		t.Fatal(err)
	}
	log, err := json.Marshal(rows)
	if err != nil {
		t.Fatal(err)
	}
	for _, action := range []string{"create", "update", "delete", "test"} {
		if !strings.Contains(string(log), "alert_webhook."+action) {
			t.Errorf("no %s in the audit log", action)
		}
	}
	var stored string
	if err := f.db.QueryRowContext(ctx, `SELECT url FROM alert_webhooks WHERE id = ?`, other.ID).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	for _, private := range []string{"token-in-the-path", "the-signing-key"} {
		if strings.Contains(string(log)+stored, private) {
			t.Errorf("%q is readable in the database", private)
		}
	}
}
