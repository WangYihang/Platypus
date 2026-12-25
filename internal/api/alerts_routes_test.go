package api

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/alerts"
	"github.com/WangYihang/Platypus/internal/notify"
	"github.com/WangYihang/Platypus/internal/storage"
)

func TestAlertRoutes(t *testing.T) {
	e := setupHostAuthzEnv(t)
	db := e.fixture.DB
	r := gin.New()
	changed := 0
	RegisterV1AlertRoutes(r, e.fixture.RBAC, func(string) { changed++ },
		alerts.NewChannels(db, notify.NewWebhookClient(notify.Allowed{}), "https://p.example", nil))
	e.srv = httptest.NewServer(r)
	t.Cleanup(e.srv.Close)
	base := "/api/v1/projects/" + e.fixture.ProjectID

	// Reading the rules creates the built-in ones.
	status, body := e.call(t, "admin", "GET", base+"/alert_rules", "")
	var rules struct {
		Rules    []struct{ ID, Kind string } `json:"rules"`
		Interval int                         `json:"collection_interval_sec"`
	}
	if err := json.Unmarshal([]byte(body), &rules); err != nil || status != 200 || len(rules.Rules) != 17 || rules.Interval != 3600 {
		t.Fatalf("rules: %d %s", status, body)
	}
	enabled, err := db.Alerts().EnabledRules(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	var raise storage.AlertChanges
	for _, rule := range enabled {
		if rule.ProjectID == e.fixture.ProjectID && rule.Kind != storage.AlertSSHKeyAdded {
			raise.Raise = append(raise.Raise, storage.AlertRaise{Rule: rule, HostID: e.hostID, Hostname: "web", Subject: "s", Severity: rule.Severity, Title: rule.Kind})
		}
	}
	if err := db.Alerts().Apply(t.Context(), raise, time.Now()); err != nil {
		t.Fatal(err)
	}
	id := func(kind string) string {
		found, _, err := db.Alerts().List(t.Context(), storage.AllHosts(), storage.AlertFilter{ProjectID: e.fixture.ProjectID, Kinds: []string{kind}})
		if err != nil || len(found) != 1 {
			t.Fatalf("%s: %d alerts, %v", kind, len(found), err)
		}
		return found[0].ID
	}
	finding, login := id(storage.AlertFindingNew), id(storage.AlertLoginAfterFailures)

	rule := base + "/alert_rules/" + rules.Rules[0].ID
	ack := func(ids ...string) string { return `{"ids":["` + strings.Join(ids, `","`) + `"]}` }
	var cases []routeCase
	for _, p := range []string{"/alerts", "/alerts/summary", "/alerts/" + finding, "/alert_rules"} {
		cases = append(cases,
			routeCase{role: "viewer", method: "GET", path: base + p, status: 200},
			routeCase{role: "non-member", method: "GET", path: base + p, allowed: false, status: 403},
			routeCase{method: "GET", path: base + p, status: 401},
		)
	}
	e.check(t, append(cases,
		routeCase{role: "viewer", method: "GET", path: base + "/alerts/" + login, status: 404},
		routeCase{role: "operator", method: "GET", path: base + "/alerts/" + login, status: 200},
		routeCase{role: "viewer", method: "GET", path: base + "/alerts/summary", status: 200, want: `{"open":9,"by_severity":{"high":6,"medium":3},"failing_channels":0}`},
		routeCase{role: "operator", method: "GET", path: base + "/alerts?state=closed", status: 400},
		routeCase{role: "operator", method: "GET", path: base + "/alerts?seen_from_ms=x", status: 400},
		routeCase{role: "operator", method: "GET", path: base + "/alerts?limit=x", status: 400},
		routeCase{role: "operator", method: "GET", path: base + "/alerts?seen_before_ms=1", status: 200, want: `{"alerts":[]}`},
		routeCase{role: "viewer", method: "POST", path: base + "/alerts/take", body: ack(finding), status: 403},
		routeCase{role: "operator", method: "POST", path: base + "/alerts/take", body: `[]`, status: 400},
		routeCase{role: "operator", method: "POST", path: base + "/alerts/take", body: ack(finding), status: 200, want: `{"taken":1,"others":[]}`},
		routeCase{role: "operator", method: "POST", path: base + "/alerts/release", body: ack(finding), status: 200, want: `{"released":1}`},
		routeCase{role: "viewer", method: "POST", path: base + "/alerts/" + finding + "/comments", body: `{"body":"x"}`, status: 403},
		routeCase{role: "operator", method: "POST", path: base + "/alerts/" + finding + "/comments", body: `{"body":"x"}`, status: 201},
		routeCase{role: "operator", method: "DELETE", path: base + "/alerts/" + finding + "/comments/x", status: 404},
		routeCase{role: "viewer", method: "POST", path: base + "/alerts/acknowledge", body: ack(finding), status: 403},
		routeCase{role: "operator", method: "POST", path: base + "/alerts/acknowledge", body: `[]`, status: 400},
		routeCase{role: "operator", method: "POST", path: base + "/alerts/acknowledge", body: ack(finding, "x"), status: 404},
		routeCase{role: "operator", method: "POST", path: base + "/alerts/acknowledge", body: ack(finding, login), status: 200, want: `{"acknowledged":2}`},
		routeCase{role: "operator", method: "PATCH", path: rule, body: `{"enabled":false}`, status: 403},
		routeCase{role: "admin", method: "PATCH", path: rule, body: `{}`, status: 400},
		routeCase{role: "admin", method: "PATCH", path: rule, body: `{"enabled":false}`, status: 200},
		routeCase{role: "admin", method: "PATCH", path: rule, body: `{"params":{"failures":3}}`, status: 400},
		routeCase{role: "operator", method: "POST", path: base + "/alert_rules", body: `{"kind":"host_offline"}`, status: 403},
		routeCase{role: "admin", method: "POST", path: base + "/alert_rules", body: `{"kind":"host_offline","name":"Prod","scope":{"tag":"env=prod"}}`, status: 201},
		routeCase{role: "operator", method: "POST", path: base + "/alert_rules/preview", body: `{"kind":"host_offline"}`, status: 403},
		routeCase{role: "admin", method: "POST", path: base + "/alert_rules/preview", body: `{"kind":"host_offline","params":{"offline_min":1}}`, status: 400},
		routeCase{role: "admin", method: "POST", path: base + "/alert_rules/preview", body: `{"kind":"ssh_key_added"}`, status: 200},
		routeCase{role: "operator", method: "DELETE", path: rule, status: 403},
		routeCase{role: "admin", method: "DELETE", path: rule, status: 409},
		routeCase{role: "operator", method: "GET", path: base + "/alert_channels", status: 403},
		routeCase{role: "admin", method: "GET", path: base + "/alert_channels", status: 200, want: `{"channels":[],"server_bot":false,"unavailable":{"email":"this server has no mail server set; its operator sets one with --smtp-address"}}`},
		routeCase{role: "operator", method: "POST", path: base + "/alert_channels", body: `{}`, status: 403},
		routeCase{role: "admin", method: "POST", path: base + "/alert_channels", body: `{"kind":"slack","name":"x","settings":{"url":"https://169.254.169.254/"}}`, status: 400},
		routeCase{role: "admin", method: "POST", path: base + "/alert_channels", body: `{"kind":"slack","name":"x","settings":{"url":"https://8.8.8.8/secret"}}`, status: 201},
		routeCase{role: "admin", method: "PATCH", path: base + "/alert_channels/x", body: `{"enabled":false}`, status: 404},
		routeCase{role: "admin", method: "POST", path: base + "/alert_channels/x/test", status: 404},
		routeCase{role: "operator", method: "GET", path: base + "/alert_channels/x/deliveries", status: 403},
		routeCase{role: "admin", method: "GET", path: base + "/alert_channels/x/deliveries", status: 404},
		routeCase{role: "admin", method: "DELETE", path: base + "/alert_channels/x", status: 404},
		routeCase{role: "admin", method: "POST", path: base + "/alert_deliveries/x/retry", status: 404},
		routeCase{role: "admin", method: "PATCH", path: base + "/alert_rules/x", body: `{"enabled":false}`, status: 404},
	))
	if changed != 7 {
		t.Fatalf("%d changes announced, want one for taking, giving back, the comment, the acknowledgement, the rule turned off, the new one and the channel", changed)
	}
}
