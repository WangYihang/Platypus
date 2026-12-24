package access

import (
	"net/http"
	"strings"
	"testing"
)

// A token may end itself, in two ways, but no other token and no session.
func TestATokenEndsOnlyItself(t *testing.T) {
	s := newAccessServer(t)
	idOf := func(token string) string { id, _, _ := strings.Cut(token, "."); return id }
	ways := map[string]func(token string) (method, path string){
		"logout": func(string) (string, string) { return http.MethodPost, "/api/v1/auth/logout" },
		"revoke": func(token string) (string, string) { return http.MethodDelete, "/api/v1/account/pat/" + idOf(token) },
	}
	works := func(token string) bool {
		return s.do(http.MethodGet, "/api/v1/account/pat", token, "").Code == http.StatusOK
	}
	session := s.sessionOf(t, s.root.ID)
	for name, way := range ways {
		own, other := s.token(t, s.root.ID, "admin:users"), s.token(t, s.root.ID, "hosts:read")
		for _, id := range []string{idOf(other), "pat_nothing"} {
			w := s.do(http.MethodDelete, "/api/v1/account/pat/"+id, own, "")
			if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "session_required") {
				t.Errorf("%s: revoking %s: %d %s", name, id, w.Code, w.Body)
			}
		}
		if !works(own) || !works(other) {
			t.Fatalf("%s: a refused call ended a token", name)
		}
		method, path := way(own)
		if w := s.do(method, path, own, ""); w.Code != http.StatusNoContent {
			t.Errorf("%s: %d %s", name, w.Code, w.Body)
		}
		if works(own) || !works(other) || !works(session) {
			t.Errorf("%s: the token works: %v, the other: %v, the session: %v", name, works(own), works(other), works(session))
		}
	}
}
