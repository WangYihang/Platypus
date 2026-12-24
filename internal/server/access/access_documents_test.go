package access

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"
)

type checkAnswer struct {
	Document                       json.RawMessage
	Problems, Warnings             []struct{ Path, Code, Value string }
	Added, Removed                 []string
	ProjectsAdded, ProjectsRemoved []string
}

// codes are the problems as "code value", in order.
func (a *checkAnswer) codes() string {
	var out []string
	for _, p := range a.Problems {
		out = append(out, strings.TrimSpace(p.Code+" "+p.Value))
	}
	return strings.Join(out, ", ")
}

// documentCase is a document that a caller checks and then saves.
type documentCase struct {
	name, token, text string
	target            string // the ID or slug to change; "" makes a new one
	problems          string
	code              int  // of saving
	proof             bool // saving takes the password
}

func (s *accessServer) runDocument(t *testing.T, c documentCase) (checkAnswer, map[string]any) {
	t.Helper()
	path, query := "/api/v1/account/pat", "token"
	if strings.Contains(c.text, `"kind":"role"`) {
		path, query = "/api/v1/admin/roles", "role"
	}
	check, method := "/api/v1/access/check", http.MethodPost
	if c.target != "" {
		check, path, method = check+"?"+query+"="+c.target, path+"/"+c.target, http.MethodPut
	}
	var answer checkAnswer
	w := s.do(http.MethodPost, check, c.token, c.text)
	body := c.text
	if c.proof {
		body = `{"document":` + body + `,` + proof(accountPassword, "") + `}`
	}
	saved := s.do(method, path, c.token, body)
	if saved.Code != c.code {
		t.Errorf("%s: saved: %d %s", c.name, saved.Code, saved.Body)
	}
	if c.code == http.StatusForbidden && c.problems == "" {
		if w.Code != http.StatusForbidden {
			t.Errorf("%s: checked: %d %s", c.name, w.Code, w.Body)
		}
		return answer, nil
	}
	must(t, json.Unmarshal(w.Body.Bytes(), &answer))
	if w.Code != http.StatusOK || answer.codes() != c.problems || (answer.Document == nil) != (c.problems != "") {
		t.Errorf("%s: checked: %d %s", c.name, w.Code, w.Body)
	}
	var out map[string]any
	must(t, json.Unmarshal(saved.Body.Bytes(), &out))
	return answer, out
}

func tokenText(projects, permissions string) string {
	return `{"version":1,"kind":"token","name":"ci","projects":` + projects + `,"permissions":` + permissions + `}`
}

// What the check says is what saving does, for each kind of caller.
func TestTokenDocuments(t *testing.T) {
	s := newAccessServer(t)
	root, member := s.sessionOf(t, s.root.ID), s.session(t, "member", "viewer", s.here.id, "operator")
	must(t, s.db.Projects().AddMember(t.Context(), s.there.id, "u-member", "viewer"))
	for _, c := range []documentCase{
		{name: "one project", token: member, text: tokenText(`["here"]`, `["hosts:exec","files:read"]`), code: 201},
		{name: "held in one of two", token: member, text: tokenText(`["here","there"]`, `["hosts:exec"]`), code: 201},
		{name: "every project of one's own", token: member, text: tokenText(`["there"]`, `["hosts:read"]`), code: 201},
		{name: "not held there", token: member, text: tokenText(`["there"]`, `["hosts:read","hosts:exec"]`), problems: "not_held hosts:exec", code: 400},
		{name: "a pattern with one too many", token: member, text: tokenText(`["here"]`, `["projects:*"]`),
			problems: "server_permission projects:create, server_permission projects:delete, not_held projects:pki, not_held projects:secrets, not_held projects:settings", code: 400},
		{name: "no such project", token: member, text: tokenText(`["here","nowhere"]`, `["hosts:read"]`), problems: "unknown_project nowhere", code: 400},
		{name: "not in the project", token: member, text: tokenText(`["default"]`, `["hosts:read"]`), problems: "unknown_project default", code: 400},
		{name: "every project", token: member, text: tokenText(`"all"`, `["hosts:exec"]`), code: 201},
		{name: "never held", token: member, text: tokenText(`"all"`, `["admin:users"]`), problems: "not_held admin:users", code: 400},
		{name: "server admin", token: root, text: tokenText(`"all"`, `["admin:*","hosts:read"]`), code: 201},
		{name: "server admin, limited", token: root, text: tokenText(`["here"]`, `["admin:users","hosts:read"]`), problems: "server_permission admin:users", code: 400},
		{name: "a long name", token: root, text: strings.Replace(tokenText(`"all"`, `["hosts:read"]`), `"ci"`, `"`+strings.Repeat("n", 256)+`"`, 1), problems: "refused the name is too long: it can have 255 characters", code: 400},
		{name: "a token makes a token", token: s.token(t, s.root.ID, s.permissions(t)...), text: tokenText(`"all"`, `["hosts:read"]`), code: 403},
	} {
		s.runDocument(t, c)
	}

	answer, _ := s.runDocument(t, documentCase{name: "less there", token: member, text: tokenText(`["here","there"]`, `["hosts:exec","hosts:read"]`), code: 201})
	if w := answer.Warnings; len(w) != 1 || w[0].Code != "not_there" || w[0].Path != "/projects/1" || w[0].Value != "hosts:exec" {
		t.Errorf("warnings: %+v", w)
	}

	_, made := s.runDocument(t, documentCase{name: "new", token: member, text: tokenText(`["here"]`, `["hosts:exec","hosts:read"]`), code: 201})
	id, secret := made["token_id"].(string), made["token"].(string)
	projects := func() []string {
		var out struct{ Projects []struct{ Slug string } }
		s.get(t, "/api/v1/projects", secret, &out)
		var slugs []string
		for _, p := range out.Projects {
			slugs = append(slugs, p.Slug)
		}
		return slugs
	}
	if got := projects(); !slices.Equal(got, []string{"here"}) {
		t.Errorf("the new token sees %v", got)
	}
	answer, _ = s.runDocument(t, documentCase{name: "moved", token: member, target: id, text: tokenText(`["there"]`, `["hosts:read","files:read"]`),
		problems: "not_held files:read", code: 400})
	if !slices.Equal(answer.Added, []string{"files:read"}) || !slices.Equal(answer.Removed, []string{"hosts:exec"}) {
		t.Errorf("changes: %+v", answer)
	}
	if got := projects(); !slices.Equal(got, []string{"here"}) {
		t.Errorf("refused, and yet the token sees %v", got)
	}
	s.runDocument(t, documentCase{name: "moved", token: member, target: id, text: tokenText(`["there"]`, `["hosts:read"]`), code: 200})
	if got := projects(); !slices.Equal(got, []string{"there"}) {
		t.Errorf("the changed token sees %v", got)
	}
	s.runDocument(t, documentCase{name: "with an end", token: member, target: id, text: strings.Replace(tokenText(`["there"]`, `["hosts:read"]`), `}`, `,"expires_in_days":9}`, 1),
		problems: "only_new expires_in_days", code: 400})
	if w := s.do(http.MethodPut, "/api/v1/account/pat/"+id, root, tokenText(`"all"`, `["hosts:read"]`)); w.Code != http.StatusNotFound {
		t.Errorf("the token of somebody else: %d %s", w.Code, w.Body)
	}
	if w := s.do(http.MethodPost, "/api/v1/access/check?token="+id, root, tokenText(`"all"`, `["hosts:read"]`)); w.Code != http.StatusNotFound {
		t.Errorf("checking the token of somebody else: %d %s", w.Code, w.Body)
	}

	// Somebody who has left the project keeps what the token had there,
	// and it does not work there.
	must(t, s.db.Projects().RemoveMember(t.Context(), s.there.id, "u-member"))
	if got := projects(); got != nil {
		t.Errorf("after leaving the project: %v", got)
	}
	s.runDocument(t, documentCase{name: "left", token: member, target: id, text: tokenText(`["there"]`, `["hosts:read"]`), problems: "not_held hosts:read", code: 400})

	s.do(http.MethodDelete, "/api/v1/account/pat/"+id, member, "")
	if w := s.do(http.MethodPut, "/api/v1/account/pat/"+id, member, tokenText(`"all"`, `["hosts:read"]`)); w.Code != http.StatusConflict {
		t.Errorf("a revoked token: %d %s", w.Code, w.Body)
	}
}

// A document that is broken or has no head is refused: as the other body it
// would make a token or role without the limits it has.
func TestBrokenDocuments(t *testing.T) {
	s := newAccessServer(t)
	root := s.sessionOf(t, s.root.ID)
	doc := tokenText(`["here"]`, `["hosts:read"]`)
	for _, text := range []string{doc + "}", doc + ",", `{"name":"x"}` + doc, `{"name":"x","permissions":["hosts:read"]}`} {
		if w := s.do(http.MethodPost, "/api/v1/account/pat", root, text); w.Code != http.StatusBadRequest {
			t.Errorf("%s: %d %s", text, w.Code, w.Body)
		}
	}
	if w := s.do(http.MethodPost, "/api/v1/admin/roles", root, roleText("x", `["hosts:read"]`)+"}"); w.Code != http.StatusBadRequest {
		t.Errorf("role: %d %s", w.Code, w.Body)
	}
}

// A field that the plain body does not have may be meant as a limit.
func TestTokenWithUnknownFields(t *testing.T) {
	s := newAccessServer(t)
	root := s.sessionOf(t, s.root.ID)
	for text, want := range map[string]string{
		`{"name":"x","project":["here"],"Scope":["hosts:read"]}`:                               `unknown fields: [\"Scope\" \"project\"]`,
		`{"name":"x","description":"d","Scopes":["hosts:read"],"ttl_seconds":3600,"mcp":true}`: "",
	} {
		w := s.do(http.MethodPost, "/api/v1/account/pat", root, text)
		if want == "" && w.Code != http.StatusCreated || want != "" && (w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), want)) {
			t.Errorf("%s: %d %s", text, w.Code, w.Body)
		}
	}
	if w := s.do(http.MethodPost, "/api/v1/account/pat", s.token(t, s.root.ID, "hosts:read"), `{"nme":"x"}`); w.Code != http.StatusForbidden {
		t.Errorf("a token: %d %s", w.Code, w.Body)
	}
}

// The page of the tokens reads the scopes as a list, also those of an old
// token without any.
func TestTokenWithoutScopesInTheList(t *testing.T) {
	s := newAccessServer(t)
	root := s.sessionOf(t, s.root.ID)
	s.token(t, s.root.ID, "hosts:read")
	must(t, discard(s.db.ExecContext(t.Context(), `UPDATE auth_tokens SET scopes = '', scopes_enforced = 0 WHERE kind = 'pat'`)))
	if w := s.do(http.MethodGet, "/api/v1/account/pat", root, ""); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"scopes":[]`) {
		t.Errorf("%d %s", w.Code, w.Body)
	}
}

// The page of the tokens takes no role, and the check says so.
func TestCheckOfOneKind(t *testing.T) {
	s := newAccessServer(t)
	root := s.sessionOf(t, s.root.ID)
	text := roleText("x", `["hosts:read"]`)
	for kind, want := range map[string]string{"": "", "role": "", "token": "wrong_kind token"} {
		w := s.do(http.MethodPost, "/api/v1/access/check?kind="+kind, root, text)
		var answer checkAnswer
		must(t, json.Unmarshal(w.Body.Bytes(), &answer))
		if w.Code != http.StatusOK || answer.codes() != want {
			t.Errorf("%q: %d %s", kind, w.Code, w.Body)
		}
	}
	if w := s.do(http.MethodPost, "/api/v1/access/check?kind=host", root, text); w.Code != http.StatusBadRequest {
		t.Errorf("no such kind: %d %s", w.Code, w.Body)
	}
}

// The slug of a new role cannot look like another one; a role that has such a
// slug already can still be changed.
func TestRoleSlugs(t *testing.T) {
	s := newAccessServer(t)
	root := s.sessionOf(t, s.root.ID)
	for _, slug := range []string{"\u0430dmin", "Web", "a b", "a_b", "a/b"} {
		s.runDocument(t, documentCase{name: slug, token: root, text: roleText(slug, `["hosts:read"]`), problems: "bad_slug", code: http.StatusBadRequest})
		if w := s.do(http.MethodPost, "/api/v1/admin/roles", root, `{"slug":"`+slug+`","name":"x","is_project":true}`); w.Code != http.StatusBadRequest {
			t.Errorf("%s, the other body: %d %s", slug, w.Code, w.Body)
		}
	}
	s.runDocument(t, documentCase{name: "new", token: root, text: roleText("web-2", `["hosts:read"]`), code: http.StatusCreated})
	s.role(t, "web_old", "hosts:read")
	s.runDocument(t, documentCase{name: "old", token: root, target: "web_old", text: roleText("web_old", `["files:read"]`), code: http.StatusOK})
}

// PATCH takes single fields; a document there would lose what it limits.
func TestPatchTakesNoDocument(t *testing.T) {
	s := newAccessServer(t)
	root := s.sessionOf(t, s.root.ID)
	s.role(t, "deployer", "hosts:read")
	const path = "/api/v1/admin/roles/deployer"
	limited := strings.Replace(roleText("deployer", `["files:read"]`), `}`, `,"hosts":{"tags":["role=web"]}}`, 1)
	if w := s.do(http.MethodPatch, path, root, limited); w.Code != http.StatusBadRequest {
		t.Errorf("a document: %d %s", w.Code, w.Body)
	}
	if w := s.do(http.MethodPatch, path, root, `{"permissions":["files:write"]}`); w.Code != http.StatusOK {
		t.Errorf("a field: %d %s", w.Code, w.Body)
	}
}

func roleText(slug, permissions string) string {
	return `{"version":1,"kind":"role","slug":"` + slug + `","name":"` + slug + `","is_global":true,"is_project":true,"permissions":` + permissions + `}`
}

func TestRoleDocuments(t *testing.T) {
	s := newAccessServer(t)
	root := s.sessionOf(t, s.root.ID)
	s.role(t, "keeper", "admin:roles", "hosts:read")
	keeper := s.session(t, "keeper", "keeper", "", "")
	s.role(t, "boss", "projects:settings", "projects:read")
	must(t, s.db.Projects().AddMember(t.Context(), s.newProject(t, "third").id, "u-keeper", "boss"))
	for _, c := range []documentCase{
		{name: "new", token: root, text: roleText("deployer", `["files:*","hosts:read"]`), code: 201},
		{name: "again", token: root, text: roleText("deployer", `["hosts:read"]`), problems: "refused role with this slug already exists", code: 409},
		{name: "a long name", token: root, text: strings.Replace(roleText("long", `["hosts:read"]`), `"name":"long"`, `"name":"`+strings.Repeat("n", 256)+`"`, 1), problems: "refused the name is too long: it can have 255 characters", code: 400},
		{name: "nobody of the kind", token: s.session(t, "nobody", "viewer", s.here.id, "admin"), text: roleText("x", `["hosts:read"]`), code: 403},
		{name: "what one has", token: keeper, text: roleText("reader", `["hosts:read"]`), code: 201},
		{name: "more than one has", token: keeper, text: roleText("writer", `["files:*","hosts:read"]`),
			problems: "not_held files:delete, not_held files:read, not_held files:write", code: 403},
		{name: "a role with more", token: keeper, target: "deployer", text: roleText("deployer", `["hosts:read"]`), code: 403},
		{name: "change", token: root, target: "deployer", text: roleText("deployer", `["files:read"]`), code: 200},
		{name: "another slug", token: root, target: "deployer", text: roleText("reader", `["files:read"]`), problems: "other_slug deployer", code: 400},
		{name: "the only admin", token: root, target: "boss", text: roleText("boss", `["projects:read"]`),
			problems: "refused without projects:settings in this role a project would have no admin: give one of its members another role that has it first", code: 409},
		{name: "admin without admin:users", token: root, target: "admin", text: strings.Replace(roleText("admin", `["hosts:read","projects:settings"]`), `"name":"admin"`, `"name":"Admin"`, 1),
			problems: "refused admin role cannot have its admin:* permissions removed", code: 400},
	} {
		s.runDocument(t, c)
	}
	if r, err := s.db.Roles().Get(t.Context(), "boss"); err != nil || len(r.Permissions) != 2 {
		t.Errorf("a refused change: %+v, %v", r, err)
	}
	answer, _ := s.runDocument(t, documentCase{name: "one's own", token: keeper, target: "keeper", text: roleText("keeper", `["hosts:read"]`), code: 200, proof: true})
	if len(answer.Warnings) != 1 || answer.Warnings[0].Code != "own_admin_roles" {
		t.Errorf("warnings: %+v", answer.Warnings)
	}
	if w := s.do(http.MethodPost, "/api/v1/access/check?role=ghost", root, roleText("ghost", `[]`)); w.Code != http.StatusNotFound {
		t.Errorf("no such role: %d %s", w.Code, w.Body)
	}

	// The built-in roles as their own documents.
	for _, slug := range []string{"viewer", "operator", "admin"} {
		var r struct{ Document json.RawMessage }
		s.get(t, "/api/v1/admin/roles/"+slug, root, &r)
		if w := s.do(http.MethodPut, "/api/v1/admin/roles/"+slug, root, string(r.Document)); w.Code != http.StatusOK {
			t.Errorf("%s unchanged: %d %s", slug, w.Code, w.Body)
		}
	}
}

// A change made from what somebody else has changed since is refused.
func TestDocumentsWithIfMatch(t *testing.T) {
	s := newAccessServer(t)
	root := s.sessionOf(t, s.root.ID)
	s.role(t, "deployer", "hosts:read")
	token := s.token(t, s.root.ID, "hosts:read")
	id, _, _ := strings.Cut(token, ".")
	for path, text := range map[string]func(perms string) string{
		"/api/v1/admin/roles/deployer": func(p string) string { return roleText("deployer", p) },
		"/api/v1/account/pat/" + id:    func(p string) string { return tokenText(`"all"`, p) },
	} {
		read := s.do(http.MethodGet, path, root, "").Header().Get("ETag")
		save := func(etag, perms string) (int, string) {
			w := s.doWith(http.MethodPut, path, root, text(perms), http.Header{"If-Match": {etag}})
			return w.Code, w.Body.String() + w.Header().Get("ETag")
		}
		if code, body := save(read, `["files:read"]`); code != http.StatusOK || read == "" {
			t.Fatalf("%s: %d %s", path, code, body)
		}
		if code, body := save(read, `["files:write"]`); code != http.StatusConflict || !strings.Contains(body, "changed_meanwhile") {
			t.Errorf("%s with an old ETag: %d %s", path, code, body)
		}
		now := s.do(http.MethodGet, path, root, "").Header().Get("ETag")
		if code, body := save("W/"+now, `["files:write"]`); code != http.StatusOK {
			t.Errorf("%s with the new ETag: %d %s", path, code, body)
		}
	}
}
