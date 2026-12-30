package access

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/optoken"
	"github.com/WangYihang/Platypus/internal/user"
)

// lastingWrites give access or go on after the request. All of them ask in
// their transaction whether the session still lives (operations.checkWrites).
var lastingWrites = [][2]string{
	{"POST /api/v1/account/pat", `{"name":"NEW","scopes":["hosts:read"]}`},
	{"PUT /api/v1/account/pat/TOKEN", tokenText(`"all"`, `["hosts:read"]`)},
	{"POST /api/v1/account/pat/TOKEN/secret", "{}"},
	{"POST /api/v1/users", `{"username":"by-NEW","password":"long enough now","role":"viewer"}`},
	{"PATCH /api/v1/users/u-NEW-member", `{"password":"long enough now"}`},
	{"PATCH /api/v1/users/u-NEW-member", `{"role":"operator"}`},
	{"POST /api/v1/account-links", `{"recipient":"NEW","role":"viewer"}`},
	{"POST /api/v1/users/u-NEW-member/password-link", ""},
	{"POST /api/v1/admin/roles", `{"slug":"NEW","name":"NEW","is_project":true,"permissions":["hosts:read"]}`},
	{"PATCH /api/v1/admin/roles/spare", `{"permissions":["hosts:read"]}`},
	{"PUT /api/v1/admin/settings/tunnels.enabled", `{"value":true}`},
	{"DELETE /api/v1/admin/settings/tunnels.enabled", ""},
	{"POST /api/v1/projects", `{"name":"NEW","slug":"NEW"}`},
	{"POST /api/v1/projects/p-here/members", `{"user_id":"u-NEW-member","role":"viewer"}`},
	{"POST /api/v1/projects/p-there/members", `{"username":"NEW-member","role":"viewer"}`},
	{"POST /api/v1/projects/p-here/secrets", `{"name":"NEW","value":"v"}`},
	{"POST /api/v1/projects/p-here/pat-tokens", `{"ttl_seconds":600}`},
	{"POST /api/v1/projects/p-here/join-keys", `{"server_endpoint":"localhost:443","include_server":true}`},
	{"PUT /api/v1/projects/p-here/join_policy", `{"enabled":true}`},
	{"POST /api/v1/projects/p-here/install-artifacts", `{"server_endpoint":"localhost:443"}`},
	{"PUT /api/v1/projects/p-here/tunnel_policy", `{"enabled":true,"targets":[]}`},
	{"PUT /api/v1/projects/p-here/desktop_policy", `{"enabled":true,"clipboard":true,"ports":["vnc:5901"]}`},
	{"PUT /api/v1/projects/p-here/ssh_policy", `{"enabled":true}`},
	{"POST /api/v1/projects/p-here/alert_channels", `{"kind":"json","name":"NEW","settings":{"url":"https://hook.example/x"}}`},
	{"PATCH /api/v1/projects/p-here/alert_channels/CHANNEL", `{"name":"NEW 2"}`},
	{"POST /api/v1/projects/p-here/alert_rules", `{"kind":"host_offline","name":"NEW"}`},
	{"PATCH /api/v1/projects/p-here/alert_rules/RULE", `{"name":"NEW 2"}`},
	{"POST /api/v1/projects/p-here/inspections", `{"name":"NEW","checks":[{"check":"sudo","max_age_hours":48,"severity":"medium"}]}`},
	{"PATCH /api/v1/projects/p-here/inspections/INSPECTION", `{"name":"NEW 2"}`},
	{"POST /api/v1/projects/p-here/scripts", `{"name":"NEW","text":"true","interpreter":"sh","new_hosts":true}`},
	{"PATCH /api/v1/projects/p-here/scripts/SCRIPT", `{"revision":1,"name":"NEW 2"}`},
	{"POST /api/v1/projects/p-here/hosts/HOST/approve", "{}"},
	{"DELETE /api/v1/projects/p-here/hosts/HOST", ""},
	{"POST /api/v1/projects/p-there/hosts/ARCHIVED/restore", "{}"},
	{"POST /api/v1/projects/p-here/agents/bulk/exec", `{"command":"true","agent_ids":["agent-here"]}`},
	{"POST /api/v1/projects/p-here/resumable-job-schedules", `{"agent_id":"agent-here","plugin_id":"org.example.plugin","method":"scan","every":"daily"}`},
	{"PATCH /api/v1/auth/password", `{"old_password":"` + accountPassword + `","new_password":"long enough now"}`},
}

// A server knows a session for some seconds after another process ended it, as
// "platypus-server user set-password" does. It reads with it, but nothing that
// lasts is written.
func TestNothingLastingFromAnEndedSession(t *testing.T) {
	knowServerKey(t)
	s := newAccessServer(t)
	s.role(t, "spare", "projects:read")
	var rule string
	must(t, s.db.QueryRowContext(t.Context(), `SELECT id FROM alert_rules WHERE project_id = ? AND name = 'own rule'`, s.here.id).Scan(&rule))
	must(t, s.db.Hosts().Archive(t.Context(), s.there.host.ID, "", "", time.Now()))
	try := func(name, session, pat string, write [2]string) (int, string) {
		o := s.here.objects
		method, path, _ := strings.Cut(write[0], " ")
		fill := strings.NewReplacer("NEW", name, "HOST", o["hosts/:hid"], "ARCHIVED", s.there.host.ID, "TOKEN", pat, "CHANNEL", o["alert_channels/:id"], "RULE", rule,
			"INSPECTION", o["inspections/:id"], "SCRIPT", o["scripts/:id"])
		w := s.do(method, fill.Replace(path), session, fill.Replace(write[1]))
		return w.Code, w.Body.String()
	}
	admin := func(name string) (session, pat string) {
		s.session(t, name+"-member", "viewer", "", "")
		session = s.session(t, name, string(user.RoleAdmin), "", "")
		pat, _, err := optoken.Parse(s.token(t, "u-"+name, "hosts:read"), optoken.PATPrefix)
		must(t, err)
		return session, pat
	}

	// The late ones first: a change of the live ones would be in their way.
	late, pat := admin("late")
	read := func() int { return s.do(http.MethodGet, "/api/v1/projects", late, "").Code }
	if code := read(); code != http.StatusOK {
		t.Fatal(code)
	}
	_, err := s.db.AuthTokens().RevokeAllSessionsForUser(t.Context(), "u-late", "", "password set on the server", time.Now())
	must(t, err)
	for _, write := range lastingWrites {
		if code, answer := try("late", late, pat, write); code != http.StatusUnauthorized || !strings.Contains(answer, "signed out") {
			t.Errorf("%s after the session ended: %d %s", write[0], code, answer)
		}
	}
	var made struct{ Secret string }
	must(t, json.Unmarshal(s.do(http.MethodPost, "/api/v1/account/second-factor/new", late, "").Body.Bytes(), &made))
	factor := `{"secret":"` + made.Secret + `","code":"` + codeOf(t, made.Secret, 0) + `","account_password":"` + accountPassword + `"}`
	if w := s.do(http.MethodPut, "/api/v1/account/second-factor", late, factor); w.Code != http.StatusUnauthorized {
		t.Errorf("a second factor after the session ended: %d %s", w.Code, w.Body)
	}
	if code := read(); code != http.StatusOK {
		t.Errorf("the server had forgotten the session, so this tested nothing: %d", code)
	}

	live, pat := admin("live")
	for _, write := range lastingWrites {
		if code, answer := try("live", live, pat, write); code >= 300 {
			t.Errorf("%s: %d %s", write[0], code, answer)
		}
	}
}
