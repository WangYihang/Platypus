package access

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/user"
)

const deadLink = "this link does not work: it was used, taken back or is too old. Ask for a new one"

// linkScene is a server where the user "maker" (admin:users, and the admin of
// the project here) makes links.
type linkScene struct {
	*accessServer
	maker string
}

func newLinkScene(t *testing.T) *linkScene {
	t.Helper()
	s := newAccessServer(t)
	s.role(t, "helpdesk", append([]string{"admin:users"}, permissionsOf(t, s, "operator")...)...)
	return &linkScene{s, s.session(t, "maker", "helpdesk", s.here.id, "admin")}
}

func permissionsOf(t *testing.T, s *accessServer, role string) []string {
	t.Helper()
	r, err := s.db.Roles().Get(t.Context(), role)
	must(t, err)
	return r.Permissions
}

// made is the secret of a link made as the caller.
func (s *linkScene) made(t *testing.T, as, path, body string) string {
	t.Helper()
	w := s.do(http.MethodPost, "/api/v1"+path, as, body)
	var out struct{ Secret string }
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	if w.Code != http.StatusCreated || out.Secret == "" {
		t.Fatalf("%s: %d %s", path, w.Code, w.Body)
	}
	return out.Secret
}

func (s *linkScene) invite(t *testing.T, as, role string) string {
	t.Helper()
	return s.made(t, as, "/account-links", `{"recipient":"Ann","role":"`+role+`","projects":[{"project_id":"`+s.here.id+`","role":"operator"}]}`)
}

// use is the answer to a public call about a link: the status and the error.
func (s *linkScene) use(path, secret, rest string) (int, string) {
	w := s.do(http.MethodPost, "/api/v1/auth/link"+path, "", `{"secret":"`+secret+`"`+rest+`}`)
	var out struct{ Error string }
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out.Error
}

const ann = `,"username":"ann","password":"chosen by ann"`

func TestInvitationMakesTheAccount(t *testing.T) {
	s := newLinkScene(t)
	secret := s.invite(t, s.maker, "viewer")
	w := s.do(http.MethodPost, "/api/v1/auth/link", "", `{"secret":"`+secret+`"}`)
	for _, want := range []string{`"kind":"invitation"`, `"made_by":"maker"`, `"role":"viewer"`, `"role":"operator"`} {
		if !strings.Contains(w.Body.String(), want) {
			t.Errorf("no %s in %s", want, w.Body)
		}
	}
	// A name or password that will not do leaves the link as it was.
	if code, _ := s.use("/account", secret, `,"username":"root","password":"chosen by ann"`); code != http.StatusConflict {
		t.Errorf("a taken name: %d", code)
	}
	if code, _ := s.use("/account", secret, `,"username":"ann","password":"short"`); code != http.StatusBadRequest {
		t.Errorf("a short password: %d", code)
	}
	// It is no link for a password.
	if code, _ := s.use("/password", secret, `,"password":"chosen by ann"`); code != http.StatusNotFound {
		t.Errorf("as a link for a password: %d", code)
	}
	if code, msg := s.use("/account", secret, ann); code != http.StatusCreated {
		t.Fatalf("%d %s", code, msg)
	}
	if code, msg := s.use("/account", secret, `,"username":"bob","password":"chosen by bob"`); code != http.StatusNotFound || msg != deadLink {
		t.Errorf("again: %d %s", code, msg)
	}
	u, err := s.db.Users().GetByUsername(t.Context(), "ann")
	must(t, err)
	role, err := s.db.Projects().MemberRole(t.Context(), s.here.id, u.ID)
	must(t, err)
	if u.Role != "viewer" || role != "operator" {
		t.Errorf("roles %s and %s", u.Role, role)
	}
	if w := s.do(http.MethodPost, "/api/v1/auth/login", "", `{"username":"ann","password":"chosen by ann"}`); w.Code != http.StatusOK {
		t.Errorf("login: %d %s", w.Code, w.Body)
	}
	log := s.activities(t)
	for _, want := range []string{"user.invite success", "user.create success", "project.member_add success", `"link_by":"u-maker"`} {
		if !strings.Contains(log, want) {
			t.Errorf("the activity log has no %q:\n%s", want, log)
		}
	}
}

// Two requests at the same time make one account.
func TestLinkWorksOnce(t *testing.T) {
	s := newLinkScene(t)
	secret := s.invite(t, s.maker, "viewer")
	codes := make([]int, 4)
	var all sync.WaitGroup
	for i := range codes {
		all.Go(func() {
			codes[i], _ = s.use("/account", secret, `,"username":"ann`+string(rune('a'+i))+`","password":"chosen by ann"`)
		})
	}
	all.Wait()
	slices.Sort(codes)
	if codes[0] != http.StatusCreated || codes[1] < 400 {
		t.Errorf("answers %v", codes)
	}
}

// What the maker may give is asked again when the link is used, and the list
// says why it would be refused.
func TestLinkGivesNoMoreThanItsMaker(t *testing.T) {
	setRole := func(id string, role user.Role) func(*testing.T, *linkScene) {
		return func(t *testing.T, s *linkScene) {
			_, err := s.db.ExecContext(t.Context(), `UPDATE users SET role = ? WHERE id = ?`, role, id)
			must(t, err)
		}
	}
	for name, c := range map[string]struct {
		then func(*testing.T, *linkScene)
		why  string // "" when the link is gone
	}{
		"the maker is no longer one who invites": {setRole("u-maker", "viewer"), "maker"},
		"the maker lost the project": {func(t *testing.T, s *linkScene) {
			must(t, s.db.Projects().RemoveMember(t.Context(), s.here.id, "u-maker"))
		}, "maker"},
		"the maker is gone": {func(t *testing.T, s *linkScene) {
			must(t, s.db.Users().Delete(t.Context(), "u-maker"))
		}, ""},
		"the password of the maker was reset": {func(t *testing.T, s *linkScene) {
			if w := s.do(http.MethodPatch, "/api/v1/users/u-maker", s.sessionOf(t, s.root.ID), `{"password":"a new password",`+proof(accountPassword, "")+`}`); w.Code != http.StatusOK {
				t.Fatalf("%d %s", w.Code, w.Body)
			}
		}, ""},
		"the role is one of an administrator now": {func(t *testing.T, s *linkScene) {
			body := `{"permissions":["admin:users"],` + proof(accountPassword, "") + `}`
			if w := s.do(http.MethodPatch, "/api/v1/admin/roles/desk", s.sessionOf(t, s.root.ID), body); w.Code != http.StatusOK {
				t.Fatalf("%d %s", w.Code, w.Body)
			}
		}, "changed"},
		"the link was taken back": {func(t *testing.T, s *linkScene) {
			links := s.links(t)
			if w := s.do(http.MethodDelete, "/api/v1/account-links/"+links[0].ID, s.maker, ""); w.Code != http.StatusNoContent {
				t.Fatalf("%d %s", w.Code, w.Body)
			}
		}, ""},
		"the link is too old": {func(t *testing.T, s *linkScene) {
			_, err := s.db.ExecContext(t.Context(), `UPDATE account_links SET expires_at = ?`, time.Now().Add(-time.Second).UnixMilli())
			must(t, err)
		}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			s := newLinkScene(t)
			s.role(t, "desk", "hosts:read")
			secret := s.invite(t, s.maker, "desk")
			c.then(t, s)
			for _, path := range []string{"", "/account"} {
				if code, msg := s.use(path, secret, ann); code != http.StatusNotFound || msg != deadLink {
					t.Errorf("%q: %d %s", path, code, msg)
				}
			}
			why := ""
			if links := s.links(t); len(links) > 0 {
				why = links[0].Refused
			}
			if why != c.why {
				t.Errorf("the list says %q, want %q", why, c.why)
			}
		})
	}
}

type listedLink struct{ ID, Refused string }

func (s *linkScene) links(t *testing.T) []listedLink {
	t.Helper()
	var out struct{ Links []listedLink }
	s.get(t, "/api/v1/account-links", s.sessionOf(t, s.root.ID), &out)
	return out.Links
}

func TestInvitationsNobodyMayMake(t *testing.T) {
	s := newLinkScene(t)
	for name, c := range map[string]struct {
		as, body string
		want     int
	}{
		"an administrator":               {s.sessionOf(t, s.root.ID), `{"recipient":"Ann","role":"admin"}`, http.StatusBadRequest},
		"a role above the caller's":      {s.maker, `{"recipient":"Ann","role":"admin"}`, http.StatusForbidden},
		"a project of somebody else":     {s.maker, `{"recipient":"Ann","role":"viewer","projects":[{"project_id":"` + s.there.id + `","role":"viewer"}]}`, http.StatusForbidden},
		"for nobody":                     {s.maker, `{"recipient":" ","role":"viewer"}`, http.StatusBadRequest},
		"a token without the permission": {s.token(t, "u-maker", "hosts:read"), `{"recipient":"Ann","role":"viewer"}`, http.StatusForbidden},
	} {
		if w := s.do(http.MethodPost, "/api/v1/account-links", c.as, c.body); w.Code != c.want {
			t.Errorf("%s: %d %s", name, w.Code, w.Body)
		}
	}
	if links := s.links(t); len(links) != 0 {
		t.Errorf("made %v", links)
	}
}

// An invitation of a token ends with the token.
func TestInvitationOfAToken(t *testing.T) {
	s := newLinkScene(t)
	token := s.token(t, "u-maker", s.permissions(t)...)
	secret := s.invite(t, token, "viewer")
	if code, msg := s.use("", secret, ""); code != http.StatusOK {
		t.Fatalf("%d %s", code, msg)
	}
	if w := s.do(http.MethodDelete, "/api/v1/account/pat/"+tokenIDOf(t, token), s.maker, ""); w.Code >= 300 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	if code, _ := s.use("/account", secret, ann); code != http.StatusNotFound {
		t.Errorf("after the token was revoked: %d", code)
	}
}

// A link sets the password and nothing else: the code is still asked for.
func TestPasswordLink(t *testing.T) {
	s := newLinkScene(t)
	li := newFactorUserOn(t, s.accessServer)
	li.turnOn()
	path := "/users/" + li.id() + "/password-link"
	first := s.made(t, s.maker, path, "")
	secret := s.made(t, s.maker, path, "")
	if code, _ := s.use("/password", first, `,"password":"chosen by li"`); code != http.StatusNotFound {
		t.Errorf("the one before works: %d", code)
	}
	if a := li.login(""); a.Code != "second_factor_required" {
		t.Errorf("a link changed something before it was used: %+v", a)
	}
	if code, msg := s.use("/password", secret, `,"password":"chosen by li"`); code != http.StatusOK {
		t.Fatalf("%d %s", code, msg)
	}
	if w := s.do(http.MethodGet, "/api/v1/info", li.session, ""); w.Code != http.StatusUnauthorized {
		t.Errorf("the old session works: %d", w.Code)
	}
	li.pw, li.name = "chosen by li", "li"
	if a := li.login(""); a.Code != "second_factor_required" {
		t.Errorf("without the code: %+v", a)
	}
	li.forget()
	if a := li.login(li.code(0)); a.Status != http.StatusOK {
		t.Errorf("with the code: %+v", a)
	}
	if code, _ := s.use("/password", secret, `,"password":"chosen again"`); code != http.StatusNotFound {
		t.Errorf("again: %d", code)
	}
}

// A user who became an administrator needs a link that was confirmed.
func TestPasswordLinkOfANewAdministrator(t *testing.T) {
	s := newLinkScene(t)
	s.session(t, "lee", "viewer", "", "")
	root := s.sessionOf(t, s.root.ID)
	secret := s.made(t, root, "/users/u-lee/password-link", "")
	if w := s.do(http.MethodPatch, "/api/v1/users/u-lee", root, `{"role":"admin",`+proof(accountPassword, "")+`}`); w.Code != http.StatusOK {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	if code, _ := s.use("/password", secret, `,"password":"chosen by lee"`); code != http.StatusNotFound {
		t.Errorf("unconfirmed: %d", code)
	}
	secret = s.made(t, root, "/users/u-lee/password-link", `{`+proof(accountPassword, "")+`}`)
	if code, msg := s.use("/password", secret, `,"password":"chosen by lee"`); code != http.StatusOK {
		t.Errorf("confirmed: %d %s", code, msg)
	}
	if w := s.do(http.MethodPost, "/api/v1/users/u-root/password-link", root, `{`+proof(accountPassword, "")+`}`); w.Code != http.StatusConflict {
		t.Errorf("for oneself: %d", w.Code)
	}
}

// Whoever guesses links has to wait, and leaves few rows.
func TestGuessingLinksIsLimited(t *testing.T) {
	s := newLinkScene(t)
	secret := s.invite(t, s.maker, "viewer")
	last := 0
	for range 8 {
		last, _ = s.use("", secret[:len(secret)-3]+"AAA", "")
	}
	if last != http.StatusTooManyRequests {
		t.Errorf("answer %d", last)
	}
	if w := s.from("198.51.100.7:1", http.MethodPost, "/api/v1/auth/link", "", `{"secret":"`+secret+`"}`); w.Code != http.StatusOK {
		t.Errorf("from elsewhere: %d", w.Code)
	}
}

// A request that was let in before a reset ended its session makes no link
// after the reset deleted them.
func TestNoLinkFromASessionThatEnded(t *testing.T) {
	s := newLinkScene(t)
	s.session(t, "lee", "viewer", "", "")
	s.invite(t, s.maker, "viewer") // the server remembers the session for a while
	_, err := s.db.AuthTokens().RevokeAllSessionsForUser(t.Context(), "u-maker", "", "reset", time.Now())
	must(t, err)
	_, err = s.db.AuthTokens().RevokeAllPATsForUser(t.Context(), "u-maker", "", "reset", time.Now())
	must(t, err)
	for path, body := range map[string]string{"/account-links": `{"recipient":"Ann","role":"viewer"}`, "/users/u-lee/password-link": ""} {
		if w := s.do(http.MethodPost, "/api/v1"+path, s.maker, body); w.Code != http.StatusUnauthorized || !strings.Contains(w.Body.String(), "you were signed out") {
			t.Errorf("%s: %d %s", path, w.Code, w.Body)
		}
	}
	if links := s.links(t); len(links) != 0 {
		t.Errorf("links after the reset: %v", links)
	}
}

// A name that differs only in case would pass for that of somebody else.
func TestNewNameInAnotherCase(t *testing.T) {
	s := newLinkScene(t)
	s.session(t, "Élodie", "viewer", "", "")
	root := s.sessionOf(t, s.root.ID)
	secret := s.invite(t, s.maker, "viewer")
	for _, name := range []string{"MAKER", "éLODIE"} {
		if w := s.do(http.MethodPost, "/api/v1/users", root, `{"username":"`+name+`","password":"long enough now","role":"viewer"}`); w.Code != http.StatusConflict {
			t.Errorf("a new user %s: %d %s", name, w.Code, w.Body)
		}
		if code, msg := s.use("/account", secret, `,"username":"`+name+`","password":"long enough now"`); code != http.StatusConflict {
			t.Errorf("joining as %s: %d %s", name, code, msg)
		}
	}
}

// The list says who joined with a link and who made it, also when that user is gone.
func TestListSaysWhoJoinedByALink(t *testing.T) {
	s := newLinkScene(t)
	root := s.sessionOf(t, s.root.ID)
	if code, msg := s.use("/account", s.invite(t, s.maker, "viewer"), ann); code >= 300 {
		t.Fatalf("%d %s", code, msg)
	}
	joined := func() map[string]string {
		var out struct {
			Users []struct {
				Username     string
				JoinedByLink *struct {
					MadeBy string `json:"made_by"`
				} `json:"joined_by_link"`
			}
		}
		must(t, json.Unmarshal(s.do(http.MethodGet, "/api/v1/users", root, "").Body.Bytes(), &out))
		by := map[string]string{}
		for _, u := range out.Users {
			if u.JoinedByLink != nil {
				by[u.Username] = u.JoinedByLink.MadeBy
			}
		}
		return by
	}
	if by := joined(); len(by) != 1 || by["ann"] != "maker" {
		t.Errorf("joined by a link: %v", by)
	}
	must(t, s.db.Users().Delete(t.Context(), "u-maker"))
	if made := joined()["ann"]; !strings.HasPrefix(made, "maker (deleted ") {
		t.Errorf("after the maker is gone: %q", made)
	}
}
