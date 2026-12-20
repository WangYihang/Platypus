package api

import (
	"context"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/cryptobox"
)

// The project, project-secret, user and admin-role routes carry
// authentication only; their operations decide (#441). These tests pin
// that builtin roles get the decisions and denial bodies the removed
// middleware (RequireGlobalRole, RequireProjectRole) gave; they pass
// against the code from before the migration too.

const deniedRole = `{"error":"insufficient role"}`

// setupAdminAuthzEnv is the host authz environment (members of each
// builtin role, a non-member, a global admin, a second project) serving
// the project, secret, user and role routes instead.
func setupAdminAuthzEnv(t *testing.T) (*hostAuthzEnv, string) {
	t.Helper()
	t.Setenv(cryptobox.EnvVar, "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef")
	e := setupHostAuthzEnv(t)
	db, rbac := e.fixture.DB, e.fixture.RBAC
	sec, err := db.ProjectSecrets().Create(context.Background(), e.otherPID, "other", "", "", []byte("v"))
	if err != nil {
		t.Fatal(err)
	}
	r := gin.New()
	RegisterV1ProjectsRoutes(r, NewProjectsHandler(db), rbac)
	RegisterV1ProjectSecretRoutes(r, NewProjectSecretsHandler(db), rbac)
	RegisterV1AdminRolesRoutes(r, NewAdminRolesHandler(db), rbac)
	RegisterV1AuthRoutes(r, NewAuthHandler(db, nil, "unused"), NewUsersHandler(db), rbac)
	e.srv.Close()
	e.srv = httptest.NewServer(r)
	t.Cleanup(e.srv.Close)
	return e, sec.SecretID
}

func TestProjectAdminRoutes_DenialsMatchMiddleware(t *testing.T) {
	e, otherSecret := setupAdminAuthzEnv(t)
	pid := e.fixture.ProjectID
	proj := "/api/v1/projects/" + pid
	members := proj + "/members"
	secrets := proj + "/secrets"
	newProject := `{"name":"New","slug":"new-proj"}`
	cases := []routeCase{
		{role: "", method: "GET", path: "/api/v1/projects", status: 401},
		{role: "non-member", method: "GET", path: "/api/v1/projects", allowed: true},
		{role: "admin", method: "POST", path: "/api/v1/projects", body: newProject, status: 403, want: deniedRole},
		{role: "non-member", method: "POST", path: "/api/v1/projects", body: `{}`, status: 403, want: deniedRole},
		{role: "global-admin", method: "POST", path: "/api/v1/projects", body: newProject, allowed: true},

		{role: "viewer", method: "GET", path: proj, allowed: true},
		{role: "non-member", method: "GET", path: proj, status: 403, want: deniedProjectRole},
		{role: "global-admin", method: "GET", path: "/api/v1/projects/nope", status: 404, want: `{"error":"project not found"}`},
		{role: "operator", method: "PATCH", path: proj, body: `{"ai_summaries_enabled":true}`, status: 403, want: deniedProjectRole},
		{role: "non-member", method: "PATCH", path: proj, body: `not json`, status: 403, want: deniedProjectRole},
		{role: "admin", method: "PATCH", path: proj, body: `{"ai_summaries_enabled":true}`, allowed: true},
		{role: "admin", method: "DELETE", path: proj, status: 403, want: deniedRole},

		{role: "viewer", method: "GET", path: members, allowed: true},
		{role: "non-member", method: "GET", path: members, status: 403, want: deniedProjectRole},
		{role: "operator", method: "POST", path: members, body: `{"user_id":"x","role":"viewer"}`, status: 403, want: deniedProjectRole},
		{role: "operator", method: "DELETE", path: members + "/x", status: 403, want: deniedProjectRole},
		{role: "admin", method: "DELETE", path: members + "/x", status: 404},

		{role: "operator", method: "GET", path: secrets, status: 403, want: deniedProjectRole},
		{role: "operator", method: "POST", path: secrets, body: `{"name":"n","value":"v"}`, status: 403, want: deniedProjectRole},
		{role: "operator", method: "DELETE", path: secrets + "/" + otherSecret, status: 403, want: deniedProjectRole},
		{role: "non-member", method: "GET", path: secrets, status: 403, want: deniedProjectRole},
		{role: "admin", method: "GET", path: secrets, allowed: true},
		{role: "admin", method: "POST", path: secrets, body: `{"name":"n","value":"v"}`, allowed: true},
		{role: "admin", method: "DELETE", path: secrets + "/" + otherSecret, status: 404},
		{role: "global-admin", method: "GET", path: "/api/v1/projects/nope/secrets", status: 404, want: `{"error":"project not found"}`},
	}
	e.check(t, cases)
}

func TestUserAndRoleRoutes_DenialsMatchMiddleware(t *testing.T) {
	e, _ := setupAdminAuthzEnv(t)
	var cases []routeCase
	for _, rt := range []struct{ method, path, body string }{
		{"GET", "/api/v1/users", ""},
		{"POST", "/api/v1/users", `{"username":"u2","password":"correct-horse-battery","role":"viewer"}`},
		{"GET", "/api/v1/users/x", ""},
		{"PATCH", "/api/v1/users/x", `{"role":"admin"}`},
		{"DELETE", "/api/v1/users/x", ""},
		{"GET", "/api/v1/admin/permissions", ""},
		{"GET", "/api/v1/admin/roles", ""},
		{"POST", "/api/v1/admin/roles", `{"slug":"r","name":"R","is_global":true}`},
		{"GET", "/api/v1/admin/roles/viewer", ""},
		{"PATCH", "/api/v1/admin/roles/viewer", `{"name":"V"}`},
		{"DELETE", "/api/v1/admin/roles/viewer", ""},
	} {
		cases = append(cases,
			routeCase{role: "", method: rt.method, path: rt.path, body: rt.body, status: 401},
			routeCase{role: "admin", method: rt.method, path: rt.path, body: rt.body, status: 403, want: deniedRole},
			routeCase{role: "non-member", method: rt.method, path: rt.path, body: rt.body, status: 403, want: deniedRole},
		)
	}
	cases = append(cases,
		routeCase{role: "admin", method: "PATCH", path: "/api/v1/users/x", body: `not json`, status: 403, want: deniedRole},
		routeCase{role: "global-admin", method: "GET", path: "/api/v1/users", allowed: true},
		routeCase{role: "global-admin", method: "GET", path: "/api/v1/admin/roles", allowed: true},
		routeCase{role: "global-admin", method: "GET", path: "/api/v1/users/x", status: 404},
	)
	e.check(t, cases)
}
