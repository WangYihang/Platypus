package access

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

// New names have 255 characters at most, on both databases. One from before
// may be longer: it can be used, and the rest of its role changed.
func TestLongNames(t *testing.T) {
	s := newAccessServer(t)
	root := s.sessionOf(t, s.root.ID)
	most, tooLong := strings.Repeat("é", 255), strings.Repeat("é", 256)
	quote := func(name string) string { b, _ := json.Marshal(name); return string(b) }
	for what, c := range map[string]struct{ path, body string }{
		"project":   {"/api/v1/projects", `{"name":NAME,"slug":"long"}`},
		"user":      {"/api/v1/users", `{"username":NAME,"password":"Corr3ct-horse","role":"viewer"}`},
		"token":     {"/api/v1/account/pat", `{"name":NAME,"scopes":["hosts:read"]}`},
		"role":      {"/api/v1/admin/roles", `{"name":NAME,"slug":"long","is_project":true,"permissions":["hosts:read"]}`},
		"role slug": {"/api/v1/admin/roles", `{"name":"n","slug":NAME,"is_project":true,"permissions":["hosts:read"]}`},
	} {
		if w := s.do(http.MethodPost, c.path, root, strings.Replace(c.body, "NAME", quote(tooLong), 1)); w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "255 characters") {
			t.Errorf("%s of 256: %d %.200s", what, w.Code, w.Body)
		}
		if w := s.do(http.MethodPost, c.path, root, strings.Replace(c.body, "NAME", quote(most), 1)); w.Code != http.StatusCreated {
			t.Errorf("%s of 255: %d %.200s", what, w.Code, w.Body)
		}
	}
	_, err := s.db.ExecContext(t.Context(), `UPDATE roles SET name = ? WHERE slug = 'long'`, tooLong)
	must(t, err)
	for body, code := range map[string]int{
		`{"name":` + quote(tooLong) + `,"description":"d"}`: http.StatusOK,
		`{"name":` + quote(tooLong+"é") + `}`:               http.StatusBadRequest,
	} {
		if w := s.do(http.MethodPatch, "/api/v1/admin/roles/long", root, body); w.Code != code {
			t.Errorf("change: %d %.200s, want %d", w.Code, w.Body, code)
		}
	}
}
