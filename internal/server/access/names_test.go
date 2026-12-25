package access

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

// New names have 255 characters at most, on both databases. One from before
// may be longer: it can be used, and the rest of its role or preset changed.
func TestLongNames(t *testing.T) {
	s := newAccessServer(t)
	knowServerKey(t)
	root := s.sessionOf(t, s.root.ID)
	most, tooLong := strings.Repeat("é", 255), strings.Repeat("é", 256)
	quote := func(name string) string { b, _ := json.Marshal(name); return string(b) }
	for what, c := range map[string]struct{ path, body string }{
		"project":              {"/api/v1/projects", `{"name":NAME,"slug":"long"}`},
		"user":                 {"/api/v1/users", `{"username":NAME,"password":"Corr3ct-horse","role":"viewer"}`},
		"token":                {"/api/v1/account/pat", `{"name":NAME,"scopes":["hosts:read"]}`},
		"role":                 {"/api/v1/admin/roles", `{"name":NAME,"slug":"long","is_project":true,"permissions":["hosts:read"]}`},
		"preset":               {"/api/v1/projects/" + s.here.id + "/enrollment-presets", `{"name":NAME}`},
		"preset's token":       {"/api/v1/projects/" + s.here.id + "/enrollment-presets", `{"name":"n","pat_description":NAME}`},
		"install link's token": {"/api/v1/projects/" + s.here.id + "/install-artifacts", `{"server_endpoint":"127.0.0.1:1","pat_description":NAME}`},
		"enrollment token":     {"/api/v1/projects/" + s.here.id + "/pat-tokens", `{"description":NAME}`},
		"join key":             {"/api/v1/projects/" + s.here.id + "/join-keys", `{"server_endpoint":"127.0.0.1:1","include_server":true,"description":NAME}`},
		"token document":       {"/api/v1/account/pat", `{"version":1,"kind":"token","name":NAME,"projects":"all","permissions":["hosts:read"]}`},
		"role document":        {"/api/v1/admin/roles", `{"version":1,"kind":"role","name":NAME,"slug":"long-too","is_global":false,"is_project":true,"permissions":["hosts:read"]}`},
		"role slug":            {"/api/v1/admin/roles", `{"name":"n","slug":NAME,"is_project":true,"permissions":["hosts:read"]}`},
	} {
		most, tooLong := most, tooLong
		if what == "role slug" { // it has no other letters
			most, tooLong = strings.Repeat("n", 255), strings.Repeat("n", 256)
		}
		if w := s.do(http.MethodPost, c.path, root, strings.Replace(c.body, "NAME", quote(tooLong), 1)); w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "255 characters") {
			t.Errorf("%s of 256: %d %.200s", what, w.Code, w.Body)
		}
		if w := s.do(http.MethodPost, c.path, root, strings.Replace(c.body, "NAME", quote(most), 1)); w.Code != http.StatusCreated {
			t.Errorf("%s of 255: %d %.200s", what, w.Code, w.Body)
		}
	}
	for _, q := range []string{
		`UPDATE roles SET name = ? WHERE slug = 'long'`,
		`UPDATE enrollment_presets SET pat_description = ? WHERE name = 'n'`,
		`UPDATE auth_tokens SET name = ? WHERE kind = 'pat'`,
	} {
		_, err := s.db.ExecContext(t.Context(), q, tooLong)
		must(t, err)
	}
	var preset string
	must(t, s.db.QueryRowContext(t.Context(), `SELECT preset_id FROM enrollment_presets WHERE name = 'n'`).Scan(&preset))
	if w := s.do(http.MethodPut, "/api/v1/projects/"+s.here.id+"/enrollment-presets/"+preset, root, `{"name":"n2","pat_description":`+quote(tooLong)+`}`); w.Code != http.StatusOK {
		t.Errorf("change of a preset: %d %.200s", w.Code, w.Body)
	}
	var token string
	must(t, s.db.QueryRowContext(t.Context(), `SELECT token_id FROM auth_tokens WHERE kind = 'pat' LIMIT 1`).Scan(&token))
	for name, code := range map[string]int{tooLong: http.StatusOK, tooLong + "é": http.StatusBadRequest} {
		body := strings.Replace(tokenText(`"all"`, `["files:read"]`), `"ci"`, quote(name), 1)
		if w := s.do(http.MethodPut, "/api/v1/account/pat/"+token, root, body); w.Code != code {
			t.Errorf("change of a token: %d %.200s, want %d", w.Code, w.Body, code)
		}
	}
	for body, code := range map[string]int{
		`{"name":` + quote(tooLong) + `,"description":"d"}`: http.StatusOK,
		`{"name":` + quote(tooLong+"é") + `}`:               http.StatusBadRequest,
	} {
		if w := s.do(http.MethodPatch, "/api/v1/admin/roles/long", root, body); w.Code != code {
			t.Errorf("change: %d %.200s, want %d", w.Code, w.Body, code)
		}
	}
}
