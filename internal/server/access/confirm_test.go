package access

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/secondfactor"
)

func codeOf(t *testing.T, secret string, steps int64) string {
	t.Helper()
	key, err := secondfactor.ParseSecret(secret)
	must(t, err)
	return secondfactor.Code(key, secondfactor.Step(time.Now())+steps)
}

// proof are the fields of a body that say once more who calls.
func proof(password, code string) string {
	raw, _ := json.Marshal(map[string]string{"account_password": password, "code": code})
	return strings.Trim(string(raw), "{}")
}

// needProof are the calls that change an administrator. Each is
// done to an account or role of its own, called name.
var needProof = map[string]func(t *testing.T, s *accessServer, name string) (method, path, body string){
	"a new administrator": func(_ *testing.T, _ *accessServer, name string) (string, string, string) {
		return http.MethodPost, "/api/v1/users", `{"username":"` + name + `","password":"long enough now","role":"admin"`
	},
	"a new one by a role with an admin permission": func(_ *testing.T, _ *accessServer, name string) (string, string, string) {
		return http.MethodPost, "/api/v1/users", `{"username":"` + name + `","password":"long enough now","role":"helpdesk"`
	},
	"the role of a user": func(t *testing.T, s *accessServer, name string) (string, string, string) {
		s.session(t, name, "viewer", "", "")
		return http.MethodPatch, "/api/v1/users/u-" + name, `{"role":"admin"`
	},
	"the password of an administrator": func(t *testing.T, s *accessServer, name string) (string, string, string) {
		s.session(t, name, "helpdesk", "", "")
		return http.MethodPatch, "/api/v1/users/u-" + name, `{"password":"long enough now"`
	},
	"the password of one who no longer is": func(t *testing.T, s *accessServer, name string) (string, string, string) {
		s.session(t, name, "admin", "", "")
		return http.MethodPatch, "/api/v1/users/u-" + name, `{"role":"viewer","password":"long enough now"`
	},
	"a link for the password of an administrator": func(t *testing.T, s *accessServer, name string) (string, string, string) {
		s.session(t, name, "helpdesk", "", "")
		return http.MethodPost, "/api/v1/users/u-" + name + "/password-link", `{`
	},
	"the second factor of an administrator": func(t *testing.T, s *accessServer, name string) (string, string, string) {
		s.session(t, name, "admin", "", "")
		s.giveSecondFactor(t, "u-"+name)
		return http.MethodPost, "/api/v1/users/u-" + name + "/second-factor/remove", `{`
	},
	"the passkeys of an administrator": func(t *testing.T, s *accessServer, name string) (string, string, string) {
		s.session(t, name, "admin", "", "")
		return http.MethodPost, "/api/v1/users/u-" + name + "/passkeys/remove", `{`
	},
	"the role of an administrator": func(t *testing.T, s *accessServer, name string) (string, string, string) {
		s.session(t, name, "helpdesk", "", "")
		return http.MethodPatch, "/api/v1/users/u-" + name, `{"role":"viewer"`
	},
	"deleting an administrator": func(t *testing.T, s *accessServer, name string) (string, string, string) {
		s.session(t, name, "admin", "", "")
		return http.MethodDelete, "/api/v1/users/u-" + name, `{`
	},
	"an admin permission out of a role": func(t *testing.T, s *accessServer, name string) (string, string, string) {
		s.role(t, name, "admin:users", "hosts:read")
		s.session(t, "has-"+name, name, "", "")
		return http.MethodPatch, "/api/v1/admin/roles/" + name, `{"permissions":["hosts:read"]`
	},
	"an admin permission in a role": func(t *testing.T, s *accessServer, name string) (string, string, string) {
		s.role(t, name, "hosts:read")
		s.session(t, "has-"+name, name, "", "")
		return http.MethodPatch, "/api/v1/admin/roles/" + name, `{"permissions":["admin:users"]`
	},
	"an admin permission in the document of a role": func(t *testing.T, s *accessServer, name string) (string, string, string) {
		s.role(t, name, "hosts:read")
		s.session(t, "has-"+name, name, "", "")
		return http.MethodPut, "/api/v1/admin/roles/" + name, `{"document":{"version":1,"kind":"role","slug":"` + name + `","name":"n","is_global":true,"permissions":["admin:users"]}`
	},
}

type proofTry struct {
	*accessServer
	call func(t *testing.T, s *accessServer, name string) (method, path, body string)
	n    int
}

// try makes the call and says how it was refused: the code and the reason.
func (c *proofTry) try(t *testing.T, as, fields string) string {
	t.Helper()
	c.n++
	method, path, body := c.call(t, c.accessServer, fmt.Sprintf("t%d", c.n))
	if fields != "" && body != "{" {
		fields = "," + fields
	}
	w := c.do(method, path, as, body+fields+"}")
	if w.Code < 300 {
		return "done"
	}
	var refused struct{ Code, Reason string }
	_ = json.Unmarshal(w.Body.Bytes(), &refused)
	return strings.TrimSpace(refused.Code + " " + refused.Reason)
}

// Whoever has a session or a token of an administrator cannot make another
// administrator with it, nor take one over or away.
func TestAdministratorsTakeProof(t *testing.T) {
	for name, call := range needProof {
		t.Run(name, func(t *testing.T) {
			c := &proofTry{accessServer: newAccessServer(t), call: call}
			c.role(t, "helpdesk", "admin:users")
			session, token := c.sessionOf(t, c.root.ID), c.token(t, c.root.ID, c.permissions(t)...)
			want := func(who, as, fields, answer string) {
				t.Helper()
				if got := c.try(t, as, fields); got != answer {
					t.Errorf("%s: %q, want %q", who, got, answer)
				}
			}
			want("a token", token, proof(accountPassword, ""), "session_required")
			want("no password", session, "", "confirmation_required")
			want("a wrong password", session, proof("wrong", ""), "confirmation_required")
			want("the password", session, proof(accountPassword, ""), "done")

			secret := c.giveSecondFactor(t, c.root.ID)
			want("no code", session, proof(accountPassword, ""), "confirmation_required missing")
			want("a wrong code", session, proof(accountPassword, "abcd-efgh"), "confirmation_required wrong")
			want("a code without the password", session, proof("wrong", codeOf(t, secret, 0)), "confirmation_required")
			code := codeOf(t, secret, 0)
			want("the password and a code", session, proof(accountPassword, code), "done")
			want("the same code", session, proof(accountPassword, code), "confirmation_required used")

			for range 6 {
				c.try(t, session, proof("wrong", ""))
			}
			want("too many wrong passwords", session, proof("wrong", ""), "rate_limited")
			if log := c.activities(t); strings.Contains(log, accountPassword) || strings.Contains(log, "wrong\"") {
				t.Errorf("the activity log has a password:\n%s", log)
			}
		})
	}
}

// Tokens go on managing everybody else, and roles that nobody has.
func TestTokensManageOrdinaryUsers(t *testing.T) {
	s := newAccessServer(t)
	s.role(t, "watcher", "hosts:read")
	token := s.token(t, s.root.ID, s.permissions(t)...)
	s.session(t, "lee", "viewer", "", "")
	for _, c := range []struct{ method, path, body string }{
		{http.MethodPost, "/api/v1/users", `{"username":"ann","password":"long enough now","role":"operator"}`},
		{http.MethodPatch, "/api/v1/users/u-lee", `{"password":"long enough now"}`},
		{http.MethodPatch, "/api/v1/users/u-lee", `{"role":"watcher"}`},
		{http.MethodDelete, "/api/v1/users/u-lee", ``},
		{http.MethodPatch, "/api/v1/admin/roles/watcher", `{"permissions":["hosts:read","hosts:annotate"]}`},
		{http.MethodPost, "/api/v1/admin/roles", `{"slug":"desk","name":"desk","is_global":true,"permissions":["admin:users"]}`},
		{http.MethodPatch, "/api/v1/admin/roles/desk", `{"permissions":["admin:users","admin:roles"]}`},
		{http.MethodPatch, "/api/v1/admin/roles/desk", `{"permissions":["admin:users"]}`},
	} {
		if w := s.do(c.method, c.path, token, c.body); w.Code >= 300 {
			t.Errorf("%s %s %s: %d %s", c.method, c.path, c.body, w.Code, w.Body)
		}
	}
	var out struct {
		Roles []struct {
			Slug       string
			Assignable bool
		}
	}
	s.get(t, "/api/v1/users/roles", token, &out)
	for _, r := range out.Roles {
		if admin := r.Slug == "admin" || r.Slug == "desk"; admin == r.Assignable {
			t.Errorf("a token may give %s: %v", r.Slug, r.Assignable)
		}
	}
}

// A code works once, also where it is needed for two things.
func TestOneCodeForRoleAndPassword(t *testing.T) {
	s := newAccessServer(t)
	session, secret := s.sessionOf(t, s.root.ID), s.giveSecondFactor(t, s.root.ID)
	s.session(t, "lee", "viewer", "", "")
	body := `{"role":"admin","password":"long enough now",` + proof(accountPassword, codeOf(t, secret, 0)) + `}`
	if w := s.do(http.MethodPatch, "/api/v1/users/u-lee", session, body); w.Code != http.StatusOK {
		t.Errorf("%d %s", w.Code, w.Body)
	}
}
