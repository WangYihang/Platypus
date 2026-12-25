package access

import (
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
)

// uses returns what is noted of a token.
func (s *accessServer) uses(t *testing.T, token string) (used []string, refused map[string]int64) {
	t.Helper()
	list, err := s.db.PermissionUses().List(t.Context(), tokenIDOf(t, token))
	must(t, err)
	refused = map[string]int64{}
	for _, u := range list {
		if !u.UsedAt.IsZero() {
			used = append(used, u.Permission)
		}
		if u.Refused > 0 {
			refused[u.Permission] = u.Refused
		}
	}
	return used, refused
}

// small are the scopes of a token that keeps only what it used. It must have
// one: this one is in no rule together with another.
func small(used []string) []string {
	if len(used) == 0 {
		return []string{"alerts:ack"}
	}
	return used
}

var canFlag = regexp.MustCompile(`"(can_(delete|edit|mark)|assignable)":(true|false)|(_unix|"since|"until)":\d+`)

// The page of a token advises to take off what it never used. So whatever a
// token does, it can do the same with only the permissions noted for it.
func TestWhatIsNotUsedIsNotNeeded(t *testing.T) {
	s := newAccessServer(t)
	all := s.permissions(t)
	rules := parseRules(t, routeRules)
	for _, name := range routeOrder(rules) {
		if need := rules[name]; need == needNothing || need == needAgentCert || need == needPerson || strings.HasSuffix(name, "/auth/logout") {
			continue
		}
		full := s.token(t, s.root.ID, all...)
		code, body := s.call(t, name, s.here.id, s.here.objects, full)
		used, refused := s.uses(t, full)
		if len(refused) > 0 {
			t.Errorf("%s: a token with everything lacked %v", name, refused)
		}
		_, again := s.call(t, name, s.here.id, s.here.objects, full)
		fewCode, few := s.call(t, name, s.here.id, s.here.objects, s.token(t, s.root.ID, small(used)...))
		if fewCode == http.StatusForbidden && code != http.StatusForbidden {
			t.Errorf("%s: only %v noted, but with these: %s", name, used, few)
		}
		// can_edit and its like only tell a page what to offer. These two are about the
		// token itself, the activities soon have these calls too, the disk of the server
		// has another free space each time, and some answers
		// differ each time. The second may change between two calls, too.
		if name == "GET /api/v1/account/access" || name == "GET /api/v1/account/pat" || name == "GET /api/v1/admin/storage" || strings.Contains(name, "/activities") {
			continue
		}
		body, again, few = canFlag.ReplaceAllString(body, ""), canFlag.ReplaceAllString(again, ""), canFlag.ReplaceAllString(few, "")
		if strings.HasPrefix(name, "GET ") && body == again && (few != body || fewCode != code) {
			t.Errorf("%s: only %v noted, but with these\n%s\nin place of\n%s", name, used, few, body)
		}
	}
}

// The same for the MCP tools.
func TestWhatNoToolUsedIsNotNeeded(t *testing.T) {
	s := newAccessServer(t)
	all := s.permissions(t)
	tools := s.tools(t)
	for _, name := range slices.Sorted(maps.Keys(tools)) {
		full := s.token(t, s.root.ID, all...)
		text := s.callTool(t, tools[name], s.here.id, s.here.host.ID, s.here.objects, full)
		used, _ := s.uses(t, full)
		few := s.callTool(t, tools[name], s.here.id, s.here.host.ID, s.here.objects, s.token(t, s.root.ID, small(used)...))
		if strings.HasPrefix(few, "forbidden") && !strings.HasPrefix(text, "forbidden") {
			t.Errorf("%s: only %v noted, but with these: %s", name, used, few)
		}
	}
}

// A call that a token may not make names what it lacks, once, and uses nothing.
func TestRefusedPermissionsAreNoted(t *testing.T) {
	s := newAccessServer(t)
	token := s.token(t, s.root.ID, "hosts:read")
	hosts := "/api/v1/projects/" + s.here.id + "/hosts"
	for range 3 {
		if w := s.do(http.MethodGet, "/api/v1/users", token, ""); w.Code != http.StatusForbidden {
			t.Fatalf("users: %d %s", w.Code, w.Body)
		}
	}
	if used, refused := s.uses(t, token); len(used) != 0 || len(refused) != 1 || refused["admin:users"] != 3 {
		t.Errorf("refused: used %v, refused %v", used, refused)
	}
	// Asking what one may do is no use, and another project is no permission.
	s.do(http.MethodGet, "/api/v1/account/access?project="+s.here.id, token, "")
	limited := s.tokenFor(t, s.root.ID, storage.TokenProjects{IDs: []string{s.there.id}}, "hosts:read")
	s.do(http.MethodGet, hosts, limited, "")
	for _, tok := range []string{token, limited} {
		if used, refused := s.uses(t, tok); len(used) != 0 || refused["hosts:read"] != 0 {
			t.Errorf("used %v, refused %v", used, refused)
		}
	}

	s.do(http.MethodGet, hosts, token, "")
	var out struct {
		Use struct {
			Since       time.Time `json:"since"`
			Permissions []struct {
				Permission string     `json:"permission"`
				UsedAt     *time.Time `json:"used_at"`
				RefusedAt  *time.Time `json:"refused_at"`
				Refused    int        `json:"refused"`
			} `json:"permissions"`
		} `json:"permission_use"`
	}
	s.get(t, "/api/v1/account/pat/"+tokenIDOf(t, token), s.sessionOf(t, s.root.ID), &out)
	p := out.Use.Permissions
	if len(p) != 2 || p[0].Permission != "admin:users" || p[0].UsedAt != nil || p[0].RefusedAt == nil || p[0].Refused != 3 ||
		p[1].Permission != "hosts:read" || p[1].UsedAt == nil || p[1].RefusedAt != nil || p[1].Refused != 0 {
		t.Errorf("%+v", p)
	}
	if since := time.Since(out.Use.Since); since < 0 || since > time.Hour {
		t.Errorf("since %s", out.Use.Since)
	}
}

// Rows of the whole server come into an export only with activity:read.
func TestGlobalRowsOfAnExportAreAUse(t *testing.T) {
	s := newAccessServer(t)
	token := s.token(t, s.root.ID, "activity:export", "activity:read")
	path := "/api/v1/projects/" + s.here.id + "/activities/export"
	for _, c := range []struct {
		query string
		want  bool
	}{{"", false}, {"?include_global=true", true}} {
		if w := s.do(http.MethodGet, path+c.query, token, ""); w.Code != http.StatusOK {
			t.Fatalf("%d %s", w.Code, w.Body)
		}
		if used, _ := s.uses(t, token); slices.Contains(used, "activity:read") != c.want {
			t.Errorf("%q: %v", c.query, used)
		}
	}
}

// A role can be asked for with any text as a permission. That is no permission
// the token lacks, and a text that PostgreSQL cannot store must not keep the
// notes of all tokens from being written.
func TestUnknownPermissionsAreNotNoted(t *testing.T) {
	s := newAccessServer(t)
	enforced := s.token(t, s.root.ID, "admin:roles")
	older := s.token(t, s.root.ID, "admin:roles")
	must(t, discard(s.db.ExecContext(t.Context(), `UPDATE auth_tokens SET scopes_enforced = 0 WHERE token_id = ?`, tokenIDOf(t, older))))
	for _, token := range []string{enforced, older} {
		for _, perm := range []string{"made:up", `a\u0000b`} {
			s.do(http.MethodPost, "/api/v1/admin/roles", token, `{"slug":"x","name":"x","is_global":true,"permissions":["`+perm+`"]}`)
		}
		if used, refused := s.uses(t, token); slices.ContainsFunc(used, func(p string) bool { return p != "admin:roles" }) || len(refused) != 0 {
			t.Errorf("used %q, refused %v", used, refused)
		}
	}
}

// A call that works was refused nothing, also when its answer has less in it or
// says what else one might do: its owner would give the token more for nothing.
func TestWhatWorksIsNoRefusal(t *testing.T) {
	s := newAccessServer(t)
	rules := parseRules(t, routeRules)
	for _, name := range routeOrder(rules) {
		if !strings.HasPrefix(name, "GET ") || !strings.Contains(rules[name], ":") {
			continue
		}
		token := s.token(t, s.root.ID, rules[name])
		code, _ := s.call(t, name, s.here.id, s.here.objects, token)
		if _, refused := s.uses(t, token); code < 400 && len(refused) > 0 {
			t.Errorf("%s with %s: %d, but refused %v", name, rules[name], code, refused)
		}
	}
	for perm, want := range map[string]int{"admin:roles": http.StatusOK, "hosts:read": http.StatusForbidden} {
		token := s.token(t, s.root.ID, perm)
		w := s.do(http.MethodPost, "/api/v1/access/check?kind=role", token, `{"version":1,"kind":"role","name":"x","permissions":["hosts:exec"]}`)
		_, refused := s.uses(t, token)
		if w.Code != want || refused["hosts:exec"] != 0 || (refused["admin:roles"] > 0) != (want == http.StatusForbidden) {
			t.Errorf("check with %s: %d %s, refused %v", perm, w.Code, w.Body, refused)
		}
	}
}

// A search of the hosts also looks at serial numbers if it may; that it may
// not is no refusal.
func TestSearchingHostsLacksNothing(t *testing.T) {
	s := newAccessServer(t)
	token := s.token(t, s.root.ID, "hosts:read")
	if w := s.do(http.MethodGet, "/api/v1/projects/"+s.here.id+"/hosts?q=x", token, ""); w.Code != http.StatusOK {
		t.Fatal(w.Code, w.Body)
	}
	if used, refused := s.uses(t, token); len(refused) != 0 || !slices.Equal(used, []string{"hosts:read"}) {
		t.Errorf("used %v, refused %v", used, refused)
	}
}
