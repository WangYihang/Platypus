package access

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/WangYihang/Platypus/internal/ipinfo/ipinfotest"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
)

type displayScene struct {
	*accessServer
	maker string
}

// newDisplayScene has text of its own in every column about the host of here.
func newDisplayScene(t *testing.T) *displayScene {
	t.Helper()
	ipinfotest.Install(t, map[string]string{"203.0.113.0/24": "中国|江苏省|苏州市|电信|CN"})
	s := &displayScene{accessServer: newAccessServer(t)}
	s.fillTables(t, s.here)
	now := time.Now().UTC()
	_, err := s.db.ExecContext(t.Context(), `UPDATE hosts SET approval_status = 'approved', egress_ip = '203.0.113.9', primary_ip = '10.9.8.7', last_seen_at = ? WHERE project_id = ?`, now, s.here.id)
	must(t, err)
	_, err = s.db.ExecContext(t.Context(), `DELETE FROM host_metrics_minutes WHERE host_id = ?`, s.here.host.ID)
	must(t, err)
	for _, ago := range []time.Duration{0, 5, 30} {
		u := storage.HostUsage{At: now.Add(-ago * time.Minute).Truncate(time.Minute), Disks: map[string]float64{"/srv/payroll": 93}}
		u.Values[storage.UsageCPU] = &storage.UsageValue{Avg: 85, Max: 90}
		must(t, s.db.HostUsage().Insert(t.Context(), storage.UsageMinutes, []storage.UsageRow{{HostID: s.here.host.ID, HostUsage: u}}))
	}
	s.maker = s.session(t, "maker", "viewer", s.here.id, "admin")
	return s
}

func (s *displayScene) make(t *testing.T, fields string) (id, secret string) {
	t.Helper()
	w := s.do(http.MethodPost, "/api/v1/projects/"+s.here.id+"/displays", s.maker, `{"name":"Hall"`+fields+`}`)
	var out struct{ ID, Secret string }
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	if w.Code != http.StatusCreated || out.Secret == "" {
		t.Fatalf("make: %d %s", w.Code, w.Body)
	}
	return out.ID, out.Secret
}

func (s *displayScene) read(secret string) *httptest.ResponseRecorder {
	return s.do(http.MethodGet, "/api/v1/display", secret, "")
}

// ended is "display_ended", or what the display got instead.
func (s *displayScene) ended(secret string) string {
	w := s.read(secret)
	var out struct{ Code string }
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	if w.Code == http.StatusForbidden {
		return out.Code
	}
	return fmt.Sprint(w.Code, " ", out.Code)
}

// The secret of a display opens its own route and nothing else: no other
// route, however it is sent, not the MCP server and not the live events.
func TestDisplaySecretOpensNothingElse(t *testing.T) {
	s := newDisplayScene(t)
	_, secret := s.make(t, `,"names":true`)
	if w := s.read(secret); w.Code != http.StatusOK {
		t.Fatalf("the display: %d %s", w.Code, w.Body)
	}
	needs, err := Routes()
	must(t, err)
	n := 0
	for name, op := range documentedRoutes(t) {
		if need, ok := needs[name]; !ok || need.Nobody {
			continue
		}
		n++
		if w := s.exampleAs(t, name, op, secret); w.Code != http.StatusUnauthorized {
			t.Errorf("%s: %d %s", name, w.Code, w.Body)
		}
	}
	if n < 300 {
		t.Errorf("only %d routes tried", n)
	}
	host := "/api/v1/projects/" + s.here.id + "/hosts"
	for _, c := range []struct{ method, path, body string }{
		{http.MethodGet, host + "?token=" + secret, ""},
		{http.MethodGet, host + "?access_token=" + secret, ""},
		{http.MethodGet, host + "?ticket=" + secret, ""},
		{http.MethodPost, "/api/v1/mcp", `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`},
		{http.MethodGet, "/api/v1/install/" + secret, ""},
		{http.MethodPost, "/api/v1/auth/link", `{"secret":"` + secret + `"}`},
		{http.MethodPost, "/api/v1/auth/cli-codes/exchange", `{"code":"` + secret + `"}`},
		{http.MethodPost, "/api/v1/auth/token", `{"secret":"` + secret + `"}`},
	} {
		for _, bearer := range []string{"", secret} {
			if w := s.do(c.method, c.path, bearer, c.body); w.Code < 400 {
				t.Errorf("%s %s: %d %s", c.method, strings.ReplaceAll(c.path, secret, "<secret>"), w.Code, w.Body)
			}
		}
	}
	srv := httptest.NewServer(s.engine)
	defer srv.Close()
	for _, query := range []string{"", "?ticket=" + secret, "?token=" + secret} {
		ws, _, err := websocket.Dial(t.Context(), "ws"+strings.TrimPrefix(srv.URL, "http")+"/notify"+query, //nolint:bodyclose // there is none
			&websocket.DialOptions{HTTPHeader: http.Header{"Authorization": {"Bearer " + secret}}})
		if err == nil {
			_ = ws.CloseNow()
			t.Errorf("/notify%s opened", strings.ReplaceAll(query, secret, "<secret>"))
		}
	}
	// And no other secret opens this one.
	for _, other := range []string{"", s.maker, s.token(t, "u-maker", "hosts:read", "projects:settings")} {
		if got := s.ended(other); got != "display_ended" {
			t.Errorf("another secret: %s", got)
		}
	}
}

// displayFields is every field that a display gets. A new one needs a look at
// docs/design/wall-display.md: visitors see it.
var displayFields = []string{
	"alerts", "alerts.by_severity", "alerts.by_severity.critical", "alerts.by_severity.high", "alerts.by_severity.info", "alerts.by_severity.low", "alerts.by_severity.medium",
	"alerts.open", "alerts.worst", "alerts.worst.host", "alerts.worst.kind", "alerts.worst.opened_at_ms", "alerts.worst.percent", "alerts.worst.place", "alerts.worst.severity", "alerts.worst.what",
	"at_ms", "elsewhere", "hosts", "names", "online", "places", "project", "usage", "version",
}

// A display gets nothing that says who works here, what the hosts are called or
// how to reach them.
func TestDisplaySaysNoNames(t *testing.T) {
	s := newDisplayScene(t)
	_, silent := s.make(t, "")
	_, named := s.make(t, `,"names":true`)
	text := s.read(named).Body.String()
	if strings.Count(text, `"host-here"`) < 3 {
		t.Errorf("with names: %s", text)
	}
	text = s.read(silent).Body.String()
	for _, want := range []string{`"names":false`, `"hosts":1`, "苏州市", `"over_80":1`, `"open":`} {
		if !strings.Contains(text, want) {
			t.Errorf("without names: no %s in %s", want, text)
		}
	}
	var d map[string]any
	must(t, json.Unmarshal([]byte(text), &d))
	if d["alerts"].(map[string]any)["open"].(float64) == 0 {
		t.Error("the scene has no alert")
	}
	// The project is named here; its name is that of the host too.
	delete(d, "project")
	rest, err := json.Marshal(d)
	must(t, err)
	rest = bytes.ReplaceAll(rest, []byte("elsewhere"), nil)
	for _, secret := range []string{"here", s.here.mark, s.here.host.ID, "203.0.113", "10.9.8.7", "agent-", "maker", "root", "payroll", "Hall", "there"} {
		if strings.Contains(string(rest), secret) {
			t.Errorf("%q in %s", secret, rest)
		}
	}
	d["project"] = "x"
	for _, name := range fieldsOf("", d) {
		top, _, _ := strings.Cut(name, ".")
		if !slices.Contains(displayFields, name) && top != "places" && top != "elsewhere" && top != "usage" {
			t.Errorf("new field %s", name)
		}
	}
}

func fieldsOf(at string, v any) []string {
	var out []string
	switch v := v.(type) {
	case map[string]any:
		for k, inner := range v {
			out = append(append(out, at+k), fieldsOf(at+k+".", inner)...)
		}
	case []any:
		for _, inner := range v {
			out = append(out, fieldsOf(at, inner)...)
		}
	}
	return out
}

func TestDisplayEnds(t *testing.T) {
	exec := func(s *displayScene, q string, args ...any) {
		_, err := s.db.ExecContext(t.Context(), q, args...)
		must(t, err)
	}
	old := time.Now().Add(-storage.DisplayUnused - time.Minute).UnixMilli()
	for name, end := range map[string]func(s *displayScene, id string){
		"it is withdrawn": func(s *displayScene, id string) {
			if w := s.do(http.MethodDelete, "/api/v1/projects/"+s.here.id+"/displays/"+id, s.maker, ""); w.Code != http.StatusNoContent {
				t.Errorf("withdraw: %d %s", w.Code, w.Body)
			}
		},
		"its project is deleted": func(s *displayScene, _ string) {
			_, err := s.db.Projects().Delete(t.Context(), s.here.id)
			must(t, err)
		},
		"its maker leaves the project": func(s *displayScene, _ string) { exec(s, `DELETE FROM project_members WHERE user_id = 'u-maker'`) },
		"its maker gets a lesser role": func(s *displayScene, _ string) {
			exec(s, `UPDATE project_members SET role = 'operator' WHERE user_id = 'u-maker'`)
		},
		"the access of its maker ends": func(s *displayScene, _ string) {
			exec(s, `UPDATE project_members SET ends_at = ? WHERE user_id = 'u-maker'`, time.Now().Add(-time.Second).UnixMilli())
		},
		"its maker sees some hosts only": func(s *displayScene, _ string) {
			exec(s, `UPDATE project_members SET host_tags = '["role=web"]' WHERE user_id = 'u-maker'`)
		},
		"its maker is deleted": func(s *displayScene, _ string) { must(t, s.db.Users().Delete(t.Context(), "u-maker")) },
		"its maker gets a new password": func(s *displayScene, _ string) {
			if w := s.do(http.MethodPatch, "/api/v1/users/u-maker", s.sessionOf(t, s.root.ID), `{"password":"a new long password"}`); w.Code >= 300 {
				t.Errorf("new password: %d %s", w.Code, w.Body)
			}
		},
		"nobody used it": func(s *displayScene, id string) {
			exec(s, `UPDATE displays SET created_at = ?, last_used_at = ? WHERE id = ?`, old, old, id)
		},
	} {
		t.Run(name, func(t *testing.T) {
			s := newDisplayScene(t)
			id, secret := s.make(t, "")
			if w := s.read(secret); w.Code != http.StatusOK {
				t.Fatalf("before: %d %s", w.Code, w.Body)
			}
			end(s, id)
			if got := s.ended(secret); got != "display_ended" {
				t.Errorf("then: %s", got)
			}
		})
	}
}

// One used lately stays, however old it is.
func TestDisplayInUseStays(t *testing.T) {
	s := newDisplayScene(t)
	id, secret := s.make(t, "")
	now := time.Now()
	_, err := s.db.ExecContext(t.Context(), `UPDATE displays SET created_at = ?, last_used_at = ?`, now.Add(-400*24*time.Hour).UnixMilli(), now.Add(-80*24*time.Hour).UnixMilli())
	must(t, err)
	if w := s.read(secret); w.Code != http.StatusOK {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	l, err := s.db.Displays().Get(t.Context(), id, now)
	must(t, err)
	if now.Sub(l.LastUsedAt).Abs() > time.Minute || l.LastUsedFrom == "" {
		t.Errorf("used %s from %q", l.LastUsedAt, l.LastUsedFrom)
	}
}

func TestDisplayFromItsAddressOnly(t *testing.T) {
	s := newDisplayScene(t)
	_, elsewhere := s.make(t, `,"addresses":["198.51.100.0/24"]`)
	_, here := s.make(t, `,"addresses":["198.51.100.0/24","192.0.2.0/24"]`)
	if a, b := s.ended(elsewhere), s.read(here).Code; a != "display_ended" || b != http.StatusOK {
		t.Errorf("%s, %d", a, b)
	}
}

func TestWhoMakesDisplays(t *testing.T) {
	s := newDisplayScene(t)
	path := "/api/v1/projects/" + s.here.id + "/displays"
	token := s.token(t, "u-maker", "projects:settings", "hosts:read")
	operator := s.session(t, "op", string(user.RoleViewer), s.here.id, "operator")
	for name, c := range map[string]struct {
		as, body string
		want     int
	}{
		"an access token": {token, `{"name":"Hall"}`, http.StatusForbidden},
		"an operator":     {operator, `{"name":"Hall"}`, http.StatusForbidden},
		"without a name":  {s.maker, `{"name":" "}`, http.StatusBadRequest},
		"a wrong address": {s.maker, `{"name":"Hall","addresses":["203.0.113.7/24"]}`, http.StatusBadRequest},
	} {
		if w := s.do(http.MethodPost, path, c.as, c.body); w.Code != c.want {
			t.Errorf("%s: %d %s", name, w.Code, w.Body)
		}
	}
	for range storage.MaxDisplays - 1 { // one is there
		s.make(t, "")
	}
	if w := s.do(http.MethodPost, path, s.maker, `{"name":"Hall"}`); w.Code != http.StatusConflict {
		t.Errorf("one too many: %d %s", w.Code, w.Body)
	}
	if w := s.do(http.MethodGet, path, token, ""); w.Code != http.StatusOK || strings.Contains(w.Body.String(), "secret") {
		t.Errorf("list: %d %s", w.Code, w.Body)
	}
}

// Each link has its own requests, and wrong ones take none of them.
func TestDisplayRequestsAreLimited(t *testing.T) {
	s := newDisplayScene(t)
	_, busy := s.make(t, "")
	_, other := s.make(t, "")
	refused := 0
	for range 40 {
		if w := s.read(busy); w.Code == http.StatusTooManyRequests && w.Header().Get("Retry-After") != "" {
			refused++
		}
	}
	guesses := 0
	for range 70 {
		if s.read("pdl_wrong").Code == http.StatusTooManyRequests {
			guesses++
		}
	}
	if w := s.read(other); refused < 5 || guesses < 5 || w.Code != http.StatusOK {
		t.Errorf("refused %d, guesses %d, other %d", refused, guesses, w.Code)
	}
}
