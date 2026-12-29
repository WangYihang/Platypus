package access

import (
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/storage"
)

func TestEveryRouteHasARule(t *testing.T) {
	s := newAccessServer(t)
	rules := parseRules(t, routeRules)
	for _, r := range s.engine.Routes() {
		name := r.Method + " " + r.Path
		if rules[name] == "" {
			t.Errorf("%s has no rule: say in routeRules what a caller needs", name)
		}
		delete(rules, name)
	}
	for name := range rules {
		t.Errorf("%s has a rule and is no route", name)
	}
}

// routeOrder sorts the routes so that what a call destroys is not needed
// by a later one.
func routeOrder(rules map[string]string) []string {
	rank := func(name string) int {
		switch {
		case strings.HasSuffix(name, "/auth/logout"):
			return 4
		case name == "DELETE /api/v1/projects/:pid":
			return 3
		case strings.HasPrefix(name, "DELETE "), strings.HasSuffix(name, "/reject"):
			return 2
		case strings.HasPrefix(name, "GET "):
			return 0
		}
		return 1
	}
	return slices.SortedFunc(maps.Keys(rules), func(a, b string) int {
		if d := rank(a) - rank(b); d != 0 {
			return d
		}
		return strings.Compare(a, b)
	})
}

// others are the parts of a route that name something outside a project.
// "ghost" does not exist.
var others = map[string]string{
	"users/:id": "ghost", "shared/:id": "ghost", "account-links/:id": "ghost", "roles/:slug": "ghost", "settings/:key": "ghost", "publishers/:key_id": "ghost", "pat/:tid": "ghost",
	"sessions/:sid": "ghost", "plugins/:id": "ghost", "passkeys/:id": "ghost", "versions/:version": "1.0.0", "new-version/:version": "v9.0.0", "install/:token": "ghost", "artifacts/:os": "linux", ":os/:arch": "amd64",
	":arch/*ref": "v1.0.0", "download/:key": "ghost", "manifest/:channel": "stable", "swagger/*any": "ghost", "assets/*filepath": "ghost",
}

// pathOf fills in the parameters of a route, those of a project with the
// objects of objects. A parameter that neither knows fails the test: give
// addObjects one of the new kind.
func pathOf(t *testing.T, route, project string, objects map[string]string) string {
	t.Helper()
	parts := strings.Split(route, "/")
	out := slices.Clone(parts)
	for i, p := range parts {
		if !strings.HasPrefix(p, ":") && !strings.HasPrefix(p, "*") {
			continue
		}
		key := parts[i-1] + "/" + p
		if p == ":pid" {
			out[i] = project
		} else if v := objects[key]; v != "" {
			out[i] = v
		} else if v := others[key]; v != "" {
			out[i] = v
		} else {
			t.Fatalf("%s: no object for %s", route, key)
		}
	}
	return strings.Join(out, "/")
}

func (s *accessServer) call(t *testing.T, name, project string, objects map[string]string, token string) (int, string) {
	t.Helper()
	w := s.answer(t, name, project, objects, token)
	return w.Code, w.Body.String()
}

func (s *accessServer) answer(t *testing.T, name, project string, objects map[string]string, token string) *httptest.ResponseRecorder {
	t.Helper()
	method, route, _ := strings.Cut(name, " ")
	body := routeBodies[name]
	if body == "" && method != http.MethodGet && method != http.MethodDelete {
		body = "{}"
	}
	return s.do(method, pathOf(t, route, project, objects), token, body)
}

// caller is somebody who calls every route.
type caller struct {
	name  string
	token string
	may   func(need string) bool
}

// builtinCallers are a user of each built-in role in project here.
func (s *accessServer) builtinCallers(t *testing.T) []caller {
	t.Helper()
	var out []caller
	for role, held := range documentedRoles(t) {
		out = append(out, caller{name: role, token: s.session(t, "is-"+role, "viewer", s.here.id, role), may: func(need string) bool {
			return !slices.ContainsFunc(strings.Fields(strings.TrimPrefix(need, needPerson+" ")), func(p string) bool {
				return p == "everywhere" || serverPermissions[p] || !slices.Contains(held, p)
			})
		}})
	}
	return out
}

// serverPermissions are held by the role a user has on the server, not in
// a project.
var serverPermissions = map[string]bool{
	"projects:create": true, "projects:delete": true, "admin:users": true, "admin:roles": true, "admin:settings": true,
}

func always(string) bool { return true }
func never(string) bool  { return false }

// Every route, called by: nobody; each built-in role; an admin of another
// project; for the permission it needs, a user and a token that have only
// it, and a user and a token that have all but it.
func TestRoutesNeedTheirPermission(t *testing.T) {
	s := newAccessServer(t)
	rules := parseRules(t, routeRules)
	callersFor := s.callers(t)
	// That of somebody else would need alerts:manage.
	s.here.objects["comments/:cid"] = "gone"
	for _, name := range routeOrder(rules) {
		need := rules[name]
		if code, body := s.call(t, name, s.here.id, s.here.objects, ""); (code == http.StatusUnauthorized) == (need == needNothing) {
			t.Errorf("%s without a token: %d %s", name, code, body)
		}
		if need == needNothing || need == needAgentCert {
			continue
		}
		for _, c := range callersFor(need) {
			token := c.token
			if strings.HasSuffix(name, "/auth/logout") && c.may(need) {
				token = s.sessionOf(t, s.root.ID)
			}
			code, body := s.call(t, name, s.here.id, s.here.objects, token)
			switch refused := code == http.StatusForbidden || code == http.StatusUnauthorized; {
			case code == http.StatusInternalServerError:
				t.Errorf("%s as %s: %d %s", name, c.name, code, body)
			case !c.may(need) && code != http.StatusForbidden:
				t.Errorf("%s as %s: %d, want 403: it needs %s\n%s", name, c.name, code, need, body)
			case c.may(need) && refused:
				t.Errorf("%s as %s: refused, though it needs only %s: %d %s", name, c.name, need, code, body)
			}
		}
	}
}

// callers returns who calls what has a need, those to refuse first: an
// allowed call may delete the object.
func (s *accessServer) callers(t *testing.T) func(need string) []caller {
	t.Helper()
	all := s.permissions(t)
	everybody := append(s.builtinCallers(t),
		caller{"admin of another project", s.session(t, "neighbour", "viewer", s.there.id, "admin"), never},
		caller{"server admin", s.sessionOf(t, s.root.ID), always},
	)
	only := func(p *accessProject) string {
		return s.tokenFor(t, s.root.ID, storage.TokenProjects{IDs: []string{p.id}}, all...)
	}
	// Tokens of the server admin with every permission.
	limited := []caller{
		{"token for another project", only(s.there), never},
		{"token for this project", only(s.here), func(need string) bool {
			return !strings.HasPrefix(need, needPerson) &&
				!slices.ContainsFunc(strings.Fields(need), func(p string) bool { return p == "everywhere" || serverPermissions[p] })
		}},
	}
	exact := map[string][]caller{}
	return func(need string) []caller {
		out := slices.Clone(everybody)
		switch need {
		case needSignedIn:
			for i := range out {
				out[i].may = always
			}
			return append(out, caller{"token with one scope", s.token(t, s.root.ID, "hosts:read"), always})
		case needPerson:
			for i := range out {
				out[i].may = always
			}
			return append([]caller{{"token", s.token(t, s.root.ID, all...), never}}, out...)
		case needFullAdmin:
			for i := range out {
				out[i].may = never
			}
			out[len(out)-1].may = always
			return append([]caller{{"token", s.token(t, s.root.ID, all...), never}}, out...)
		}
		if exact[need] == nil {
			exact[need] = s.exactCallers(t, need, all)
		}
		out = append(append(out, limited...), exact[need]...)
		slices.SortStableFunc(out, func(a, b caller) int {
			switch {
			case a.may(need) == b.may(need):
				return 0
			case b.may(need):
				return -1
			}
			return 1
		})
		return out
	}
}

// exactCallers are a user and a token that have what need names and
// nothing else, and for each permission in it those that lack only that.
func (s *accessServer) exactCallers(t *testing.T, need string, all []string) []caller {
	t.Helper()
	list, everywhere := strings.CutPrefix(need, "everywhere ")
	list, person := strings.CutPrefix(list, needPerson+" ")
	perms := strings.Fields(list)
	slug := strings.NewReplacer(":", "-", " ", "-").Replace(need)
	add := func(name, slug string, perms []string, may func(string) bool) []caller {
		s.role(t, slug, perms...)
		user := caller{name, s.session(t, slug, slug, s.here.id, slug), may}
		if everywhere {
			user.may = never // a role of one's own is not the admin role
		}
		token := caller{"token with " + name, s.token(t, s.root.ID, perms...), may}
		if person {
			token.may = never
		}
		return []caller{user, token}
	}
	out := add("only "+list, "only-"+slug, perms, always)
	for i, p := range perms {
		rest := slices.DeleteFunc(slices.Clone(all), func(q string) bool { return q == p })
		out = append(out, add("all but "+p, fmt.Sprintf("not-%d-%s", i, slug), rest, never)...)
	}
	return out
}

func (s *accessServer) permissions(t *testing.T) []string {
	t.Helper()
	var out struct {
		Permissions []struct{ Slug string }
	}
	s.get(t, "/api/v1/admin/permissions", s.sessionOf(t, s.root.ID), &out)
	var all []string
	for _, p := range out.Permissions {
		all = append(all, p.Slug)
	}
	slices.Sort(all)
	return all
}

var permissionRow = regexp.MustCompile("^\\| `([a-z]+:[a-z-]+)` \\|.*\\| (✓?) *\\| (✓?) *\\| (✓?) *\\|$")

// documentedRoles reads who holds what from the table in
// docs/permissions.md.
func documentedRoles(t *testing.T) map[string][]string {
	t.Helper()
	doc, err := os.ReadFile("../../../docs/permissions.md")
	must(t, err)
	out := map[string][]string{}
	for line := range strings.SplitSeq(string(doc), "\n") {
		m := permissionRow.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		for i, role := range []string{"viewer", "operator", "admin"} {
			if m[i+2] != "" {
				out[role] = append(out[role], m[1])
			}
		}
	}
	if len(out) != 3 {
		t.Fatalf("no table in docs/permissions.md: %v", out)
	}
	return out
}

// The built-in roles hold what docs/permissions.md says, and every
// permission is there.
func TestBuiltinRolesMatchTheDocs(t *testing.T) {
	s := newAccessServer(t)
	unused := []string{"enrollment:issue", "enrollment:revoke"} // no operation checks them; the text says so
	for role, want := range documentedRoles(t) {
		r, err := s.db.Roles().Get(t.Context(), role)
		must(t, err)
		got := slices.DeleteFunc(slices.Clone(r.Permissions), func(p string) bool { return slices.Contains(unused, p) })
		slices.Sort(got)
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Errorf("%s holds %v\nthe docs say %v", role, got, want)
		}
	}
	admin := documentedRoles(t)["admin"]
	for _, p := range s.permissions(t) {
		if !slices.Contains(admin, p) && !slices.Contains(unused, p) {
			t.Errorf("%s is not in the table of docs/permissions.md", p)
		}
	}
}

// An admin of a project who names an object of another project in the
// address of their own gets the answer for one that does not exist, and
// changes nothing.
func TestObjectsOfAnotherProjectAreNotThere(t *testing.T) {
	s := newAccessServer(t)
	admin := s.session(t, "neighbour", "viewer", s.here.id, "admin")
	before := s.state(t, s.there)
	for name, answer := range before {
		if strings.HasPrefix(answer, "404 ") && strings.Contains(answer, "not found") {
			t.Fatalf("addObjects left out the object of %s: %s", name, answer)
		}
	}
	n := 0
	for _, name := range routeOrder(parseRules(t, routeRules)) {
		_, route, _ := strings.Cut(name, " ")
		rest, ok := strings.CutPrefix(route, "/api/v1/projects/:pid/")
		if !ok || !strings.Contains(rest, ":") {
			continue
		}
		n++
		ghosts := map[string]string{}
		for k, v := range s.there.objects {
			ghosts[k] = ghostOf(k, v)
		}
		code, body := s.call(t, name, s.here.id, s.there.objects, admin)
		ghostCode, ghostBody := s.call(t, name, s.here.id, ghosts, admin)
		if neutral := withoutIDs(body, s.there.objects); code != ghostCode || neutral != withoutIDs(ghostBody, ghosts) {
			t.Errorf("%s: %d %s\nfor what does not exist: %d %s", name, code, body, ghostCode, ghostBody)
		}
	}
	if n < 80 {
		t.Fatalf("only %d routes name an object", n)
	}
	for name, now := range s.state(t, s.there) {
		if now != before[name] {
			t.Errorf("the other project changed: %s\n%s\nwas\n%s", name, now, before[name])
		}
	}
}

func ghostOf(key, id string) string {
	switch key {
	case "certs/:serial":
		return "999999"
	case "containers/:cid":
		return strings.Repeat("0", 64)
	case "network-machines/:mac":
		return "00:00:5e:00:53:ff"
	case "hosts/:seq", "plugins/:plugin_id":
		return id
	}
	return "ghost"
}

func withoutIDs(body string, ids map[string]string) string {
	for _, k := range slices.Sorted(maps.Keys(ids)) {
		if len(ids[k]) > 3 {
			body = strings.ReplaceAll(body, ids[k], "ID")
		}
	}
	return body
}

// state is what a server admin sees of p's objects, by route, but for what
// lists this reading itself.
func (s *accessServer) state(t *testing.T, p *accessProject) map[string]string {
	t.Helper()
	token := s.sessionOf(t, s.root.ID)
	out := map[string]string{}
	for name := range parseRules(t, routeRules) {
		route, ok := strings.CutPrefix(name, "GET /api/v1/projects/:pid/")
		if !ok || strings.HasPrefix(route, "activities") || strings.HasSuffix(route, "/timeline") || strings.Contains(route, "crl") {
			continue
		}
		code, body := s.call(t, name, p.id, p.objects, token)
		if route == "topology/traffic" {
			// Whether it is known depends on when somebody asked last.
			body = strings.Replace(body, `"known":true`, `"known":false`, 1)
		}
		out[name] = fmt.Sprintf("%d %s", code, times.ReplaceAllString(body, "TIME"))
	}
	return out
}

var times = regexp.MustCompile(`\d{4}-\d\d-\d\dT[0-9:.]+(Z|\+00:00)|"(at_ms|generated_at|next_run_unix|collected_at_unix|since|until)":\d+`)

// Sessions and access tokens are their owner's alone.
func TestSessionsAndTokensOfOthers(t *testing.T) {
	s := newAccessServer(t)
	victim := s.session(t, "victim", "viewer", s.here.id, "viewer")
	pat := s.token(t, "u-victim", "hosts:read")
	idOf := func(token string) string { id, _, _ := strings.Cut(token, "."); return id }
	for name, token := range map[string]string{
		"user": s.session(t, "other", "viewer", s.here.id, "admin"), "server admin": s.sessionOf(t, s.root.ID),
	} {
		for _, path := range []string{"/api/v1/auth/sessions/" + idOf(victim), "/api/v1/account/pat/" + idOf(pat)} {
			s.do(http.MethodDelete, path, token, "")
			if w := s.do(http.MethodGet, path, token, ""); w.Code == http.StatusOK && !strings.Contains(w.Body.String(), "<html") {
				t.Errorf("%s reads %s: %s", name, path, w.Body)
			}
		}
	}
	for _, token := range []string{victim, pat} {
		if w := s.do(http.MethodGet, "/api/v1/projects/"+s.here.id+"/hosts", token, ""); w.Code != http.StatusOK {
			t.Errorf("somebody else revoked %s: %d", idOf(token), w.Code)
		}
	}
}

// Who loses a role loses it with the next request, and so do their tokens.
func TestLosingARoleTakesEffectAtOnce(t *testing.T) {
	s := newAccessServer(t)
	root := s.sessionOf(t, s.root.ID)
	session, pat := s.session(t, "leaver", "viewer", s.here.id, "admin"), s.token(t, "u-leaver", "hosts:read")
	hosts := "/api/v1/projects/" + s.here.id + "/hosts"
	want := func(when string, code int) {
		t.Helper()
		for name, token := range map[string]string{"session": session, "token": pat} {
			if w := s.do(http.MethodGet, hosts, token, ""); w.Code != code {
				t.Errorf("%s, %s: %d, want %d", when, name, w.Code, code)
			}
		}
	}
	want("as a member", http.StatusOK)
	members := "/api/v1/projects/" + s.here.id + "/members/"
	must(t, s.db.Projects().AddMember(t.Context(), s.here.id, s.root.ID, "admin")) // a project keeps an admin
	if w := s.do(http.MethodDelete, members+"u-leaver", root, ""); w.Code != http.StatusNoContent {
		t.Fatal(w.Code, w.Body)
	}
	want("removed from the project", http.StatusForbidden)
	if w := s.do(http.MethodDelete, "/api/v1/users/u-leaver", root, ""); w.Code != http.StatusNoContent {
		t.Fatal(w.Code, w.Body)
	}
	want("deleted", http.StatusUnauthorized)
}
