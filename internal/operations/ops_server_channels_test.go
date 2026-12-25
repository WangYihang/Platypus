package operations

import (
	"context"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/alerts"
	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/notify"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
)

func TestServerChannels(t *testing.T) {
	f, _ := alertFixture(t)
	ctx := context.Background()
	f.svc.channels = alerts.NewChannels(f.db, notify.NewWebhookClient(notify.Allowed{}), "https://p.example", nil)
	admin, url := f.callers["global-admin"], map[string]string{"url": "https://hooks.example/x"}
	create := func(caller *Caller, fields AlertChannelFields) (*AlertChannelView, error) {
		fields.Name, fields.Settings = new("Ops"), url
		return f.svc.CreateServerChannel.Do(ctx, caller, &ServerWide[CreateAlertChannelRequest]{CreateAlertChannelRequest{Kind: "slack", AlertChannelFields: fields}})
	}
	change := func(id string, fields AlertChannelFields) error {
		_, err := f.svc.UpdateServerChannel.Do(ctx, admin, &ServerWide[UpdateAlertChannelRequest]{UpdateAlertChannelRequest{ID: id, AlertChannelFields: fields}})
		return err
	}
	of := func(project string) (*AlertChannelView, error) {
		return f.svc.CreateAlertChannel.Do(ctx, admin, &CreateAlertChannelRequest{Project: project, Kind: "slack", AlertChannelFields: AlertChannelFields{Name: new("Chat"), Settings: url}})
	}

	if _, err := create(f.roleCaller(t, "manager", authz.AlertsManage), AlertChannelFields{}); KindOf(err) != apierror.CodeForbidden {
		t.Errorf("an admin of a project: %v", err)
	}
	ch, err := create(admin, AlertChannelFields{HostEvents: new(true), LeastSeverity: new("high")})
	if err != nil || ch.ProjectID != "" || ch.LeastSeverity != "high" || ch.SameAddress != nil {
		t.Fatalf("%+v %v", ch, err)
	}
	for what, fields := range map[string]AlertChannelFields{
		"severity": {LeastSeverity: new("bad")}, "summary": {WeeklySummary: &storage.Schedule{Every: "week", At: "09:00"}}, "nothing": {},
	} {
		if err := change(ch.ID, fields); KindOf(err) != apierror.CodeInvalidArgument {
			t.Errorf("%s: %v", what, err)
		}
	}
	if err := change(ch.ID, AlertChannelFields{LeastSeverity: new("")}); err != nil {
		t.Error(err)
	}

	// Both send to one address; whoever saves the second is told.
	mine, err := of("A")
	if err != nil || len(mine.SameAddress) != 1 || mine.SameAddress[0] != (SameAddress{Name: "Ops"}) {
		t.Fatalf("%+v %v", mine, err)
	}
	if other, err := create(admin, AlertChannelFields{}); err != nil || len(other.SameAddress) != 2 || other.SameAddress[1].Project == "" {
		t.Errorf("%+v %v", other, err)
	}
	page, err := f.svc.ListAlertChannels.Do(ctx, admin, &ListAlertChannelsRequest{Project: "A"})
	if err != nil || len(page.Channels) != 1 || len(page.ServerChannels) != 2 || !page.ServerChannels[0].HostEvents {
		t.Errorf("%+v %v", page, err)
	}

	// What is left of the removed bot is for whoever manages these channels.
	f.svc.channels.OldBot = []string{"--feishu-webhook"}
	ours, err := f.svc.ListServerChannels.Do(ctx, admin, &ServerWide[ListAlertChannelsRequest]{})
	if err != nil || len(ours.OldBotSettings) != 1 {
		t.Errorf("%+v %v", ours, err)
	}
	if page, err = f.svc.ListAlertChannels.Do(ctx, admin, &ListAlertChannelsRequest{Project: "A"}); err != nil || page.OldBotSettings != nil {
		t.Errorf("%+v %v", page, err)
	}

	// Neither is found among those of the other.
	if _, err := f.svc.DeleteAlertChannel.Do(ctx, admin, &AlertChannelRequest{Project: "A", ID: ch.ID}); KindOf(err) != apierror.CodeNotFound {
		t.Errorf("of the server in a project: %v", err)
	}
	if err := change(mine.ID, AlertChannelFields{Name: new("x")}); KindOf(err) != apierror.CodeNotFound {
		t.Errorf("of a project in the server: %v", err)
	}
	if _, err := f.svc.UpdateAlertChannel.Do(ctx, admin, &UpdateAlertChannelRequest{Project: "A", ID: mine.ID, AlertChannelFields: AlertChannelFields{LeastSeverity: new("high")}}); KindOf(err) != apierror.CodeInvalidArgument {
		t.Errorf("severity in a project: %v", err)
	}
}

// Whoever may change settings only cannot have a channel tell what they may not
// read.
func TestServerChannelTellsWhatMayBeRead(t *testing.T) {
	f, _ := alertFixture(t)
	f.svc.channels = alerts.NewChannels(f.db, notify.NewWebhookClient(notify.Allowed{}), "https://p.example", nil)
	now := time.Now()
	if err := f.db.Roles().Create(t.Context(), &storage.Role{Slug: "settings", Name: "settings", IsGlobal: true, CreatedAt: now, UpdatedAt: now}, []string{string(authz.AdminSettings)}); err != nil {
		t.Fatal(err)
	}
	caller := f.roleCaller(t, "other", authz.AlertsManage)
	caller.Role = "settings"
	for what, fields := range map[string]AlertChannelFields{
		"hosts": {HostEvents: new(true)}, "alerts": {LeastSeverity: new("high")}, "events": {Events: &[]string{storage.EventTerminalOpened}},
	} {
		fields.Name, fields.Settings = new("x"), map[string]string{"url": "https://hooks.example/x"}
		_, err := f.svc.CreateServerChannel.Do(t.Context(), caller, &ServerWide[CreateAlertChannelRequest]{CreateAlertChannelRequest{Kind: "slack", AlertChannelFields: fields}})
		if KindOf(err) != apierror.CodeForbidden {
			t.Errorf("%s: %v", what, err)
		}
	}
}

// Nor can somebody whose role on the server holds everything, but who sees only
// some hosts of a project.
func TestServerChannelsNeedAllHosts(t *testing.T) {
	f, _ := alertFixture(t)
	f.svc.channels = alerts.NewChannels(f.db, notify.NewWebhookClient(notify.Allowed{}), "https://p.example", nil)
	admin, err := f.db.Roles().Get(t.Context(), string(user.RoleAdmin))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	if err := f.db.Roles().Create(t.Context(), &storage.Role{Slug: "all", Name: "all", IsGlobal: true, CreatedAt: now, UpdatedAt: now}, admin.Permissions); err != nil {
		t.Fatal(err)
	}
	caller := f.roleCaller(t, "some", authz.HostsRead)
	caller.Role = "all"
	create := func() error {
		_, err := f.svc.CreateServerChannel.Do(t.Context(), caller, &ServerWide[CreateAlertChannelRequest]{CreateAlertChannelRequest{Kind: "slack",
			AlertChannelFields: AlertChannelFields{Name: new("x"), Settings: map[string]string{"url": "https://hooks.example/x"}, HostEvents: new(true)}}})
		return err
	}
	if err := create(); err != nil {
		t.Fatalf("without a limit: %v", err)
	}
	if err := f.db.Projects().RemoveMember(t.Context(), "A", caller.UserID); err != nil {
		t.Fatal(err)
	}
	if err := f.db.Projects().InsertMember(t.Context(), caller.UserID, storage.Membership{ProjectID: "A", Role: "some", Hosts: storage.HostLimit{"role=web"}}); err != nil {
		t.Fatal(err)
	}
	if err := create(); KindOf(err) != apierror.CodeForbidden {
		t.Errorf("with one: %v", err)
	}
}
