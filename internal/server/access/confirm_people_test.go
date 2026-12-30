package access

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/confirmation"
)

// peopleScene is an administrator with a session, on a server with Lee, a
// member of the project here.
type peopleScene struct {
	*tokenScene
	members string
}

func newPeopleScene(t *testing.T) *peopleScene {
	t.Helper()
	s := newTokenScene(t)
	s.role(t, "reader", "hosts:read", "projects:read")
	s.role(t, "runner", "hosts:read", "projects:read", "hosts:exec")
	s.role(t, "spare", "hosts:read")
	s.session(t, "lee", "reader", s.here.id, "reader")
	s.session(t, "kim", "reader", "", "")
	return &peopleScene{s, "/api/v1/projects/" + s.here.id + "/members"}
}

// people is all that says who can sign in, with which rights.
func (s *peopleScene) people(t *testing.T) string {
	t.Helper()
	var out strings.Builder
	for _, what := range []string{
		"id, username, password_hash, role FROM users", "* FROM project_members", "* FROM account_links",
		"* FROM role_permissions", "slug, name, host_user FROM roles", "user_id, secret FROM user_totp",
	} {
		rows, err := s.db.QueryContext(t.Context(), "SELECT "+what+" ORDER BY 1, 2")
		must(t, err)
		columns, err := rows.Columns()
		must(t, err)
		for rows.Next() {
			row, to := make([]any, len(columns)), make([]any, len(columns))
			for i := range row {
				to[i] = &row[i]
			}
			must(t, rows.Scan(to...))
			fmt.Fprintln(&out, row...)
		}
		must(t, rows.Err())
		must(t, rows.Close())
	}
	return out.String()
}

func (s *peopleScene) member(t *testing.T, body string) {
	t.Helper()
	if w := s.do(http.MethodPost, s.members, s.owner, body); w.Code != http.StatusNoContent {
		t.Fatalf("member: %d %s", w.Code, w.Body)
	}
}

type peopleCall struct {
	asks bool
	call func(t *testing.T, s *peopleScene) (method, path, body string)
	// noProof: the request itself has no place for the password.
	noProof bool
}

func fixed(method, path, body string) func(*testing.T, *peopleScene) (string, string, string) {
	return func(*testing.T, *peopleScene) (string, string, string) { return method, path, body }
}

func ofMember(before, body string) func(*testing.T, *peopleScene) (string, string, string) {
	return func(t *testing.T, s *peopleScene) (string, string, string) {
		if before != "" {
			s.member(t, before)
		}
		return http.MethodPost, s.members, body
	}
}

func inHours(n int) string {
	return time.Now().Add(time.Duration(n) * time.Hour).UTC().Format(time.RFC3339)
}

var peopleCalls = map[string]peopleCall{
	"a new user": {asks: true, call: fixed(http.MethodPost, "/api/v1/users", `{"username":"ann","password":"long enough now","role":"viewer"}`)},
	"a new user in a project": {asks: true, call: func(_ *testing.T, s *peopleScene) (string, string, string) {
		return http.MethodPost, "/api/v1/users", `{"username":"ann","password":"long enough now","role":"viewer","projects":[{"project_id":"` + s.here.id + `","role":"admin"}]}`
	}},
	"an invitation":               {asks: true, noProof: true, call: fixed(http.MethodPost, "/api/v1/account-links", `{"recipient":"Ann","role":"viewer"}`)},
	"a password":                  {asks: true, call: fixed(http.MethodPatch, "/api/v1/users/u-lee", `{"password":"long enough now"}`)},
	"fewer rights and a password": {asks: true, call: fixed(http.MethodPatch, "/api/v1/users/u-lee", `{"role":"spare","password":"long enough now"}`)},
	"a link for a password":       {asks: true, call: fixed(http.MethodPost, "/api/v1/users/u-lee/password-link", `{}`)},
	"another link for a password": {asks: true, call: func(t *testing.T, s *peopleScene) (string, string, string) {
		if w := s.do(http.MethodPost, "/api/v1/users/u-lee/password-link", s.owner, `{}`); w.Code != http.StatusCreated {
			t.Fatalf("%d %s", w.Code, w.Body)
		}
		return http.MethodPost, "/api/v1/users/u-lee/password-link", `{}`
	}},
	"a wider role": {asks: true, call: fixed(http.MethodPatch, "/api/v1/users/u-lee", `{"role":"runner"}`)},
	"the end of a second factor": {asks: true, call: func(t *testing.T, s *peopleScene) (string, string, string) {
		s.giveSecondFactor(t, "u-lee")
		return http.MethodPost, "/api/v1/users/u-lee/second-factor/remove", `{}`
	}},
	"the end of passkeys":           {asks: true, call: fixed(http.MethodPost, "/api/v1/users/u-lee/passkeys/remove", `{}`)},
	"a new member":                  {asks: true, noProof: true, call: ofMember("", `{"user_id":"u-kim","role":"reader"}`)},
	"a new member by name":          {asks: true, noProof: true, call: ofMember("", `{"username":"kim","role":"reader"}`)},
	"a member with a wider role":    {asks: true, noProof: true, call: ofMember("", `{"user_id":"u-lee","role":"runner"}`)},
	"a member with a later end":     {asks: true, noProof: true, call: ofMember(`{"user_id":"u-lee","role":"reader","ends_at":"`+inHours(1)+`"}`, `{"user_id":"u-lee","role":"reader","ends_at":"`+inHours(9)+`"}`)},
	"a member without an end":       {asks: true, noProof: true, call: ofMember(`{"user_id":"u-lee","role":"reader","ends_at":"`+inHours(1)+`"}`, `{"user_id":"u-lee","role":"reader","no_end":true}`)},
	"a member with other hosts":     {asks: true, noProof: true, call: ofMember(`{"user_id":"u-lee","role":"reader","host_tags":["role=web"]}`, `{"user_id":"u-lee","role":"reader","host_tags":["role=db"]}`)},
	"a member with all hosts":       {asks: true, noProof: true, call: ofMember(`{"user_id":"u-lee","role":"reader","host_tags":["role=web"]}`, `{"user_id":"u-lee","role":"reader","all_hosts":true}`)},
	"one more permission in a role": {asks: true, call: fixed(http.MethodPatch, "/api/v1/admin/roles/reader", `{"permissions":["hosts:read","projects:read","hosts:exec"]}`)},
	"another user on hosts in a role": {asks: true, call: func(t *testing.T, s *peopleScene) (string, string, string) {
		doc := `{"version":1,"kind":"role","slug":"dep","name":"dep","is_project":true,"host_user":"%s","permissions":["hosts:exec","hosts:read"]}`
		if w := s.do(http.MethodPost, "/api/v1/admin/roles", s.owner, fmt.Sprintf(doc, "deploy")); w.Code != http.StatusCreated {
			t.Fatalf("%d %s", w.Code, w.Body)
		}
		return http.MethodPut, "/api/v1/admin/roles/dep", `{"document":` + fmt.Sprintf(doc, "postgres") + `}`
	}},

	"fewer rights":               {call: fixed(http.MethodPatch, "/api/v1/users/u-lee", `{"role":"spare"}`)},
	"the role that they have":    {call: fixed(http.MethodPatch, "/api/v1/users/u-lee", `{"role":"reader"}`)},
	"deleting a user":            {call: fixed(http.MethodDelete, "/api/v1/users/u-kim", "")},
	"a member with a nearer end": {call: ofMember("", `{"user_id":"u-lee","role":"reader","ends_at":"`+inHours(1)+`"}`)},
	"a member with fewer hosts":  {call: ofMember("", `{"user_id":"u-lee","role":"reader","host_tags":["role=web"]}`)},
	"a member as before":         {call: ofMember(`{"user_id":"u-lee","role":"reader","host_tags":["role=web"]}`, `{"user_id":"u-lee","role":"reader"}`)},
	"a member less": {call: func(_ *testing.T, s *peopleScene) (string, string, string) {
		return http.MethodDelete, s.members + "/u-lee", ""
	}},
	"a new role":                  {call: fixed(http.MethodPost, "/api/v1/admin/roles", `{"slug":"new","name":"new","is_project":true,"permissions":["hosts:exec"]}`)},
	"a permission less in a role": {call: fixed(http.MethodPatch, "/api/v1/admin/roles/reader", `{"permissions":["projects:read"]}`)},
	"the name of a role":          {call: fixed(http.MethodPatch, "/api/v1/admin/roles/reader", `{"name":"Readers"}`)},
	"taking back a link": {call: func(t *testing.T, s *peopleScene) (string, string, string) {
		var made struct{ ID string }
		must(t, json.Unmarshal(s.do(http.MethodPost, "/api/v1/account-links", s.owner, `{"recipient":"Ann","role":"viewer"}`).Body.Bytes(), &made))
		return http.MethodDelete, "/api/v1/account-links/" + made.ID, ""
	}},
}

// Whoever has a stolen session gives nobody access that lasts longer: not
// without a receipt, nor with one of another session. A token does as before.
func TestGivingAccessTakesProof(t *testing.T) {
	for name, tc := range peopleCalls {
		t.Run(name, func(t *testing.T) {
			s := newPeopleScene(t)
			method, path, body := tc.call(t, s)
			before := s.people(t)
			w := s.with(method, path, body, "")
			if !tc.asks {
				if w.Code >= 300 {
					t.Errorf("it asks: %d %s", w.Code, w.Body)
				}
				return
			}
			var refused struct {
				Code string
				At   string `json:"confirm_at"`
			}
			_ = json.Unmarshal(w.Body.Bytes(), &refused)
			if w.Code != http.StatusForbidden || refused.Code != "confirmation_required" || refused.At != "/api/v1/account/confirm" {
				t.Fatalf("without a receipt: %d %s", w.Code, w.Body)
			}
			of, err := s.receiptOf(s.owner)
			must(t, err)
			other, _, err := confirmation.New(confirmation.Of{Session: "another", State: of.State}, "password", time.Now())
			must(t, err)
			old, _, err := confirmation.New(of, "password", time.Now().Add(-confirmation.Lasts-time.Second))
			must(t, err)
			for what, receipt := range map[string]string{"of another session": other, "too old": old, "made up": "abc"} {
				if w := s.with(method, path, body, receipt); !refusedForProof(w) {
					t.Errorf("a receipt %s: %d %s", what, w.Code, w.Body)
				}
			}
			withProof := func(password string) *httptest.ResponseRecorder {
				return s.with(method, path, strings.Replace(strings.TrimSuffix(body, "}")+","+proof(password, "")+"}", "{,", "{", 1), "")
			}
			if w := withProof("wrong"); !refusedForProof(w) {
				t.Errorf("a wrong password in the request: %d %s", w.Code, w.Body)
			}
			if after := s.people(t); after != before {
				t.Fatalf("a refused call changed something:\n%s\n%s", before, after)
			}
			if tc.noProof {
				w = s.with(method, path, body, s.receipt(t, "{"+proof(accountPassword, "")+"}"))
			} else {
				w = withProof(accountPassword) // as a page from before the receipts
			}
			if w.Code >= 300 {
				t.Errorf("with an answer: %d %s", w.Code, w.Body)
			}
			if after := s.people(t); after == before && name != "the end of passkeys" {
				t.Error("nothing changed")
			}
		})
		t.Run(name+", with a receipt or a token", func(t *testing.T) {
			s := newPeopleScene(t)
			method, path, body := tc.call(t, s)
			if w := s.with(method, path, body, s.receipt(t, "{"+proof(accountPassword, "")+"}")); w.Code >= 300 {
				t.Errorf("with a receipt: %d %s", w.Code, w.Body)
			}
			s = newPeopleScene(t)
			method, path, body = tc.call(t, s)
			w := s.do(method, path, s.token(t, s.root.ID, s.permissions(t)...), body)
			if onlySession := strings.HasPrefix(name, "the end of"); onlySession != (w.Code == http.StatusForbidden) || refusedForProof(w) {
				t.Errorf("with a token: %d %s", w.Code, w.Body)
			}
		})
	}
}

// One answer counts for several people in a row, but not for an administrator:
// that takes the answer in the request, each time.
func TestOneAnswerForSeveralPeople(t *testing.T) {
	s := newPeopleScene(t)
	receipt := s.receipt(t, "{"+proof(accountPassword, "")+"}")
	for i := range 3 {
		body := fmt.Sprintf(`{"username":"ann%d","password":"long enough now","role":"viewer"}`, i)
		if w := s.with(http.MethodPost, "/api/v1/users", body, receipt); w.Code != http.StatusCreated {
			t.Errorf("%d %s", w.Code, w.Body)
		}
	}
	s.session(t, "boss", "admin", "", "")
	for what, call := range map[string][3]string{
		"a new administrator":        {http.MethodPost, "/api/v1/users", `{"username":"eve","password":"long enough now","role":"admin"}`},
		"the role of one":            {http.MethodPatch, "/api/v1/users/u-lee", `{"role":"admin"}`},
		"the password of one":        {http.MethodPatch, "/api/v1/users/u-boss", `{"password":"long enough now"}`},
		"a link for one":             {http.MethodPost, "/api/v1/users/u-boss/password-link", `{}`},
		"the second factor of one":   {http.MethodPost, "/api/v1/users/u-boss/second-factor/remove", `{}`},
		"the passkeys of one":        {http.MethodPost, "/api/v1/users/u-boss/passkeys/remove", `{}`},
		"an admin permission, given": {http.MethodPatch, "/api/v1/admin/roles/reader", `{"permissions":["admin:users"]}`},
	} {
		for _, with := range []string{receipt, ""} {
			if w := s.with(call[0], call[1], call[2], with); !refusedForProof(w) || strings.Contains(w.Body.String(), "confirm_at") {
				t.Errorf("%s: %d %s", what, w.Code, w.Body)
			}
		}
	}
	if w := s.with(http.MethodPost, "/api/v1/account-links", `{"recipient":"Eve","role":"admin"}`, receipt); w.Code != http.StatusBadRequest {
		t.Errorf("an invitation of an administrator: %d %s", w.Code, w.Body)
	}
	log := s.activities(t)
	if n := strings.Count(log, "user.create success"); n != 3 || strings.Count(log, `"confirmed_with":"password"`) != 3 {
		t.Errorf("%d new users in the log:\n%s", n, log)
	}
	if strings.Contains(log, "denied") {
		t.Errorf("the question itself is in the log:\n%s", log)
	}
}

// No other way in that a session has or makes goes around the question.
func TestNoWayAroundTheQuestion(t *testing.T) {
	s := newPeopleScene(t)
	const ann = `{"username":"ann","password":"long enough now","role":"viewer"}`
	before := s.people(t)
	terminals := s.terminalSignIn(t, s.owner)
	for what, call := range map[string][4]string{
		"the sign-in of a command line":        {http.MethodPost, "/api/v1/users", ann, terminals},
		"it cannot answer the question":        {http.MethodPost, "/api/v1/account/confirm", "{" + proof(accountPassword, "") + "}", terminals},
		"a new token":                          {http.MethodPost, "/api/v1/account/pat", `{"name":"x","scopes":["admin:users"]}`, s.owner},
		"a code for a token":                   {http.MethodPost, "/api/v1/account/cli-codes", `{"name":"x","scopes":["admin:users"]}`, s.owner},
		"a token answers":                      {http.MethodPost, "/api/v1/account/confirm", "{" + proof(accountPassword, "") + "}", s.token(t, s.root.ID, s.permissions(t)...)},
		"a token takes a second factor away":   {http.MethodPost, "/api/v1/users/u-lee/second-factor/remove", "{}", s.token(t, s.root.ID, s.permissions(t)...)},
		"a token without the right to do this": {http.MethodPost, "/api/v1/users", ann, s.token(t, s.root.ID, "hosts:read")},
	} {
		if w := s.doWith(call[0], call[1], call[3], call[2], nil); w.Code != http.StatusForbidden && (call[3] != terminals || w.Code != http.StatusUnauthorized) {
			t.Errorf("%s: %d %s", what, w.Code, w.Body)
		}
	}
	if after := s.people(t); after != before {
		t.Errorf("something changed:\n%s\n%s", before, after)
	}
	for name := range s.tools(t) {
		for _, part := range []string{"user", "member", "role", "invitation", "password"} {
			if strings.Contains(name, part) {
				t.Errorf("the tool %s of AI agents is about people: does it ask?", name)
			}
		}
	}
}
