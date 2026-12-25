package access

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/utils/config"
)

// A database that comes from v2.0.0-rc.1 can have tokens whose scopes counted
// only over MCP, and some without any. After the upgrade each does what its
// scopes say and nothing else, on every route and over MCP.
func TestOldTokensDoWhatTheySay(t *testing.T) {
	s := newAccessServer(t)
	change := func(token, set string) string {
		must(t, discard(s.db.ExecContext(t.Context(), `UPDATE auth_tokens SET `+set+` WHERE token_id = ?`, tokenIDOf(t, token))))
		return token
	}
	now := s.token(t, s.root.ID, "hosts:read", "projects:read")
	old := change(s.token(t, s.root.ID, "hosts:read", "projects:read"), "scopes_enforced = 0")
	none := change(s.token(t, s.root.ID, "hosts:read"), "scopes_enforced = 0, scopes = ''")
	s.run(t, s.dir, &config.Options{}) // the new server starts on that database

	rules := parseRules(t, routeRules)
	for _, name := range routeOrder(rules) {
		if !strings.Contains(rules[name], ":") {
			continue
		}
		want, _ := s.call(t, name, s.here.id, s.here.objects, now)
		if code, body := s.call(t, name, s.here.id, s.here.objects, old); (code == http.StatusForbidden) != (want == http.StatusForbidden) {
			t.Errorf("%s with the old token: %d %s, want as with a new one: %d", name, code, body, want)
		}
		if code, body := s.call(t, name, s.here.id, s.here.objects, none); code != http.StatusForbidden {
			t.Errorf("%s with a token without scopes: %d %s", name, code, body)
		}
	}

	tools := func(token string) string {
		var list json.RawMessage
		s.rpc(t, token, "tools/list", map[string]any{}, &list)
		return string(list)
	}
	if got, want := tools(old), tools(now); got != want {
		t.Errorf("the tools of the old token: %s, want %s", got, want)
	}

	// Its owner sees it, renews it and gives it other permissions.
	owner, path := s.sessionOf(t, s.root.ID), "/api/v1/account/pat/"+tokenIDOf(t, none)
	if w := s.do(http.MethodGet, "/api/v1/account/pat", owner, ""); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"scopes":[]`) {
		t.Errorf("the list: %d %s", w.Code, w.Body)
	}
	newEnd := `{"expires_in_days":30,"old_secret_seconds":3600}`
	if w := s.do(http.MethodPost, path+"/secret", owner, newEnd); w.Code != http.StatusConflict {
		t.Errorf("a new end without permissions: %d %s", w.Code, w.Body)
	}
	if w := s.do(http.MethodPost, path+"/secret", owner, `{"old_secret_seconds":3600}`); w.Code != http.StatusOK {
		t.Errorf("a new secret without permissions: %d %s", w.Code, w.Body)
	}
	// Renewed, a token is no old one for a server of v2.3.0 either.
	if w := s.do(http.MethodPost, "/api/v1/account/pat/"+tokenIDOf(t, old)+"/secret", owner, newEnd); w.Code != http.StatusOK {
		t.Errorf("a new end: %d %s", w.Code, w.Body)
	}
	var enforced int
	must(t, s.db.QueryRowContext(t.Context(), `SELECT scopes_enforced FROM auth_tokens WHERE token_id = ?`, tokenIDOf(t, old)).Scan(&enforced))
	if enforced != 1 {
		t.Errorf("scopes_enforced = %d after a new secret", enforced)
	}
	if w := s.do(http.MethodPut, path, owner, tokenText(`"all"`, `["hosts:read"]`)); w.Code != http.StatusOK {
		t.Errorf("other permissions: %d %s", w.Code, w.Body)
	}
	hosts := "/api/v1/projects/" + s.here.id + "/hosts"
	if w := s.do(http.MethodGet, hosts, none, ""); w.Code != http.StatusOK {
		t.Errorf("the token after that: %d %s", w.Code, w.Body)
	}
}
