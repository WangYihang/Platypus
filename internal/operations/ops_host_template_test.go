package operations

import (
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/alerts"
	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/notify"
	"github.com/WangYihang/Platypus/internal/storage"
)

func TestHostTemplates(t *testing.T) {
	f, _ := alertFixture(t)
	f.svc.channels = alerts.NewChannels(f.db, notify.NewWebhookClient(notify.Allowed{}), "https://p.example", nil)
	admin := f.callers["global-admin"]
	create := func(kind string, tmpl storage.HostTemplate, settings map[string]string) (*AlertChannelView, error) {
		settings["url"] = "https://hooks.example/x"
		return f.svc.CreateAlertChannel.Do(t.Context(), admin, &CreateAlertChannelRequest{Project: "A", Kind: kind, AlertChannelFields: AlertChannelFields{
			Name: new("Ops"), Settings: settings, HostTemplate: &tmpl,
		}})
	}
	change := func(id string, fields AlertChannelFields) (*AlertChannelView, error) {
		return f.svc.UpdateAlertChannel.Do(t.Context(), admin, &UpdateAlertChannelRequest{Project: "A", ID: id, AlertChannelFields: fields})
	}
	own := storage.HostTemplate{Title: "{{.Host}}", Text: "{{.PrimaryIP}}"}

	if _, err := create("slack", own, map[string]string{}); KindOf(err) != apierror.CodeInvalidArgument || !strings.Contains(err.Error(), "text, line 1: the field .PrimaryIP needs the setting addresses") {
		t.Errorf("addresses are off: %v", err)
	}
	if _, err := create("json", own, map[string]string{}); KindOf(err) != apierror.CodeInvalidArgument {
		t.Errorf("json: %v", err)
	}
	ch, err := create("slack", own, map[string]string{alerts.SettingAddresses: "true"})
	if err != nil || ch.HostTemplate == nil || *ch.HostTemplate != own {
		t.Fatalf("%+v %v", ch, err)
	}
	if _, err := change(ch.ID, AlertChannelFields{Settings: map[string]string{alerts.SettingAddresses: ""}}); KindOf(err) != apierror.CodeInvalidArgument {
		t.Errorf("addresses go off: %v", err)
	}
	if ch, err := change(ch.ID, AlertChannelFields{Settings: map[string]string{alerts.SettingAddresses: ""}, HostTemplate: &storage.HostTemplate{}}); err != nil || ch.HostTemplate != nil {
		t.Errorf("without a template: %+v %v", ch, err)
	}
}

func TestPreviewHostMessage(t *testing.T) {
	f, _ := alertFixture(t)
	f.svc.channels = alerts.NewChannels(f.db, notify.NewWebhookClient(notify.Allowed{}), "https://p.example", nil)
	host, name := f.hostA.ID, f.hostA.Hostname
	preview := func(caller *Caller, project, id, text string) (*alerts.HostPreview, error) {
		req := PreviewHostMessageRequest{Project: project, PreviewHostMessageFields: PreviewHostMessageFields{Language: "en-US", TimeZone: "UTC", HostID: id}}
		if text != "" {
			req.HostTemplate = &storage.HostTemplate{Text: text}
		}
		if project == "" {
			return f.svc.PreviewServerHostMessage.Do(t.Context(), caller, &ServerWide[PreviewHostMessageRequest]{req})
		}
		return f.svc.PreviewHostMessage.Do(t.Context(), caller, &req)
	}
	admin, only := f.callers["global-admin"], f.roleCaller(t, "manager", authz.AlertsManage)
	for what, c := range map[string]struct {
		caller            *Caller
		project, id, text string
		title, said       string
	}{
		"example":           {only, "A", "", "", "web-01 is offline", "Disk /var is 96% full"},
		"example, own":      {only, "A", "", "{{.Hostname}}!", "web-01 is offline", "web-01!"},
		"a host":            {admin, "A", host, "{{.Host}} of {{.Project}}", name + " is offline", name + " of "},
		"the server's host": {admin, "", host, "{{.Host}}", name + " is offline", name},
	} {
		got, err := preview(c.caller, c.project, c.id, c.text)
		if err != nil || got.Title != c.title || !strings.Contains(got.Text+strings.Join(got.Bad, "\n"), c.said) || len(got.Buttons) == 0 || got.Default.Text == "" {
			t.Errorf("%s: %+v %v", what, got, err)
		}
	}
	if got, err := preview(only, "A", "", "a\n{{.Nope}}"); err != nil || got.Problem == nil || got.Problem.Line != 2 {
		t.Errorf("a wrong field: %+v %v", got, err)
	}
	if _, err := preview(only, "A", host, ""); KindOf(err) != apierror.CodeForbidden {
		t.Errorf("who may not read hosts: %v", err)
	}
	if _, err := preview(admin, "B", host, ""); KindOf(err) != apierror.CodeNotFound {
		t.Errorf("of another project: %v", err)
	}
}
