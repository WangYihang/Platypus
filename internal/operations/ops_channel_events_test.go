package operations

import (
	"context"
	"slices"
	"testing"

	"github.com/WangYihang/Platypus/internal/alerts"
	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/notify"
	"github.com/WangYihang/Platypus/internal/storage"
)

// Who adds an event has to be allowed to read where it comes from; the
// ones that a channel has already may stay.
func TestChannelEventsNeedTheirSource(t *testing.T) {
	f, _ := alertFixture(t)
	ctx := context.Background()
	f.svc.channels = alerts.NewChannels(f.db, notify.NewWebhookClient(notify.Allowed{}), "https://p.example", nil)
	ch := &storage.AlertChannel{ProjectID: "A", Name: "x", Kind: "json", Enabled: true, Events: []string{storage.EventHostPending}}
	if err := f.db.Alerts().CreateChannel(ctx, ch, storage.ChannelSettings{"url": "https://x.example"}, 20, "", f.svc.now()); err != nil {
		t.Fatal(err)
	}
	only := (&adminFixture{fixture: f}).customCaller(t, authz.AlertsManage)
	for _, c := range []struct {
		who    *Caller
		events []string
		want   apierror.Code
	}{
		{only, []string{storage.EventHostPending}, ""},
		{only, []string{storage.EventHostPending, storage.EventTerminalOpened}, apierror.CodeForbidden},
		{only, []string{storage.EventEnrollmentTokenCreated}, apierror.CodeForbidden},
		{f.callers["admin"], []string{"host.renamed"}, apierror.CodeInvalidArgument},
		{f.callers["admin"], storage.ChannelEvents, apierror.CodeInvalidArgument}, // some are only for the server
		{f.callers["admin"], slices.DeleteFunc(slices.Clone(storage.ChannelEvents), storage.ServerEvent), ""},
		{f.callers["admin"], []string{storage.EventNewAdmin}, apierror.CodeInvalidArgument},
		{only, []string{}, ""},
		{only, []string{storage.EventHostPending}, apierror.CodeForbidden},
	} {
		v, err := f.svc.UpdateAlertChannel.Do(ctx, c.who, &UpdateAlertChannelRequest{Project: "A", ID: ch.ID, Events: &c.events})
		if c.want == "" && (err != nil || len(v.Events) != len(c.events)) || c.want != "" && KindOf(err) != c.want {
			t.Errorf("%s chooses %v: %+v, %v", c.who.Username, c.events, v, err)
		}
	}
}

// What tells more of the hosts needs the right to read them, once.
func TestSettingsThatTellOfHosts(t *testing.T) {
	for kind, name := range map[string]string{"json": alerts.SettingHostDetails, "email": alerts.SettingWeeklyReport} {
		t.Run(name, func(t *testing.T) { testTelling(t, kind, name) })
	}
}

func testTelling(t *testing.T, kind, name string) {
	f, _ := alertFixture(t)
	f.svc.channels = alerts.NewChannels(f.db, notify.NewWebhookClient(notify.Allowed{}), "https://p.example", nil)
	ch := &storage.AlertChannel{ProjectID: "A", Name: "x", Kind: kind, Enabled: true}
	if err := f.db.Alerts().CreateChannel(t.Context(), ch, storage.ChannelSettings{"url": "https://x.example"}, 20, "", f.svc.now()); err != nil {
		t.Fatal(err)
	}
	only := (&adminFixture{fixture: f}).customCaller(t, authz.AlertsManage)
	for _, c := range []struct {
		who   *Caller
		value string
		want  apierror.Code
	}{
		{only, "true", apierror.CodeForbidden},
		{f.callers["admin"], "true", ""},
		{only, "true", ""}, // it is on already
		{only, "", ""},
		{only, "true", apierror.CodeForbidden},
	} {
		_, err := f.svc.UpdateAlertChannel.Do(t.Context(), c.who, &UpdateAlertChannelRequest{
			Project: "A", ID: ch.ID, Settings: map[string]string{name: c.value},
		})
		if (err == nil) != (c.want == "") || err != nil && KindOf(err) != c.want {
			t.Errorf("%s sets %q: %v, want %q", c.who.Username, c.value, err, c.want)
		}
	}
}

// storage tells channels of events by the actions and the status in these
// activity rows (storage/channel_events.go).
func TestActionsBehindChannelEvents(t *testing.T) {
	f, _ := alertFixture(t)
	written := map[string]bool{}
	for _, spec := range f.svc.Specs() {
		if spec.Audit != nil {
			written[spec.Audit.Action] = true
		}
	}
	for _, action := range []string{"shell.open", "plugin.install", "plugin.upgrade", "pat.issue", "install.issue", "join_key.create"} {
		if !written[action] {
			t.Errorf("no operation writes %s any more: its event is never told", action)
		}
	}
	if row := (&BulkTasks{}).endRow(&storage.BulkTask{Kind: "exec"}); row.Action != "bulk_task.end" || BulkInstallInstalled != "installed" {
		t.Errorf("row %+v", row)
	}
}
