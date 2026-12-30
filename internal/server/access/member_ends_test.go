package access

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
)

// endScene is a project with the lasting admin "boss", and "temp", an admin
// until `until`, who also manages users of the server.
type endScene struct {
	*accessServer
	boss, temp string
	until      time.Time
	members    string // the path
}

func newEndScene(t *testing.T) *endScene {
	t.Helper()
	s := newAccessServer(t)
	s.role(t, "helpdesk", append([]string{"admin:users", "admin:roles"}, permissionsOf(t, s, "operator")...)...)
	e := &endScene{accessServer: s, until: time.Now().Add(2 * time.Hour).UTC().Truncate(time.Second), members: "/api/v1/projects/" + s.here.id + "/members"}
	e.boss = s.session(t, "boss", "viewer", s.here.id, "admin")
	e.temp = s.session(t, "temp", "helpdesk", s.here.id, "admin")
	e.ends(t, "u-temp", e.until)
	return e
}

// ends sets the end of a member behind the back of the server.
func (s *endScene) ends(t *testing.T, id string, at time.Time) {
	t.Helper()
	_, err := s.db.ExecContext(t.Context(), `UPDATE project_members SET ends_at = ? WHERE user_id = ?`, at.UnixMilli(), id)
	must(t, err)
}

func (s *endScene) member(t *testing.T, id string) *storage.Membership {
	t.Helper()
	m, err := s.db.Projects().Member(t.Context(), s.here.id, id)
	must(t, err)
	return m
}

func at(t time.Time) string { return `,"ends_at":"` + t.Format(time.RFC3339) + `"` }

// Whoever has an end gives nothing that lasts longer, on none of the ways.
func TestNobodyOutlivesTheirOwnEnd(t *testing.T) {
	s := newEndScene(t)
	before, after := at(s.until.Add(-time.Hour)), at(s.until.Add(time.Second))
	s.session(t, "lasting", "viewer", s.here.id, "viewer")
	s.session(t, "short", "viewer", s.here.id, "viewer")
	s.ends(t, "u-short", s.until.Add(-time.Hour))
	s.session(t, "new", "viewer", "", "")
	s.role(t, "reader", "projects:read")
	s.session(t, "reads", "viewer", s.here.id, "reader")
	s.role(t, "nothing")
	users, invite := "/api/v1/users", "/api/v1/account-links"
	project := func(rest string) string {
		return `"role":"viewer","projects":[{"project_id":"` + s.here.id + `","role":"viewer"` + rest + `}]}`
	}
	for _, c := range []struct {
		name, method, path, body string
		want                     int
	}{
		{"add for ever", "POST", s.members, `{"username":"new","role":"viewer"}`, 403},
		{"add for longer", "POST", s.members, `{"username":"new","role":"viewer"` + after + `}`, 403},
		{"add for ever without a permission", "POST", s.members, `{"username":"new","role":"nothing"}`, 403},
		{"add until then", "POST", s.members, `{"username":"new","role":"viewer"` + at(s.until) + `}`, 204},
		{"own end away", "POST", s.members, `{"user_id":"u-temp","role":"admin","no_end":true}`, 403},
		{"own end later", "POST", s.members, `{"user_id":"u-temp","role":"admin"` + after + `}`, 403},
		{"role of a lasting member", "POST", s.members, `{"user_id":"u-lasting","role":"operator"}`, 403},
		{"end for a lasting member", "POST", s.members, `{"user_id":"u-lasting","role":"viewer"` + before + `}`, 403},
		{"remove a lasting member", "DELETE", s.members + "/u-lasting", "", 403},
		{"role of one who ends before", "POST", s.members, `{"user_id":"u-short","role":"operator"}`, 204},
		{"password of a lasting member", "PATCH", users + "/u-lasting", `{"password":"another password"}`, 403},
		{"password link for them", "POST", users + "/u-lasting/password-link", "", 403},
		{"delete them", "DELETE", users + "/u-lasting", "", 403},
		{"password of one who ends before", "PATCH", users + "/u-short", `{"password":"another password"}`, 200},
		{"new user for ever", "POST", users, `{"username":"a1","password":"long enough now",` + project(""), 403},
		{"new user until then", "POST", users, `{"username":"a2","password":"long enough now",` + project(before), 201},
		{"invite for ever", "POST", invite, `{"recipient":"a3",` + project(""), 403},
		{"invite until then", "POST", invite, `{"recipient":"a4",` + project(before), 201},
		{"a role that a member has", "PATCH", "/api/v1/admin/roles/reader", `{"permissions":["projects:read","hosts:read"]}`, 403},
		{"own end earlier", "POST", s.members, `{"user_id":"u-temp","role":"admin"` + before + `}`, 204},
	} {
		if w := s.do(c.method, c.path, s.temp, c.body); w.Code != c.want {
			t.Errorf("%s: %d, want %d: %s", c.name, w.Code, c.want, w.Body)
		} else if c.want == 403 && !strings.Contains(w.Body.String(), "your own access to this project ends before that") {
			t.Errorf("%s: refused for another reason: %s", c.name, w.Body)
		}
	}
	// Without the end, the same user may edit the role.
	s.ends(t, "u-temp", time.UnixMilli(0))
	if w := s.do("PATCH", "/api/v1/admin/roles/reader", s.temp, `{"permissions":["projects:read","hosts:read"]}`); w.Code != http.StatusOK {
		t.Errorf("edit a role without an end: %d %s", w.Code, w.Body)
	}
}

// At the end everything is refused, with or without the leader. Then the row
// goes, once, and the activity log says so.
func TestAccessEndsByItself(t *testing.T) {
	s := newEndScene(t)
	pat := s.token(t, "u-temp", "projects:read")
	project := "/api/v1/projects/" + s.here.id
	for name, token := range map[string]string{"session": s.temp, "token": pat} {
		if w := s.do("GET", project, token, ""); w.Code != http.StatusOK {
			t.Fatalf("%s before the end: %d %s", name, w.Code, w.Body)
		}
	}
	// A change of the role alone keeps the end; no_end takes it away.
	if w := s.do("POST", s.members, s.boss, `{"user_id":"u-temp","role":"operator"}`); w.Code != http.StatusNoContent || !s.member(t, "u-temp").EndsAt.Equal(s.until) {
		t.Errorf("the role alone: %d %s, ends %s", w.Code, w.Body, s.member(t, "u-temp").EndsAt)
	}
	if w := s.do("POST", s.members, s.boss, `{"user_id":"u-temp","role":"admin","no_end":true}`); w.Code != http.StatusNoContent || !s.member(t, "u-temp").EndsAt.IsZero() {
		t.Errorf("no_end: %d %s", w.Code, w.Body)
	}
	if w := s.do("POST", s.members, s.boss, `{"user_id":"u-temp","role":"admin"`+at(time.Now().Add(-time.Minute))+`}`); w.Code != http.StatusBadRequest {
		t.Errorf("an end in the past: %d %s", w.Code, w.Body)
	}
	s.ends(t, "u-temp", time.Now().Add(-time.Second))
	for name, token := range map[string]string{"session": s.temp, "token": pat} {
		if w := s.do("GET", project, token, ""); w.Code != http.StatusForbidden {
			t.Errorf("%s after the end: %d %s", name, w.Code, w.Body)
		}
	}
	if w := s.do("GET", "/api/v1/projects", s.temp, ""); strings.Contains(w.Body.String(), s.here.id) {
		t.Errorf("the project is still listed: %s", w.Body)
	}
	ops := operations.New(operations.Deps{DB: s.db})
	must(t, ops.ClearEndedMembers(t.Context()))
	must(t, ops.ClearEndedMembers(t.Context()))
	if log := s.activities(t); strings.Count(log, "project.member_end success") != 1 {
		t.Errorf("the activity log:\n%s", log)
	}
}

// A project keeps an admin without an end, so nothing is left to decide at the
// end of one.
func TestLastingAdminStays(t *testing.T) {
	s := newEndScene(t)
	root := s.sessionOf(t, s.root.ID)
	_, err := s.db.ExecContext(t.Context(), `UPDATE project_members SET role = 'viewer' WHERE user_id LIKE 'u-author-%'`)
	must(t, err)
	s.session(t, "new", "viewer", "", "")
	there := "/api/v1/projects/" + s.there.id + "/members"
	soon := at(s.until)
	for name, c := range map[string]struct{ method, path, as, body string }{
		"an end for the last one":     {"POST", s.members, s.boss, `{"user_id":"u-boss","role":"admin"` + soon + `}`},
		"the last one leaves":         {"DELETE", s.members + "/u-boss", s.boss, ""},
		"the last one is deleted":     {"DELETE", "/api/v1/users/u-boss", root, ""},
		"an end where no other lasts": {"POST", there, root, `{"username":"new","role":"admin"` + soon + `}`},
		"a new user where none lasts": {"POST", "/api/v1/users", root, `{"username":"x","password":"long enough now","role":"viewer","projects":[{"project_id":"` + s.there.id + `","role":"admin"` + soon + `}]}`},
	} {
		if w := s.do(c.method, c.path, c.as, c.body); w.Code != http.StatusConflict {
			t.Errorf("%s: %d %s", name, w.Code, w.Body)
		}
	}
	if w := s.do("POST", there, root, `{"username":"new","role":"operator"`+soon+`}`); w.Code != http.StatusNoContent {
		t.Errorf("no admin: %d %s", w.Code, w.Body)
	}
}

// While an older server runs, which would ignore it, no end can be set.
func TestNoEndDuringAnUpgrade(t *testing.T) {
	s := newEndScene(t)
	s.session(t, "new", "viewer", "", "")
	s.db.SetFormatGate(func(_ context.Context, f string) bool { return f != storage.FormatMemberEnds })
	if w := s.do("POST", s.members, s.boss, `{"username":"new","role":"viewer"`+at(s.until)+`}`); w.Code != http.StatusConflict {
		t.Errorf("%d %s", w.Code, w.Body)
	}
	if w := s.do("POST", s.members, s.boss, `{"username":"new","role":"viewer"}`); w.Code != http.StatusNoContent {
		t.Errorf("without an end: %d %s", w.Code, w.Body)
	}
}

// An invitation gives its end, and is refused once that has passed or its
// maker's own end has moved before it.
func TestInvitationWithAnEnd(t *testing.T) {
	for name, c := range map[string]struct {
		then func(t *testing.T, s *endScene)
		want int
	}{
		"in time": {func(*testing.T, *endScene) {}, http.StatusCreated},
		"the maker ends earlier now": {func(t *testing.T, s *endScene) {
			s.ends(t, "u-temp", s.until.Add(-90*time.Minute))
		}, http.StatusNotFound},
		"the end has passed": {func(t *testing.T, s *endScene) {
			_, err := s.db.ExecContext(t.Context(), `UPDATE account_links SET projects = REPLACE(projects, ?, '2020-01-01T00:00:00Z')`, s.until.Add(-time.Hour).Format(time.RFC3339))
			must(t, err)
		}, http.StatusNotFound},
	} {
		t.Run(name, func(t *testing.T) {
			s := newEndScene(t)
			links := &linkScene{s.accessServer, s.temp}
			end := s.until.Add(-time.Hour)
			secret := links.made(t, s.temp, "/account-links", `{"recipient":"Ann","role":"viewer","projects":[{"project_id":"`+s.here.id+`","role":"operator"`+at(end)+`}]}`)
			c.then(t, s)
			if code, msg := links.use("/account", secret, ann); code != c.want {
				t.Fatalf("%d %s", code, msg)
			}
			if c.want != http.StatusCreated {
				return
			}
			u, err := s.db.Users().GetByUsername(t.Context(), "ann")
			must(t, err)
			if m := s.member(t, u.ID); m.Role != user.RoleOperator || !m.EndsAt.Equal(end) {
				t.Errorf("%+v, want until %s", m, end)
			}
		})
	}
}

// The first and the last moment that a request can name are no way to an
// access for ever, or to a list that cannot be answered.
func TestEndsAtTheLimitsOfTime(t *testing.T) {
	s := newEndScene(t)
	s.session(t, "new", "viewer", "", "")
	root := s.sessionOf(t, s.root.ID)
	for _, end := range []string{"0001-01-01T00:00:00Z", "9999-12-31T23:59:59-01:00"} {
		role := `"role":"viewer","ends_at":"` + end + `"`
		if w := s.do("POST", s.members, s.boss, `{"user_id":"u-new",`+role+`}`); w.Code != http.StatusBadRequest {
			t.Errorf("a member until %s: %d %s", end, w.Code, w.Body)
		}
		invitation := `{"recipient":"Ann","role":"viewer","projects":[{"project_id":"` + s.here.id + `",` + role + `}]}`
		if w := s.do("POST", "/api/v1/account-links", root, invitation); w.Code != http.StatusBadRequest {
			t.Errorf("an invitation until %s: %d %s", end, w.Code, w.Body)
		}
	}
}
