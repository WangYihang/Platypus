package access

import (
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
)

// A token for one project, of somebody who may do everything everywhere,
// shows nothing of another project and none of the lists of the server.
func TestTokenForOneProject(t *testing.T) {
	s := newAccessServer(t)
	token := s.tokenFor(t, s.root.ID, storage.TokenProjects{IDs: []string{s.here.id}}, s.permissions(t)...)
	before := s.state(t, s.there)
	foreign := []string{s.there.id, s.there.host.ID, s.there.host.Hostname}
	names := func(what, text string) {
		t.Helper()
		if slices.ContainsFunc(foreign, func(id string) bool { return strings.Contains(text, id) }) {
			t.Errorf("%s names the other project: %s", what, text)
		}
	}
	for _, name := range routeOrder(parseRules(t, routeRules)) {
		method, route, _ := strings.Cut(name, " ")
		if strings.Contains(route, ":pid") {
			if code, body := s.call(t, name, s.there.id, s.there.objects, token); code < 400 {
				t.Errorf("%s in the other project: %d %s", name, code, body)
			}
		} else if method == http.MethodGet && !strings.Contains(route, ":") {
			_, body := s.call(t, name, "", nil, token)
			names(name, body)
		}
	}
	for name, now := range s.state(t, s.there) {
		if now != before[name] {
			t.Errorf("the other project changed: %s\n%s\nwas\n%s", name, now, before[name])
		}
	}
	for name, tl := range s.tools(t) {
		text := s.callTool(t, tl, "", s.there.host.Hostname, s.there.objects, token)
		if _, ok := tl.InputSchema.Properties["host"]; !ok {
			names(name, text)
		} else if !strings.HasPrefix(text, "forbidden: ") && !strings.HasPrefix(text, "not found: ") && !strings.HasPrefix(text, "not_found: ") {
			t.Errorf("%s on a host of the other project: %s", name, text)
		}
	}
	var mine struct{ Projects []struct{ ID string } }
	s.get(t, "/api/v1/projects", token, &mine)
	if len(mine.Projects) != 1 || mine.Projects[0].ID != s.here.id {
		t.Errorf("projects: %+v", mine.Projects)
	}

	must(t, discard(s.db.Projects().Delete(t.Context(), s.here.id)))
	s.get(t, "/api/v1/projects", token, &mine)
	if len(mine.Projects) != 0 {
		t.Errorf("after its project was deleted: %+v", mine.Projects)
	}
}

// Of the tokens of its owner it sees itself: the others name other projects.
func TestTokenForOneProjectSeesItselfOnly(t *testing.T) {
	s := newAccessServer(t)
	own := s.tokenFor(t, s.root.ID, storage.TokenProjects{IDs: []string{s.here.id}}, "projects:read")
	other := s.tokenFor(t, s.root.ID, storage.TokenProjects{IDs: []string{s.there.id}}, "projects:read")
	ownID, _, _ := strings.Cut(own, ".")
	otherID, _, _ := strings.Cut(other, ".")
	var list struct {
		Tokens []struct {
			ID string `json:"token_id"`
		}
	}
	s.get(t, "/api/v1/account/pat", own, &list)
	if len(list.Tokens) != 1 || list.Tokens[0].ID != ownID {
		t.Errorf("list: %+v", list.Tokens)
	}
	if w := s.do(http.MethodGet, "/api/v1/account/pat/"+ownID, own, ""); w.Code != http.StatusOK {
		t.Errorf("itself: %d %s", w.Code, w.Body)
	}
	unknown := s.do(http.MethodGet, "/api/v1/account/pat/pat_nothing", own, "")
	if w := s.do(http.MethodGet, "/api/v1/account/pat/"+otherID, own, ""); w.Code != http.StatusNotFound || w.Body.String() != unknown.Body.String() {
		t.Errorf("the other: %d %s, one that is not there: %s", w.Code, w.Body, unknown.Body)
	}
}

// The log of its project comes without the rows of no project, which are of
// its owner's account.
func TestTokenForOneProjectReadsNoAccountActivity(t *testing.T) {
	s := newAccessServer(t)
	must(t, s.db.Activities().Record(t.Context(), &storage.Activity{
		At: time.Now(), ActorType: storage.ActorTypeUser, ActorUser: s.root.ID,
		Category: storage.CategoryAdmin, Action: "pat.issue", Outcome: storage.OutcomeSuccess, TargetID: "pat_of_there",
	}))
	limited := s.tokenFor(t, s.root.ID, storage.TokenProjects{IDs: []string{s.here.id}}, "activity:read", "activity:export")
	for _, path := range []string{"/activities?include_global=true", "/activities/export?format=jsonl&include_global=true"} {
		path = "/api/v1/projects/" + s.here.id + path
		for token, want := range map[string]bool{limited: false, s.sessionOf(t, s.root.ID): true} {
			w := s.do(http.MethodGet, path, token, "")
			if w.Code != http.StatusOK || strings.Contains(w.Body.String(), "pat_of_there") != want {
				t.Errorf("%s: %d, want the row: %v: %s", path, w.Code, want, w.Body)
			}
		}
	}
}

// Nor does it get the sessions of its owner, or the counts over all projects,
// which are for global administrators.
func TestWhoGetsServerCounts(t *testing.T) {
	s := newAccessServer(t)
	limited := s.tokenFor(t, s.root.ID, storage.TokenProjects{IDs: []string{s.here.id}}, "projects:read")
	for token, open := range map[string]bool{limited: false, s.token(t, s.root.ID, "projects:read"): true, s.sessionOf(t, s.root.ID): true} {
		w := s.do(http.MethodGet, "/api/v1/info", token, "")
		if w.Code != http.StatusOK || strings.Contains(w.Body.String(), "_count") != open || !strings.Contains(w.Body.String(), `"version"`) {
			t.Errorf("info, want counts: %v: %d %s", open, w.Code, w.Body)
		}
		w = s.do(http.MethodGet, "/api/v1/auth/sessions", token, "")
		if (w.Code == http.StatusOK) != open || !open && !strings.Contains(w.Body.String(), "session_required") {
			t.Errorf("sessions, want them: %v: %d %s", open, w.Code, w.Body)
		}
	}
	for name, token := range map[string]string{"admin of a project": s.session(t, "project-admin", "viewer", s.here.id, "admin"), "user without a project": s.session(t, "stranger", "viewer", "", "")} {
		if w := s.do(http.MethodGet, "/api/v1/info", token, ""); w.Code != http.StatusOK || strings.Contains(w.Body.String(), "_count") {
			t.Errorf("info of a %s: %d %s", name, w.Code, w.Body)
		}
	}
}

func discard[T any](_ T, err error) error { return err }
