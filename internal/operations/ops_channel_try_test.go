package operations

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/alerts"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/notify"
	"github.com/WangYihang/Platypus/internal/storage"
)

// A test names whoever sent it, unless the name is an address, and only the
// rules that they may read.
func TestTestMessageNames(t *testing.T) {
	f, _ := alertFixture(t)
	ctx, admin := context.Background(), f.callers["admin"]
	var said string
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		said = string(b)
	}))
	defer srv.Close()
	allowed, err := notify.ParseAllowed([]string{"127.0.0.0/8"})
	if err != nil {
		t.Fatal(err)
	}
	f.svc.channels = alerts.NewChannels(f.db, notify.NewWebhookClient(allowed), "https://p.example", nil)
	fields := AlertChannelFields{Name: new("Chat"), Settings: map[string]string{"url": srv.URL}}
	ch, err := f.svc.CreateAlertChannel.Do(ctx, admin, &CreateAlertChannelRequest{Project: "A", Kind: "slack", AlertChannelFields: fields})
	if err != nil {
		t.Fatal(err)
	}
	rules, err := f.svc.ListAlertRules.Do(ctx, admin, &ListAlertRulesRequest{Project: "A"})
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rules.Rules {
		if r.Kind != storage.AlertLoginFailures && r.Kind != storage.AlertHostOffline {
			continue
		}
		if _, err := f.svc.UpdateAlertRule.Do(ctx, admin, &UpdateAlertRuleRequest{Project: "A", ID: r.ID, ChannelIDs: &[]string{ch.ID}}); err != nil {
			t.Fatal(err)
		}
	}
	of := func(caller *Caller, want, not string) {
		t.Helper()
		res, err := f.svc.TestAlertChannel.Do(ctx, caller, &AlertChannelRequest{Project: "A", ID: ch.ID})
		if err != nil || !res.OK || !strings.Contains(said, want) || not != "" && strings.Contains(said, not) {
			t.Errorf("%+v %v: %s", res, err, said)
		}
	}
	of(admin, "Sent by a-admin. This channel of the project", " more.")
	of(admin, "Many failed logins", "")
	token := *admin
	token.SetToken("tok-1", []string{string(authz.AlertsManage)}, storage.TokenProjects{All: true})
	of(&token, "Sent by a-admin. ", "Many failed logins")
	of(f.roleCaller(t, "few", authz.AlertsManage), "alerts of 2 rules.", "Many failed logins")
	of(f.roleCaller(t, "mail@example.com", authz.AlertsManage), "This channel of the project", "Sent by")

	server, err := f.svc.CreateServerChannel.Do(ctx, f.callers["global-admin"], &ServerWide[CreateAlertChannelRequest]{CreateAlertChannelRequest{Kind: "slack", AlertChannelFields: fields}})
	if err != nil {
		t.Fatal(err)
	}
	res, err := f.svc.TestServerChannel.Do(ctx, f.callers["global-admin"], &ServerWide[AlertChannelRequest]{AlertChannelRequest{ID: server.ID}})
	if err != nil || !res.OK || !strings.Contains(said, "This channel receives: accounts and rights, disk of the server almost full.") || !strings.Contains(said, "/admin/channels") {
		t.Errorf("%+v %v: %s", res, err, said)
	}
}
