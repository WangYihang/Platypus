package access

import (
	"net/http"
	"slices"
	"strings"
	"testing"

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

func discard[T any](_ T, err error) error { return err }
