package access

import (
	"net/http"
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
)

// shownMember is a member as an answer has them.
type shownMember struct {
	UserID   string   `json:"user_id"`
	Limited  bool     `json:"limited"`
	HostTags []string `json:"host_tags"`
}

func (s *endScene) shown(t *testing.T, token, userID string) string {
	t.Helper()
	var out struct{ Members []shownMember }
	s.get(t, s.members, token, &out)
	for _, m := range out.Members {
		if m.UserID != userID {
			continue
		}
		if m.Limited && len(m.HostTags) == 0 {
			return "some"
		}
		return strings.Join(m.HostTags, " ")
	}
	t.Fatalf("%s is not in the list", userID)
	return ""
}

// A member's hosts are set, kept by every other change and taken away.
func TestChooseTheHostsOfAMember(t *testing.T) {
	s := newEndScene(t)
	s.session(t, "ann", "viewer", "", "")
	many := `"a` + strings.Repeat(`","a`, 20) + `"`
	for _, c := range []struct {
		name, body string
		code       int
		want       string
	}{
		{"a new member", `"role":"viewer","host_tags":["role=web","env="," role=web"]`, 204, "env role=web"},
		{"another role", `"role":"operator"`, 204, "env role=web"},
		{"an end", `"role":"operator"` + at(s.until), 204, "env role=web"},
		{"no tags", `"role":"operator","host_tags":[]`, 400, "env role=web"},
		{"both", `"role":"operator","host_tags":["env"],"all_hosts":true`, 400, "env role=web"},
		{"an empty tag", `"role":"operator","host_tags":["env",""]`, 400, "env role=web"},
		{"a tag without a key", `"role":"operator","host_tags":["=web"]`, 400, "env role=web"},
		{"two values", `"role":"operator","host_tags":["env=a","env=b"]`, 400, "env role=web"},
		{"too many", `"role":"operator","host_tags":[` + many + `]`, 400, "env role=web"},
		{"other tags", `"role":"operator","host_tags":["env=prod"]`, 204, "env=prod"},
		{"every host", `"role":"operator","all_hosts":true`, 204, ""},
		{"another role again", `"role":"viewer"`, 204, ""},
	} {
		w := s.do("POST", s.members, s.boss, `{"user_id":"u-ann",`+c.body+`}`)
		if w.Code != c.code {
			t.Errorf("%s: %d, want %d: %s", c.name, w.Code, c.code, w.Body)
		}
		if got := s.shown(t, s.boss, "u-ann"); got != c.want {
			t.Errorf("%s: sees %q, want %q", c.name, got, c.want)
		}
	}
}

// Whoever sees only some hosts learns that others do too, but not by which
// tags, and gives nobody a role.
func TestTagsInTheLimitsOfOthers(t *testing.T) {
	s := newEndScene(t)
	li := s.session(t, "li", "viewer", "", "")
	ann := s.session(t, "ann", "viewer", "", "")
	for _, m := range []string{`"u-li","role":"admin","host_tags":["role=web"]`, `"u-ann","role":"viewer","host_tags":["env=secret"]`} {
		if w := s.do("POST", s.members, s.boss, `{"user_id":`+m+`}`); w.Code != http.StatusNoContent {
			t.Fatalf("%d %s", w.Code, w.Body)
		}
	}
	if own, other := s.shown(t, li, "u-li"), s.shown(t, li, "u-ann"); own != "role=web" || other != "some" {
		t.Errorf("Li sees %q of theirs and %q of Ann", own, other)
	}
	for name, body := range map[string]string{
		"all hosts for themselves": `{"user_id":"u-li","role":"admin","all_hosts":true}`,
		"the same for another":     `{"user_id":"u-ann","role":"viewer","host_tags":["role=web"]}`,
	} {
		if w := s.do("POST", s.members, li, body); w.Code != http.StatusForbidden {
			t.Errorf("%s: %d %s", name, w.Code, w.Body)
		}
	}

	access := func(token, project string) string {
		var out struct {
			HostTags []string `json:"host_tags"`
		}
		s.get(t, "/api/v1/account/access?project="+project, token, &out)
		return strings.Join(out.HostTags, " ")
	}
	if got := access(ann, s.here.id); got != "env=secret" {
		t.Errorf("Ann's own access says %q", got)
	}
	if got := access(s.boss, s.here.id) + access(ann, s.there.id) + access(ann, "nope"); got != "" {
		t.Errorf("a limit where none is: %q", got)
	}
}

// A project keeps an admin who sees every host.
func TestTheLastAdminSeesEveryHost(t *testing.T) {
	s := newLimitScene(t, true)
	members := "/api/v1/projects/" + s.here.id + "/members"
	root := s.sessionOf(t, s.root.ID)
	for _, body := range []string{`"u-new","role":"admin"`, `"u-new","role":"admin","host_tags":["role=web"]`} {
		if _, err := s.db.Users().GetByID(t.Context(), "u-new"); err != nil {
			s.session(t, "new", "viewer", "", "")
			// Li alone is an admin now.
			_, err := s.db.ExecContext(t.Context(), `DELETE FROM project_members WHERE project_id = ? AND role = 'admin' AND user_id <> 'u-li'`, s.here.id)
			must(t, err)
			if w := s.do("POST", members, root, `{"user_id":"u-new","role":"admin","host_tags":["role=web"]}`); w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "not limited to chosen hosts") {
				t.Errorf("only admins with a limit: %d %s", w.Code, w.Body)
			}
		}
		want := http.StatusNoContent
		if strings.Contains(body, "host_tags") {
			want = http.StatusConflict
		}
		if w := s.do("POST", members, root, `{"user_id":`+body+`}`); w.Code != want {
			t.Errorf("%s: %d, want %d: %s", body, w.Code, want, w.Body)
		}
	}
}

// New users and invitations come with their hosts, and tell of them.
func TestNewUsersWithChosenHosts(t *testing.T) {
	s := newEndScene(t)
	root := s.sessionOf(t, s.root.ID)
	role := `"role":"viewer","projects":[{"project_id":"` + s.here.id + `","role":"operator","host_tags":["role=web"]}]}`
	if w := s.do("POST", "/api/v1/users", root, `{"username":"new","password":"long enough now",`+role); w.Code != http.StatusCreated {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	links := &linkScene{s.accessServer, root}
	secret := links.made(t, root, "/account-links", `{"recipient":"Ann","role":"viewer",`+strings.TrimPrefix(role, `"role":"viewer",`))
	if w := s.do("POST", "/api/v1/auth/link", "", `{"secret":"`+secret+`"}`); !strings.Contains(w.Body.String(), `"host_tags":["role=web"]`) {
		t.Errorf("the invitation says %s", w.Body)
	}
	if code, msg := links.use("/account", secret, ann); code != http.StatusCreated {
		t.Fatalf("%d %s", code, msg)
	}
	for _, name := range []string{"new", "ann"} {
		u, err := s.db.Users().GetByUsername(t.Context(), name)
		must(t, err)
		if m := s.member(t, u.ID); m.Role != user.RoleOperator || (storage.HostLimit{"role=web"}).Within(m.Hosts) != true || len(m.Hosts) != 1 {
			t.Errorf("%s: %+v", name, m)
		}
	}
	for _, path := range []string{"/api/v1/users", "/api/v1/account-links"} {
		if w := s.do("GET", path, root, ""); path == "/api/v1/users" && strings.Count(w.Body.String(), `"host_tags":["role=web"]`) != 2 {
			t.Errorf("%s: %s", path, w.Body)
		}
	}
}
