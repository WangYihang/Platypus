package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/activity"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/storage/storagetest"
	"github.com/WangYihang/Platypus/internal/user"
)

// projectAccess is userChecks with a second project "q" and the custom
// project roles "Ops" (a shell) and "boss" (the project's settings, no
// more), which the caller "chief" has in project p.
type projectAccess struct {
	*userChecks
	p, q string
}

func newProjectAccess(t *testing.T, db *storage.DB) *projectAccess {
	t.Helper()
	e := &projectAccess{userChecks: newUserChecks(t, db)}
	ctx := context.Background()
	root, err := db.Users().GetByID(ctx, "u-root")
	if err != nil {
		t.Fatal(err)
	}
	projects, err := db.Projects().List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	e.p, e.q = projects[0].ID, seedProjectForAPITest(t, db, "q", root).ID
	now := time.Now().UTC()
	for slug, perms := range map[string][]string{
		"Ops":  {"projects:read", "hosts:read", "hosts:exec"},
		"boss": {"projects:read", "projects:settings"},
	} {
		if err := db.Roles().Create(ctx, &storage.Role{Slug: slug, Name: slug, Description: "about " + slug, IsProject: true, CreatedAt: now, UpdatedAt: now}, perms); err != nil {
			t.Fatal(err)
		}
	}
	chief := seedUserForAPITest(t, db, "chief", user.RoleViewer)
	if err := db.Projects().AddMember(ctx, e.p, chief.ID, "boss"); err != nil {
		t.Fatal(err)
	}
	e.tokens["chief"] = mintSessionForTest(t, db, chief)
	return e
}

func (e *projectAccess) role(t *testing.T, project, userID string) string {
	t.Helper()
	r, err := e.db.Projects().MemberRole(context.Background(), project, userID)
	if err != nil {
		return ""
	}
	return string(r)
}

func onProjectAccess(t *testing.T, test func(*testing.T, *projectAccess)) {
	t.Helper()
	onEachBackend(t, func(t *testing.T, db *storage.DB) { test(t, newProjectAccess(t, db)) })
}

func TestAddMemberByName(t *testing.T) {
	onProjectAccess(t, func(t *testing.T, e *projectAccess) {
		members := "/api/v1/projects/" + e.p + "/members"
		const nobody = `{"error":"No user was added. Check the name with a server admin."}`
		e.check(t, []routeCase{
			{role: "lead", method: "POST", path: members, body: `{"username":"plain","role":"viewer"}`, status: http.StatusNoContent},
			// By name only adds: it never changes a role.
			{role: "lead", method: "POST", path: members, body: `{"username":"plain","role":"operator"}`, status: http.StatusConflict},
			// A name no user has, another spelling and the built-in user are
			// answered alike.
			{role: "lead", method: "POST", path: members, body: `{"username":"nobody","role":"viewer"}`, status: http.StatusBadRequest, want: nobody},
			{role: "lead", method: "POST", path: members, body: `{"username":"MGR","role":"viewer"}`, status: http.StatusBadRequest, want: nobody},
			{role: "lead", method: "POST", path: members, body: `{"username":"system","role":"viewer"}`, status: http.StatusBadRequest, want: nobody},
			{role: "lead", method: "POST", path: members, body: `{"username":"mgr","user_id":"u-mgr","role":"viewer"}`, status: http.StatusBadRequest},
			{role: "lead", method: "POST", path: members, body: `{"role":"viewer"}`, status: http.StatusBadRequest},
			{role: "lead", method: "POST", path: members, body: `{"user_id":"u-none","role":"viewer"}`, status: http.StatusNotFound},
			// Who may not add members learns nothing about a name.
			{role: "manager", method: "POST", path: members, body: `{"username":"plain","role":"viewer"}`, status: http.StatusForbidden, want: deniedProjectRole},
			{role: "manager", method: "POST", path: members, body: `{"username":"nobody","role":"viewer"}`, status: http.StatusForbidden, want: deniedProjectRole},
			{role: "lead", method: "GET", path: "/api/v1/users", status: http.StatusForbidden},
		})
		if got := e.role(t, e.p, "u-plain"); got != "viewer" {
			t.Fatalf("plain has role %q", got)
		}
	})
}

// Hits and misses are counted alike; adding by id is not limited.
func TestAddMemberByNameIsLimited(t *testing.T) {
	onProjectAccess(t, func(t *testing.T, e *projectAccess) {
		members := "/api/v1/projects/" + e.p + "/members"
		var cases []routeCase
		for i := range memberNameRateConfig.burst - 1 {
			cases = append(cases, routeCase{role: "lead", method: "POST", path: members,
				body: fmt.Sprintf(`{"username":"n%d","role":"viewer"}`, i), status: http.StatusBadRequest})
		}
		e.check(t, append(cases,
			routeCase{role: "lead", method: "POST", path: members, body: `{"username":"plain","role":"viewer"}`, status: http.StatusNoContent},
			routeCase{role: "lead", method: "POST", path: members, body: `{"username":"mgr","role":"viewer"}`, status: http.StatusTooManyRequests},
			routeCase{role: "lead", method: "POST", path: members, body: `{"username":"n0","role":"viewer"}`, status: http.StatusTooManyRequests},
			routeCase{role: "lead", method: "POST", path: members, body: `{"user_id":"u-mgr","role":"viewer"}`, status: http.StatusNoContent},
			routeCase{role: "root", method: "POST", path: members, body: `{"username":"sup","role":"viewer"}`, status: http.StatusNoContent},
		))
	})
}

func TestCustomRolesCanBeGiven(t *testing.T) {
	onProjectAccess(t, func(t *testing.T, e *projectAccess) {
		members := "/api/v1/projects/" + e.p + "/members"
		proof := `"account_password":"` + storagetest.Password + `"`
		e.check(t, []routeCase{
			{role: "lead", method: "POST", path: members, body: `{"user_id":"u-plain","role":"Ops"}`, status: http.StatusNoContent},
			// A custom role is written exactly; a builtin one in any case.
			{role: "lead", method: "POST", path: members, body: `{"user_id":"u-plain","role":"ops"}`, status: http.StatusBadRequest},
			{role: "lead", method: "POST", path: members, body: `{"user_id":"u-mgr","role":" Viewer "}`, status: http.StatusNoContent},
			// Nobody gives more than they hold, by id or by name.
			{role: "chief", method: "POST", path: members, body: `{"user_id":"u-sup","role":"Ops"}`, status: http.StatusForbidden},
			{role: "chief", method: "POST", path: members, body: `{"username":"sup","role":"admin"}`, status: http.StatusForbidden},
			{role: "chief", method: "POST", path: members, body: `{"user_id":"u-plain","role":"boss"}`, status: http.StatusForbidden},
			{role: "chief", method: "POST", path: members, body: `{"username":"sup","role":"boss"}`, status: http.StatusNoContent},
			// Each role only where it applies.
			{role: "root", method: "POST", path: members, body: `{"user_id":"u-plain","role":"manager"}`, status: http.StatusBadRequest},
			{role: "root", method: "PATCH", path: "/api/v1/users/u-plain", body: `{"role":"Ops"}`, status: http.StatusBadRequest},
			{role: "root", method: "PATCH", path: "/api/v1/users/u-plain", body: `{"role":"manager",` + proof + `}`, status: http.StatusOK},
			{role: "manager", method: "PATCH", path: "/api/v1/users/u-plain", body: `{"role":"super"}`, status: http.StatusForbidden},
			{role: "manager", method: "POST", path: "/api/v1/users", body: `{"username":"n","password":"correct-horse","role":"super"}`, status: http.StatusForbidden},
			{role: "manager", method: "POST", path: "/api/v1/users", body: `{"username":"n","password":"correct-horse","role":"manager",` + proof + `}`, status: http.StatusCreated},
		})
		if got := e.role(t, e.p, "u-plain"); got != "Ops" {
			t.Fatalf("plain has role %q", got)
		}
	})
}

// The role pickers say what the operations would answer.
func TestRoleChoices(t *testing.T) {
	onProjectAccess(t, func(t *testing.T, e *projectAccess) {
		project := "/api/v1/projects/" + e.p + "/roles"
		for _, tc := range []struct {
			caller, path string
			yes, no      []string
		}{
			{"chief", project, []string{"boss"}, []string{"admin", "operator", "viewer", "Ops"}},
			{"lead", project, []string{"admin", "operator", "viewer", "Ops", "boss"}, nil},
			{"root", project, []string{"admin", "operator", "viewer", "Ops", "boss"}, nil},
			{"root", "/api/v1/users/roles", []string{"admin", "operator", "viewer", "manager", "super"}, nil},
			{"manager", "/api/v1/users/roles", []string{"operator", "viewer", "manager"}, []string{"admin", "super"}},
			{"super", "/api/v1/users/roles", []string{"operator", "viewer", "manager", "super"}, []string{"admin"}},
		} {
			status, body := e.call(t, tc.caller, "GET", tc.path, "")
			var res struct{ Roles []roleChoice }
			if err := json.Unmarshal([]byte(body), &res); status != http.StatusOK || err != nil {
				t.Fatalf("%s %s: %d %s", tc.caller, tc.path, status, body)
			}
			var yes, no []string
			for _, r := range res.Roles {
				if r.Name == "" || r.Description == "" && r.Slug != "manager" && r.Slug != "super" {
					t.Errorf("%s has no name or description", r.Slug)
				}
				if r.Slug == "admin" && !strings.HasPrefix(r.Description, "Everything in its scope") {
					t.Errorf("admin is described as %q", r.Description)
				}
				if r.Assignable {
					yes = append(yes, r.Slug)
				} else {
					no = append(no, r.Slug)
				}
			}
			for _, l := range [][]string{yes, no, tc.yes, tc.no} {
				slices.Sort(l)
			}
			if !slices.Equal(yes, tc.yes) || !slices.Equal(no, tc.no) {
				t.Errorf("%s %s: may give %v, not %v; want %v, not %v", tc.caller, tc.path, yes, no, tc.yes, tc.no)
			}
		}
		e.check(t, []routeCase{
			{role: "manager", method: "GET", path: project, status: http.StatusForbidden, want: deniedProjectRole},
			{role: "lead", method: "GET", path: "/api/v1/users/roles", status: http.StatusForbidden, want: deniedRole},
		})
	})
}

func newUser(name, role string, projects ...string) string {
	entries := []map[string]string{}
	for i := 0; i < len(projects); i += 2 {
		entries = append(entries, map[string]string{"project_id": projects[i], "role": projects[i+1]})
	}
	b, _ := json.Marshal(map[string]any{"username": name, "password": "correct-horse", "role": role, "projects": entries})
	return string(b)
}

func TestCreateUserWithProjects(t *testing.T) {
	onProjectAccess(t, func(t *testing.T, e *projectAccess) {
		ctx := context.Background()
		rec := activity.New(e.db)
		activity.SetRecorder(rec)
		t.Cleanup(func() { activity.SetRecorder(nil) })
		// The manager leads project q, and is no member of p.
		if err := e.db.Projects().AddMember(ctx, e.q, "u-mgr", user.RoleAdmin); err != nil {
			t.Fatal(err)
		}

		post := func(caller, body string, status int) routeCase {
			return routeCase{role: caller, method: "POST", path: "/api/v1/users", body: body, status: status}
		}
		e.check(t, []routeCase{
			// One entry that is refused or wrong, and nothing is created.
			post("manager", newUser("bad", "viewer", e.q, "viewer", e.p, "viewer"), http.StatusForbidden),
			post("manager", newUser("bad", "viewer", e.q, "boss", e.q, "viewer"), http.StatusBadRequest),
			post("scoped", newUser("bad", "viewer", e.p, "viewer"), http.StatusForbidden),
			post("root", newUser("bad", "viewer", e.p, "viewer", "nope", "viewer"), http.StatusNotFound),
			post("root", newUser("bad", "viewer", e.p, "viewer", e.q, "manager"), http.StatusBadRequest),
			post("root", newUser("bad", "viewer", e.p, "viewer", e.p, "admin"), http.StatusBadRequest),
			post("root", newUser("bad", "viewer", e.p, "viewer", e.q, ""), http.StatusBadRequest),
			post("root", newUser("bad", "viewer", e.p, "viewer", "", "viewer"), http.StatusBadRequest),
			post("root", newUser("plain", "viewer", e.p, "viewer"), http.StatusConflict),
		})
		if _, err := e.db.Users().GetByUsername(ctx, "bad"); err == nil {
			t.Fatal("a refused user was created")
		}
		if got := e.role(t, e.p, "u-plain"); got != "" {
			t.Fatalf("the user whose name was taken became %q", got)
		}

		e.check(t, []routeCase{
			post("root", newUser("ada", "viewer", e.p, "Ops", e.q, "viewer"), http.StatusCreated),
			post("manager", newUser("bob", "viewer", e.q, "operator"), http.StatusCreated),
		})
		ada, err := e.db.Users().GetByUsername(ctx, "ada")
		if err != nil {
			t.Fatal(err)
		}
		if p, q := e.role(t, e.p, ada.ID), e.role(t, e.q, ada.ID); p != "Ops" || q != "viewer" {
			t.Fatalf("ada: p %q, q %q", p, q)
		}

		rec.Close()
		rows, _, err := e.db.Activities().List(ctx, storage.AllHosts(), storage.ActivityFilter{Limit: 100})
		if err != nil {
			t.Fatal(err)
		}
		added := map[string]string{}
		for _, a := range rows {
			if a.Action == "project.member_add" && a.TargetID == ada.ID && a.Outcome == storage.OutcomeSuccess && a.ActorUser == "u-root" && a.ProjectID != nil {
				added[*a.ProjectID] = a.TargetLabel
			}
		}
		if len(added) != 2 || added[e.p] != "ada" || added[e.q] != "ada" {
			t.Fatalf("activity rows of ada's projects: %v", added)
		}
	})
}

// A user's projects are listed as far as the caller can see them; the
// rest are counted.
func TestListUsersShowsProjects(t *testing.T) {
	onProjectAccess(t, func(t *testing.T, e *projectAccess) {
		ctx := context.Background()
		for _, m := range []struct {
			project, user string
			role          user.Role
		}{{e.q, "u-mgr", "viewer"}, {e.q, "u-reader", "Ops"}} {
			if err := e.db.Projects().AddMember(ctx, m.project, m.user, m.role); err != nil {
				t.Fatal(err)
			}
		}
		for caller, want := range map[string]string{
			"root":    fmt.Sprintf(`[{%s p viewer <nil> {false []}} {%s q Ops <nil> {false []}}] 0`, e.p, e.q),
			"manager": fmt.Sprintf(`[{%s q Ops <nil> {false []}}] 1`, e.q),
			"super":   `[] 2`,
		} {
			_, body := e.call(t, caller, "GET", "/api/v1/users", "")
			var res struct{ Users []userListing }
			if err := json.Unmarshal([]byte(body), &res); err != nil {
				t.Fatalf("%s: %v in %s", caller, err, body)
			}
			i := slices.IndexFunc(res.Users, func(u userListing) bool { return u.Username == "reader" })
			if got := fmt.Sprint(res.Users[i].Projects, res.Users[i].OtherProjects); got != want {
				t.Errorf("%s sees %s; want %s", caller, got, want)
			}
		}
	})
}
