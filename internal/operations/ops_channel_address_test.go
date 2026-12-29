package operations

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/alerts"
	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/notify"
	"github.com/WangYihang/Platypus/internal/storage"
)

// Whoever gives a channel another address may read all that it tells, whoever
// had it told that.
func TestChannelAddressNeedsWhatItTells(t *testing.T) {
	f, _ := alertFixture(t)
	f.svc.channels = alerts.NewChannels(f.db, notify.NewWebhookClient(notify.Allowed{}), "https://p.example", nil)
	hosts := []authz.Action{authz.HostsRead, authz.InventoryRead}
	week := &storage.Schedule{Every: "week", Weekday: "monday", At: "09:00"}
	const before, after = "https://hooks.example/x", "https://hooks.example/y"
	moved := AlertChannelFields{Settings: map[string]string{"url": after}}
	n := 0
	for what, c := range map[string]struct {
		kind   string
		tells  AlertChannelFields
		change AlertChannelFields
		needs  []authz.Action
	}{
		"nothing":        {"slack", AlertChannelFields{}, moved, nil},
		"hosts":          {"slack", AlertChannelFields{HostEvents: new(true)}, moved, hosts},
		"addresses":      {"slack", AlertChannelFields{Settings: map[string]string{"addresses": "true"}}, moved, hosts[:1]},
		"note":           {"slack", AlertChannelFields{Settings: map[string]string{"note": "true"}}, moved, hosts[:1]},
		"people":         {"slack", AlertChannelFields{Settings: map[string]string{"people": "true"}}, moved, []authz.Action{authz.ActivityRead}},
		"details":        {"json", AlertChannelFields{Settings: map[string]string{"host_details": "true"}}, moved, hosts[:1]},
		"a terminal":     {"slack", AlertChannelFields{Events: &[]string{storage.EventTerminalOpened}}, moved, []authz.Action{authz.ActivityRead}},
		"a token":        {"slack", AlertChannelFields{Events: &[]string{storage.EventEnrollmentTokenCreated}}, moved, []authz.Action{authz.HostsEnroll}},
		"an inspection":  {"slack", AlertChannelFields{Events: &[]string{storage.EventInspectionEnded}}, moved, hosts[1:]},
		"the week":       {"slack", AlertChannelFields{WeeklySummary: week}, moved, hosts},
		"off by then":    {"slack", AlertChannelFields{HostEvents: new(true)}, AlertChannelFields{HostEvents: new(false), Settings: moved.Settings}, nil},
		"same address":   {"slack", AlertChannelFields{HostEvents: new(true)}, AlertChannelFields{Settings: map[string]string{"url": before + " "}}, nil},
		"another key":    {"json", AlertChannelFields{HostEvents: new(true)}, AlertChannelFields{Settings: map[string]string{"signing_key": "k"}}, hosts},
		"name and words": {"slack", AlertChannelFields{HostEvents: new(true)}, AlertChannelFields{Name: new("y"), Enabled: new(false), Language: new("zh-CN"), TimeZone: new("Asia/Tokyo")}, nil},
	} {
		c.tells.Name = new("x")
		c.tells.Settings = maps.Clone(c.tells.Settings)
		if c.tells.Settings == nil {
			c.tells.Settings = map[string]string{}
		}
		c.tells.Settings["url"] = before
		ch, err := f.svc.CreateAlertChannel.Do(t.Context(), f.callers["global-admin"], &CreateAlertChannelRequest{Project: "A", Kind: c.kind, AlertChannelFields: c.tells})
		if err != nil {
			t.Fatalf("%s: %v", what, err)
		}
		change := func(may ...authz.Action) error {
			n++
			fields := c.change
			fields.Settings = maps.Clone(fields.Settings)
			_, err := f.svc.UpdateAlertChannel.Do(t.Context(), f.roleCaller(t, fmt.Sprint("role", n), slices.Concat(may, []authz.Action{authz.AlertsManage})...), &UpdateAlertChannelRequest{Project: "A", ID: ch.ID, AlertChannelFields: fields})
			return err
		}
		for i, missing := range c.needs {
			rest := slices.Concat(c.needs[:i], c.needs[i+1:])
			if err := change(rest...); KindOf(err) != apierror.CodeForbidden || !strings.Contains(err.Error(), string(missing)) || !strings.Contains(err.Error(), "address") {
				t.Errorf("%s without %s: %v", what, missing, err)
			}
		}
		if err := change(c.needs...); err != nil {
			t.Errorf("%s with %v: %v", what, c.needs, err)
		}
		if err := f.db.Alerts().DeleteChannel(t.Context(), ch.ID, nil, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
}

// Every save of the form has the recipients of a mail, changed or not.
func TestRecipientsThatStay(t *testing.T) {
	f, _ := alertFixture(t)
	f.svc.channels = alerts.NewChannels(f.db, notify.NewWebhookClient(notify.Allowed{}), "https://p.example", nil)
	ch := &storage.AlertChannel{ProjectID: "A", Name: "x", Kind: alerts.ChannelEmail, Target: "a@example.com, b@example.com", Enabled: true, HostEvents: true}
	if err := f.db.Alerts().CreateChannel(t.Context(), ch, storage.ChannelSettings{"recipients": ch.Target}, 5, "u", time.Now()); err != nil {
		t.Fatal(err)
	}
	caller := f.roleCaller(t, "manager", authz.AlertsManage)
	for recipients, ok := range map[string]bool{"a@example.com,b@example.com": true, "a@example.com, c@example.com": false} {
		_, err := f.svc.UpdateAlertChannel.Do(t.Context(), caller, &UpdateAlertChannelRequest{Project: "A", ID: ch.ID, AlertChannelFields: AlertChannelFields{
			Name: new("y"), Settings: map[string]string{"recipients": recipients},
		}})
		if ok != (err == nil) {
			t.Errorf("%s: %v", recipients, err)
		}
	}
}

// What did not arrive could be sent again, to the new address.
func TestChannelAddressAndUnsentMessages(t *testing.T) {
	f, _ := alertFixture(t)
	f.svc.channels = alerts.NewChannels(f.db, notify.NewWebhookClient(notify.Allowed{}), "https://p.example", nil)
	ch, err := f.svc.CreateAlertChannel.Do(t.Context(), f.callers["global-admin"], &CreateAlertChannelRequest{Project: "A", Kind: "slack", AlertChannelFields: AlertChannelFields{Name: new("x"), Settings: map[string]string{"url": "https://hooks.example/x"}}})
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`INSERT INTO alert_deliveries (id, channel_id, state, next_attempt_at, created_at) VALUES ('d', ?, 'failed', 0, 0)`,
		`INSERT INTO event_notices (id, channel_id, event, at, data, due_at, delivery_id) VALUES ('e', ?, 'terminal.opened', 0, '{}', 0, 'd')`,
		`INSERT INTO alert_deliveries (id, channel_id, state, next_attempt_at, created_at, summary) VALUES ('w', ?, 'failed', 0, 0, '{}')`,
	} {
		if _, err := f.db.ExecContext(t.Context(), q, ch.ID); err != nil {
			t.Fatal(err)
		}
	}
	caller := f.roleCaller(t, "manager", authz.AlertsManage)
	move := func() error {
		_, err := f.svc.UpdateAlertChannel.Do(t.Context(), caller, &UpdateAlertChannelRequest{Project: "A", ID: ch.ID, AlertChannelFields: AlertChannelFields{Settings: map[string]string{"url": "https://hooks.example/y"}}})
		return err
	}
	// An event and a weekly summary.
	if err := move(); KindOf(err) != apierror.CodeForbidden || !strings.Contains(err.Error(), "activity:read, hosts:read, inventory:read") {
		t.Errorf("two failed: %v", err)
	}
	if _, err := f.db.ExecContext(t.Context(), `UPDATE alert_deliveries SET state = 'sent'`); err != nil {
		t.Fatal(err)
	}
	if err := move(); err != nil {
		t.Errorf("all arrived: %v", err)
	}
}

func TestServerChannelAddressNeedsWhatItTells(t *testing.T) {
	f, _ := alertFixture(t)
	f.svc.channels = alerts.NewChannels(f.db, notify.NewWebhookClient(notify.Allowed{}), "https://p.example", nil)
	now := time.Now()
	if err := f.db.Roles().Create(t.Context(), &storage.Role{Slug: "settings", Name: "settings", IsGlobal: true, CreatedAt: now, UpdatedAt: now}, []string{string(authz.AdminSettings)}); err != nil {
		t.Fatal(err)
	}
	// What they may in one project does not count for all.
	caller := f.roleCaller(t, "other", authz.AlertsManage, authz.HostsRead, authz.InventoryRead, authz.ActivityRead)
	caller.Role = "settings"
	for what, tells := range map[string]AlertChannelFields{
		"hosts": {HostEvents: new(true)}, "alerts": {LeastSeverity: new("high")}, "events": {Events: &[]string{storage.EventTerminalOpened}}, "accounts": {}, "nothing": {Events: &[]string{storage.EventServerDiskLow}},
	} {
		tells.Name, tells.Settings = new("x"), map[string]string{"url": "https://hooks.example/x"}
		ch, err := f.svc.CreateServerChannel.Do(t.Context(), f.callers["global-admin"], &ServerWide[CreateAlertChannelRequest]{CreateAlertChannelRequest{Kind: "slack", AlertChannelFields: tells}})
		if err != nil {
			t.Fatal(err)
		}
		change := func(fields AlertChannelFields) error {
			_, err := f.svc.UpdateServerChannel.Do(t.Context(), caller, &ServerWide[UpdateAlertChannelRequest]{UpdateAlertChannelRequest{ID: ch.ID, AlertChannelFields: fields}})
			return err
		}
		if err := change(AlertChannelFields{Name: new("y")}); err != nil {
			t.Errorf("%s, a name: %v", what, err)
		}
		err = change(AlertChannelFields{Settings: map[string]string{"url": "https://hooks.example/y"}})
		if refused := KindOf(err) == apierror.CodeForbidden; refused != (what != "nothing") || !refused && err != nil {
			t.Errorf("%s, an address: %v", what, err)
		}
	}
}

// The scope of a token counts, not only what its owner may read.
func TestChannelAddressWithAToken(t *testing.T) {
	f, _ := alertFixture(t)
	f.svc.channels = alerts.NewChannels(f.db, notify.NewWebhookClient(notify.Allowed{}), "https://p.example", nil)
	owner := f.callers["admin"]
	ch, err := f.svc.CreateAlertChannel.Do(t.Context(), owner, &CreateAlertChannelRequest{Project: "A", Kind: "slack", AlertChannelFields: AlertChannelFields{
		Name: new("x"), Events: &[]string{storage.EventTerminalOpened}, Settings: map[string]string{"url": "https://hooks.example/x"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	token := *owner
	token.Token, token.TokenID, token.Limits = true, "t", &storage.TokenProjects{All: true}
	token.Scopes = []string{string(authz.AlertsManage)}
	_, err = f.svc.UpdateAlertChannel.Do(t.Context(), &token, &UpdateAlertChannelRequest{Project: "A", ID: ch.ID, AlertChannelFields: AlertChannelFields{Settings: map[string]string{"url": "https://hooks.example/y"}}})
	if KindOf(err) != apierror.CodeForbidden || !strings.Contains(err.Error(), string(authz.ActivityRead)) {
		t.Error(err)
	}
}
