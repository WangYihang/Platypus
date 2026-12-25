package operations

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/activity"
	"github.com/WangYihang/Platypus/internal/alerts"
	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/notify"
	"github.com/WangYihang/Platypus/internal/storage"
)

func TestAlertChannels(t *testing.T) {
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
	f.svc.channels = alerts.NewChannels(f.db, notify.NewWebhookClient(allowed), "https://p.example", nil)
	create := func(kind string, fields AlertChannelFields) (*AlertChannelView, error) {
		return f.svc.CreateAlertChannel.Do(ctx, admin, &CreateAlertChannelRequest{Project: "A", Kind: kind, AlertChannelFields: fields})
	}
	url := func(u string) map[string]string { return map[string]string{"url": u} }
	good := srv.URL + "/token-in-the-path"
	for name, bad := range map[string]struct {
		kind   string
		fields AlertChannelFields
	}{
		"unknown kind": {"teams", AlertChannelFields{Name: new("x"), Settings: url(good)}},
		"no name":      {"slack", AlertChannelFields{Settings: url(good)}},
		"no url":       {"slack", AlertChannelFields{Name: new("x")}},
		"internal":     {"slack", AlertChannelFields{Name: new("x"), Settings: url("https://10.0.0.1/")}},
		"slack key":    {"slack", AlertChannelFields{Name: new("x"), Settings: map[string]string{"url": good, "signing_key": "k"}}},
	} {
		if v, err := create(bad.kind, bad.fields); KindOf(err) != apierror.CodeInvalidArgument {
			t.Errorf("%s: %+v, %v", name, v, err)
		}
	}
	ch, err := create("json", AlertChannelFields{Name: new(" Pager "), Settings: map[string]string{"url": " " + good, "signing_key": "the-signing-key"}})
	if err != nil || ch.Name != "Pager" || !ch.Enabled || strings.Join(ch.Settings, " ") != "signing_key url" || ch.Target != strings.TrimPrefix(srv.URL, "http://") || ch.UpdatedByName != "a-admin" {
		t.Fatalf("created %+v, %v", ch, err)
	}
	update := func(fields AlertChannelFields) *AlertChannelView {
		t.Helper()
		v, err := f.svc.UpdateAlertChannel.Do(ctx, admin, &UpdateAlertChannelRequest{Project: "A", ID: ch.ID, AlertChannelFields: fields})
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	settings := func() storage.ChannelSettings {
		t.Helper()
		s, err := f.db.Alerts().ChannelSettings(ctx, ch.ID)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	// What a change leaves out stays.
	if v := update(AlertChannelFields{Name: new("On call")}); v.Name != "On call" || len(v.Settings) != 2 || !maps.Equal(settings(), storage.ChannelSettings{"url": good, "signing_key": "the-signing-key"}) {
		t.Fatalf("renamed %+v", v)
	}

	// A rule names its channels, those of its project only.
	rules, err := f.svc.ListAlertRules.Do(ctx, admin, &ListAlertRulesRequest{Project: "A"})
	if err != nil {
		t.Fatal(err)
	}
	route := func(ids ...string) (*AlertRuleView, error) {
		return f.svc.UpdateAlertRule.Do(ctx, admin, &UpdateAlertRuleRequest{Project: "A", ID: rules.Rules[0].ID, ChannelIDs: &ids})
	}
	if v, err := route(ch.ID, ch.ID); err != nil || len(v.Channels) != 1 || v.Channels[0].Name != "On call" {
		t.Fatalf("rule %+v, %v", v, err)
	}
	other := &storage.AlertChannel{ProjectID: "B", Name: "other", Kind: "slack", Enabled: true}
	if err := f.db.Alerts().CreateChannel(ctx, other, url(good), 5, "u", time.Now()); err != nil {
		t.Fatal(err)
	}
	if v, err := route(ch.ID, other.ID); KindOf(err) != apierror.CodeInvalidArgument {
		t.Fatalf("a channel of another project: %+v, %v", v, err)
	}
	if _, err := f.svc.DeleteAlertChannel.Do(ctx, f.callers["global-admin"], &AlertChannelRequest{Project: "A", ID: other.ID}); KindOf(err) != apierror.CodeNotFound {
		t.Fatalf("deleted through another project: %v", err)
	}

	// A failed message shows on the channel, in the summary and on the
	// alert, from which it is sent again.
	status = http.StatusForbidden
	rule, err := f.db.Alerts().Rule(ctx, rules.Rules[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.db.Alerts().Apply(ctx, storage.AlertChanges{Raise: []storage.AlertRaise{{Rule: rule, HostID: f.hostA.ID, Hostname: "web", Subject: "new", Severity: "high", Title: "new"}}}, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.channels.Send(ctx); err != nil {
		t.Fatal(err)
	}
	page, err := f.svc.ListAlerts.Do(ctx, admin, &ListAlertsRequest{Project: "A", RuleID: rule.ID})
	if err != nil || len(page.Alerts) != 2 {
		t.Fatalf("alerts %+v, %v", page, err)
	}
	a, err := f.svc.GetAlert.Do(ctx, admin, &AlertRequest{Project: "A", ID: page.Alerts[0].ID})
	if err != nil || len(a.Deliveries) != 1 || a.Deliveries[0].State != "failed" || a.Deliveries[0].ChannelName != "On call" || !strings.Contains(a.Deliveries[0].Error, "403") {
		t.Fatalf("alert %+v, %v", a, err)
	}
	if s, err := f.svc.AlertsSummary.Do(ctx, admin, &ProjectRequest{Project: "A"}); err != nil || s.FailingChannels != 1 {
		t.Fatalf("summary %+v, %v", s, err)
	}
	retry := func() error {
		_, err := f.svc.RetryAlertDelivery.Do(ctx, admin, &RetryAlertDeliveryRequest{Project: "A", ID: a.Deliveries[0].ID})
		return err
	}
	if err := retry(); err != nil {
		t.Fatal(err)
	}
	if err := retry(); KindOf(err) != apierror.CodeConflict {
		t.Fatalf("retried a pending message: %v", err)
	}
	messages, err := f.svc.ListAlertChannelDeliveries.Do(ctx, admin, &ListAlertChannelDeliveriesRequest{Project: "A", ID: ch.ID})
	if err != nil || len(messages.Deliveries) != 1 || messages.Deliveries[0].ID != a.Deliveries[0].ID || messages.Deliveries[0].Opened != 1 ||
		messages.Deliveries[0].State != "pending" || messages.Deliveries[0].NextAttemptAtMs == 0 {
		t.Fatalf("messages %+v, %v", messages, err)
	}

	// Host events are not for a channel to where the server's own bot sends.
	f.svc.channels.ServerBot = good
	hostEvents := AlertChannelFields{Name: new("Hosts"), HostEvents: new(true)}
	if v, err := f.svc.UpdateAlertChannel.Do(ctx, admin, &UpdateAlertChannelRequest{Project: "A", ID: ch.ID, AlertChannelFields: hostEvents}); KindOf(err) != apierror.CodeInvalidArgument || strings.Contains(err.Error(), "token") {
		t.Fatalf("told twice: %+v, %v", v, err)
	}
	f.svc.channels.ServerBot = good + "-of-another-group"
	if v := update(hostEvents); !v.HostEvents {
		t.Fatalf("host events %+v", v)
	}
	if v := update(AlertChannelFields{Name: new("On call")}); !v.HostEvents {
		t.Fatalf("renaming turned host events off: %+v", v)
	}
	if v := update(AlertChannelFields{Events: &[]string{storage.EventTerminalOpened, storage.EventInspectionEnded}}); len(v.Events) != 2 {
		t.Fatalf("events %+v", v)
	}
	if v := update(AlertChannelFields{Name: new("On call")}); len(v.Events) != 2 {
		t.Fatalf("renaming turned events off: %+v", v)
	}
	test := func() *AlertChannelTest {
		t.Helper()
		v, err := f.svc.TestAlertChannel.Do(ctx, admin, &AlertChannelRequest{Project: "A", ID: ch.ID})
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
	if v := update(AlertChannelFields{Settings: map[string]string{"signing_key": ""}, Enabled: new(false)}); len(v.Settings) != 1 || v.Enabled || settings()["url"] != good || v.Target != ch.Target {
		t.Fatalf("turned off %+v", v)
	}
	if v, err := f.svc.GetAlert.Do(ctx, admin, &AlertRequest{Project: "A", ID: ids[storage.AlertHostOffline]}); err != nil || v.Deliveries != nil {
		t.Fatalf("an alert that was not sent: %+v, %v", v, err)
	}
	for range MaxAlertChannels - 1 {
		if _, err := create("slack", AlertChannelFields{Name: new("x"), Settings: url(good)}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := create("slack", AlertChannelFields{Name: new("x"), Settings: url(good)}); KindOf(err) != apierror.CodeConflict {
		t.Fatalf("one channel too many: %v", err)
	}
	if _, err := f.svc.DeleteAlertChannel.Do(ctx, admin, &AlertChannelRequest{Project: "A", ID: ch.ID}); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"viewer", "operator"} {
		if _, err := f.svc.ListAlertChannels.Do(ctx, f.callers[name], &ListAlertChannelsRequest{Project: "A"}); KindOf(err) != apierror.CodeForbidden {
			t.Errorf("%s lists channels: %v", name, err)
		}
	}

	// Neither the URL nor the key is in the audit log or stored readable.
	rec.Close()
	rows, _, err := f.db.Activities().List(ctx, storage.AllHosts(), storage.ActivityFilter{Limit: 200})
	if err != nil {
		t.Fatal(err)
	}
	log, err := json.Marshal(rows)
	if err != nil {
		t.Fatal(err)
	}
	for _, action := range []string{"create", "update", "delete", "test"} {
		if !strings.Contains(string(log), "alert_channel."+action) {
			t.Errorf("no %s in the audit log", action)
		}
	}
	var stored string
	if err := f.db.QueryRowContext(ctx, `SELECT settings FROM alert_channels WHERE id = ?`, other.ID).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	for _, private := range []string{"token-in-the-path", "the-signing-key"} {
		if strings.Contains(string(log)+stored, private) {
			t.Errorf("%q is readable in the database", private)
		}
	}
}

func TestAlertChannelLanguage(t *testing.T) {
	f, _ := alertFixture(t)
	ctx, admin := context.Background(), f.callers["admin"]
	f.svc.channels = alerts.NewChannels(f.db, notify.NewWebhookClient(notify.Allowed{}), "https://p.example", nil)
	create := func(kind string, language *string) (*AlertChannelView, error) {
		return f.svc.CreateAlertChannel.Do(ctx, admin, &CreateAlertChannelRequest{Project: "A", Kind: kind, AlertChannelFields: AlertChannelFields{
			Name: new("x"), Language: language, Settings: map[string]string{"url": "https://hooks.example/x"},
		}})
	}
	ch, err := create("slack", nil)
	if err != nil || ch.Language != "en-US" {
		t.Fatalf("without a language: %+v, %v", ch, err)
	}
	if v, err := create("slack", new("zh-CN")); err != nil || v.Language != "zh-CN" {
		t.Errorf("in Chinese: %+v, %v", v, err)
	}
	if v, err := create("json", new("zh-CN")); KindOf(err) != apierror.CodeInvalidArgument {
		t.Errorf("JSON in Chinese: %+v, %v", v, err)
	}
	for language, code := range map[string]apierror.Code{"zh-CN": "", "fr": apierror.CodeInvalidArgument} {
		v, err := f.svc.UpdateAlertChannel.Do(ctx, admin, &UpdateAlertChannelRequest{Project: "A", ID: ch.ID, AlertChannelFields: AlertChannelFields{Language: &language}})
		if (err == nil) != (code == "") || err != nil && KindOf(err) != code || err == nil && v.Language != language {
			t.Errorf("changed to %s: %+v, %v", language, v, err)
		}
	}
	if stored, err := f.db.Alerts().Channel(ctx, ch.ID); err != nil || stored.Language != "zh-CN" {
		t.Errorf("stored %+v, %v", stored, err)
	}
}

func TestAlertChannelWeeklySummary(t *testing.T) {
	f, _ := alertFixture(t)
	ctx, admin := context.Background(), f.callers["admin"]
	f.svc.channels = alerts.NewChannels(f.db, notify.NewWebhookClient(notify.Allowed{}), "https://p.example", nil)
	ch, err := f.svc.CreateAlertChannel.Do(ctx, admin, &CreateAlertChannelRequest{Project: "A", Kind: "slack", AlertChannelFields: AlertChannelFields{
		Name: new("x"), Settings: map[string]string{"url": "https://hooks.example/x"},
	}})
	if err != nil || ch.WeeklySummary != nil {
		t.Fatalf("off at first: %+v, %v", ch, err)
	}
	update := func(c *Caller, fields AlertChannelFields) (*AlertChannelView, error) {
		return f.svc.UpdateAlertChannel.Do(ctx, c, &UpdateAlertChannelRequest{Project: "A", ID: ch.ID, AlertChannelFields: fields})
	}
	next := func() int64 {
		t.Helper()
		w, err := f.db.Alerts().Channel(ctx, ch.ID)
		if err != nil {
			t.Fatal(err)
		}
		return w.SummaryNextAt
	}
	monday := storage.Schedule{Every: storage.EveryWeek, Weekday: "monday", At: "09:00"}
	if v, err := update(f.roleCaller(t, "alerter", authz.AlertsManage, authz.HostsRead), AlertChannelFields{WeeklySummary: &monday}); KindOf(err) != apierror.CodeForbidden {
		t.Errorf("without inventory:read: %+v, %v", v, err)
	}
	if v, err := update(admin, AlertChannelFields{WeeklySummary: &storage.Schedule{Every: storage.EveryDay, At: "09:00"}}); KindOf(err) != apierror.CodeInvalidArgument {
		t.Errorf("every day: %+v, %v", v, err)
	}
	if v, err := update(admin, AlertChannelFields{WeeklySummary: &monday}); err != nil || v.WeeklySummary == nil || *v.WeeklySummary != monday || next() == 0 {
		t.Fatalf("on: %+v, %v", v, err)
	}
	if v, err := update(admin, AlertChannelFields{Enabled: new(false)}); err != nil || v.WeeklySummary == nil || next() != 0 {
		t.Errorf("a channel that is off: %+v, %v", v, err)
	}
	if v, err := update(admin, AlertChannelFields{Enabled: new(true)}); err != nil || v.WeeklySummary == nil || next() == 0 {
		t.Errorf("on again: %+v, %v", v, err)
	}
	if v, err := update(admin, AlertChannelFields{WeeklySummary: &storage.Schedule{}}); err != nil || v.WeeklySummary != nil || next() != 0 {
		t.Errorf("off: %+v, %v", v, err)
	}
}

func TestEmailChannels(t *testing.T) {
	f, _ := alertFixture(t)
	ctx, admin := context.Background(), f.callers["admin"]
	rec := activity.New(f.db)
	activity.SetRecorder(rec)
	t.Cleanup(func() { activity.SetRecorder(nil) })
	f.svc.channels = alerts.NewChannels(f.db, notify.NewWebhookClient(notify.Allowed{}), "https://p.example", nil)
	to := func(list string) map[string]string { return map[string]string{"recipients": list} }
	create := func() (*AlertChannelView, error) {
		return f.svc.CreateAlertChannel.Do(ctx, admin, &CreateAlertChannelRequest{Project: "A", Kind: "email", Name: new("Mail"), Settings: to("a@example.com b@example.com")})
	}
	unavailable := func() string {
		page, err := f.svc.ListAlertChannels.Do(ctx, admin, &ListAlertChannelsRequest{Project: "A"})
		if err != nil {
			t.Fatal(err)
		}
		return page.Unavailable["email"]
	}
	if _, err := create(); KindOf(err) != apierror.CodeInvalidArgument || !strings.Contains(unavailable(), "no mail server") {
		t.Fatalf("without a mail server: %v, %q", err, unavailable())
	}
	f.svc.channels.SMTP = &notify.SMTP{}
	ch, err := create()
	if err != nil || ch.Target != "a@example.com, b@example.com" || unavailable() != "" {
		t.Fatalf("%+v, %v", ch, err)
	}
	if _, err := f.svc.UpdateAlertChannel.Do(ctx, admin, &UpdateAlertChannelRequest{Project: "A", ID: ch.ID, Settings: to("b@example.com, c@example.com")}); err != nil {
		t.Fatal(err)
	}
	rec.Close()
	rows, _, err := f.db.Activities().List(ctx, storage.AllHosts(), storage.ActivityFilter{Limit: 200})
	if err != nil {
		t.Fatal(err)
	}
	log, err := json.Marshal(rows)
	if err != nil {
		t.Fatal(err)
	}
	meta := strings.ReplaceAll(string(log), `\`, "")
	if !strings.Contains(meta, `"recipients_added":["c@example.com"]`) || !strings.Contains(meta, `"recipients_removed":["a@example.com"]`) {
		t.Fatalf("audit %s", meta)
	}
}

// The channel has the time zone, its summary has not one of its own.
func TestAlertChannelTimeZone(t *testing.T) {
	f, _ := alertFixture(t)
	ctx, admin := context.Background(), f.callers["admin"]
	f.svc.channels = alerts.NewChannels(f.db, notify.NewWebhookClient(notify.Allowed{}), "https://p.example", nil)
	create := func() *AlertChannelView {
		t.Helper()
		ch, err := f.svc.CreateAlertChannel.Do(ctx, admin, &CreateAlertChannelRequest{Project: "A", Kind: "slack", AlertChannelFields: AlertChannelFields{
			Name: new("x"), Settings: map[string]string{"url": "https://hooks.example/x"}, WeeklySummary: &storage.Schedule{Every: storage.EveryWeek, Weekday: "monday", At: "09:00"},
		}})
		if err != nil {
			t.Fatal(err)
		}
		return ch
	}
	if ch := create(); ch.TimeZone != "UTC" {
		t.Errorf("a server without one: %+v", ch)
	}
	f.svc.channels.DefaultZone = func() string { return "Asia/Shanghai" }
	ch := create()
	next := func() int64 {
		t.Helper()
		w, err := f.db.Alerts().Channel(ctx, ch.ID)
		if err != nil {
			t.Fatal(err)
		}
		return w.SummaryNextAt
	}
	shanghai := next()
	update := func(fields AlertChannelFields) (*AlertChannelView, error) {
		return f.svc.UpdateAlertChannel.Do(ctx, admin, &UpdateAlertChannelRequest{Project: "A", ID: ch.ID, AlertChannelFields: fields})
	}
	v, err := update(AlertChannelFields{TimeZone: new("Asia/Tokyo")})
	if err != nil || ch.TimeZone != "Asia/Shanghai" || v.TimeZone != "Asia/Tokyo" || (shanghai-next())%(24*3600_000) != 3600_000 {
		t.Errorf("%+v, then %+v, %v; %d, then %d", ch, v, err, shanghai, next())
	}
	for _, fields := range []AlertChannelFields{{TimeZone: new("Local")}, {TimeZone: new("Berlin")}, {WeeklySummary: &storage.Schedule{Every: storage.EveryWeek, Weekday: "monday", At: "09:00", TimeZone: "UTC"}}} {
		if v, err := update(fields); KindOf(err) != apierror.CodeInvalidArgument {
			t.Errorf("%+v, %v", v, err)
		}
	}
}

// Nobody has a channel told what they may not read.
func TestAlertChannelTellsWhatMayBeRead(t *testing.T) {
	f, _ := alertFixture(t)
	ctx := context.Background()
	f.svc.channels = alerts.NewChannels(f.db, notify.NewWebhookClient(notify.Allowed{}), "https://p.example", nil)
	ch, err := f.svc.CreateAlertChannel.Do(ctx, f.callers["admin"], &CreateAlertChannelRequest{Project: "A", Kind: "slack", AlertChannelFields: AlertChannelFields{
		Name: new("x"), Settings: map[string]string{"url": "https://hooks.example/x"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	on := func(name string) AlertChannelFields {
		return AlertChannelFields{Settings: map[string]string{name: "true"}}
	}
	hosts := AlertChannelFields{HostEvents: new(true)}
	for i, c := range []struct {
		what   string
		fields AlertChannelFields
		may    []authz.Action
		ok     bool
	}{
		{"addresses", on("addresses"), nil, false},
		{"note", on("note"), nil, false},
		{"people", on("people"), []authz.Action{authz.HostsRead}, false},
		{"hosts", hosts, []authz.Action{authz.HostsRead}, false},
		{"people", on("people"), []authz.Action{authz.ActivityRead}, true},
		{"note", on("note"), []authz.Action{authz.HostsRead}, true},
		{"hosts", hosts, []authz.Action{authz.HostsRead, authz.InventoryRead}, true},
		{"hosts that are on", hosts, nil, true},
	} {
		caller := f.roleCaller(t, fmt.Sprint("role", i), append(c.may, authz.AlertsManage)...)
		_, err := f.svc.UpdateAlertChannel.Do(ctx, caller, &UpdateAlertChannelRequest{Project: "A", ID: ch.ID, AlertChannelFields: c.fields})
		if c.ok != (err == nil) || err != nil && KindOf(err) != apierror.CodeForbidden {
			t.Errorf("%s with %v: %v", c.what, c.may, err)
		}
	}
}
