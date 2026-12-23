package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/enrollment"
	"github.com/WangYihang/Platypus/internal/pki"
	"github.com/WangYihang/Platypus/internal/storage"
)

// The enrollment-token, enrollment-preset, install-artifact and CA
// routes, and the account and auth routes, carry authentication only;
// their operations decide (#441 batch 5b). These tests pin that the
// decisions and denial bodies for the builtin roles are the ones the
// removed middleware (RequireProjectRole(admin)) and the handlers' own
// checks gave: TestEnrollmentAndCARoutes_DenialsMatchMiddleware and
// TestAccountAndAuthRoutes_DenialsMatchMiddleware pass against the
// code from before the migration too.

// setupEnrollmentAuthzEnv is setupHostAuthzEnv's project, members and
// second project with the batch-5b routes mounted and a preset in the
// other project.
func setupEnrollmentAuthzEnv(t *testing.T) (e *hostAuthzEnv, otherPreset string) {
	t.Helper()
	e = setupHostAuthzEnv(t)
	db := e.fixture.DB
	kek := make([]byte, 32)
	_, _ = rand.Read(kek)
	t.Setenv(pki.KEKEnvVar, hex.EncodeToString(kek))
	pkiSvc := pki.New(db)
	enroll := enrollment.New(db).WithPKI(pkiSvc)
	r := gin.New()
	rbac := e.fixture.RBAC
	RegisterV1EnrollmentTokenRoutes(r, NewEnrollmentTokensHandler(db, enroll), rbac)
	RegisterV1EnrollmentPresetRoutes(r, NewEnrollmentPresetsHandler(db, nil), rbac)
	RegisterV1InstallTokenRoutes(r, NewInstallTokensHandler(db, enroll, "http://dist.test", nil), rbac)
	RegisterV1CARoutes(r, NewCAHandler(db, pkiSvc), rbac)
	RegisterV1AccountPATRoutes(r, NewAccountPATHandler(db, rbac.verifier), rbac)
	RegisterV1AuthRoutes(r, NewAuthHandler(db, rbac.verifier, "boot-secret"), NewUsersHandler(db), rbac)
	e.srv = httptest.NewServer(r)
	t.Cleanup(e.srv.Close)

	now := time.Now().UTC()
	p := &storage.EnrollmentPreset{PresetID: "preset-other", ProjectID: e.otherPID, Name: "other", CreatedAt: now, UpdatedAt: now}
	if err := db.EnrollmentPresets().Create(context.Background(), p); err != nil {
		t.Fatal(err)
	}
	return e, p.PresetID
}

const noAuthHeader = `{"error":"missing authorization header"}`

func TestEnrollmentAndCARoutes_DenialsMatchMiddleware(t *testing.T) {
	e, otherPreset := setupEnrollmentAuthzEnv(t)
	proj := "/api/v1/projects/" + e.fixture.ProjectID
	type route struct{ method, path, body string }
	routes := []route{
		{"POST", proj + "/pat-tokens", `{"description":"x"}`},
		{"POST", proj + "/pat-tokens", `junk`},
		{"GET", proj + "/pat-tokens", ""},
		{"GET", proj + "/pat-tokens/nope", ""},
		{"DELETE", proj + "/pat-tokens/nope", ""},
		{"POST", proj + "/enrollment-presets", `{"name":"p"}`},
		{"POST", proj + "/enrollment-presets", `junk`},
		{"GET", proj + "/enrollment-presets", ""},
		{"POST", proj + "/enrollment-presets/seed", ""},
		{"GET", proj + "/enrollment-presets/nope", ""},
		{"PUT", proj + "/enrollment-presets/nope", `{"name":"p"}`},
		{"PUT", proj + "/enrollment-presets/nope", `junk`},
		{"DELETE", proj + "/enrollment-presets/nope", ""},
		{"POST", proj + "/install-artifacts", `{"server_endpoint":"https://srv.test"}`},
		{"POST", proj + "/install-artifacts", `junk`},
		{"GET", proj + "/install-artifacts", ""},
		{"GET", proj + "/install-artifacts/nope", ""},
		{"DELETE", proj + "/install-artifacts/nope", ""},
		{"GET", proj + "/ca", ""},
		{"POST", proj + "/ca", ""},
		{"GET", proj + "/certs", ""},
		{"DELETE", proj + "/certs/1", ""},
		{"DELETE", proj + "/certs/junk", ""},
		{"GET", proj + "/crl", ""},
	}
	var cases []routeCase
	for _, r := range routes {
		for _, role := range []string{"viewer", "operator", "non-member"} {
			cases = append(cases, routeCase{role: role, method: r.method, path: r.path, body: r.body, status: 403, want: deniedProjectRole})
		}
		cases = append(cases, routeCase{role: "", method: r.method, path: r.path, body: r.body, status: 401, want: noAuthHeader})
		nope := "/api/v1/projects/nope" + r.path[len(proj):]
		cases = append(cases, routeCase{role: "global-admin", method: r.method, path: nope, body: r.body, status: 404, want: `{"error":"project not found"}`})
	}
	presets := proj + "/enrollment-presets/"
	cases = append(cases,
		routeCase{role: "admin", method: "GET", path: proj + "/pat-tokens", status: 200},
		routeCase{role: "admin", method: "POST", path: proj + "/pat-tokens", body: `junk`, status: 201},
		routeCase{role: "admin", method: "GET", path: proj + "/pat-tokens/nope", status: 404, want: `{"error":"pat not found"}`},
		routeCase{role: "admin", method: "DELETE", path: proj + "/pat-tokens/nope", status: 404},
		routeCase{role: "admin", method: "GET", path: presets + otherPreset, status: 404, want: `{"error":"preset not found"}`},
		routeCase{role: "global-admin", method: "GET", path: presets + otherPreset, status: 404, want: `{"error":"preset not found"}`},
		routeCase{role: "admin", method: "PUT", path: presets + otherPreset, body: `{"name":"x"}`, status: 404, want: `{"error":"preset not found"}`},
		routeCase{role: "admin", method: "DELETE", path: presets + otherPreset, status: 404},
		routeCase{role: "admin", method: "POST", path: proj + "/enrollment-presets", body: `{"name":" "}`, status: 400, want: `{"error":"name is required"}`},
		routeCase{role: "admin", method: "POST", path: proj + "/enrollment-presets", body: `{"name":"mine"}`, status: 201},
		routeCase{role: "admin", method: "POST", path: proj + "/enrollment-presets", body: `{"name":"mine"}`, status: 409,
			want: `{"error":"a preset with that name already exists in this project"}`},
		routeCase{role: "admin", method: "GET", path: proj + "/enrollment-presets", status: 200},
		routeCase{role: "admin", method: "GET", path: proj + "/install-artifacts", status: 200},
		routeCase{role: "admin", method: "GET", path: proj + "/install-artifacts/nope", status: 404, want: `{"error":"install artifact not found"}`},
		routeCase{role: "admin", method: "DELETE", path: proj + "/install-artifacts/nope", status: 404},
		routeCase{role: "admin", method: "GET", path: proj + "/ca", status: 404, want: `{"error":"project CA not initialised"}`},
		routeCase{role: "admin", method: "GET", path: proj + "/crl", status: 404, want: `{"error":"project CA not initialised"}`},
		routeCase{role: "admin", method: "POST", path: proj + "/ca", status: 200},
		routeCase{role: "admin", method: "GET", path: proj + "/certs", status: 200},
		routeCase{role: "admin", method: "DELETE", path: proj + "/certs/junk", status: 400, want: `{"error":"invalid serial"}`},
		routeCase{role: "admin", method: "DELETE", path: proj + "/certs/999", status: 404},
		routeCase{role: "global-admin", method: "GET", path: proj + "/crl", status: 200},
		routeCase{role: "", method: "GET", path: "/api/v1/install/platforms", status: 401, want: noAuthHeader},
		routeCase{role: "", method: "GET", path: "/api/v1/install/trust", status: 401, want: noAuthHeader},
	)
	e.check(t, cases)
}

func TestAccountAndAuthRoutes_DenialsMatchMiddleware(t *testing.T) {
	e, _ := setupEnrollmentAuthzEnv(t)
	var cases []routeCase
	for _, r := range []struct{ method, path string }{
		{"GET", "/api/v1/account/permissions"},
		{"POST", "/api/v1/account/pat"},
		{"GET", "/api/v1/account/pat"},
		{"GET", "/api/v1/account/pat/nope"},
		{"DELETE", "/api/v1/account/pat/nope"},
		{"POST", "/api/v1/auth/logout"},
		{"PATCH", "/api/v1/auth/password"},
		{"GET", "/api/v1/auth/sessions"},
		{"DELETE", "/api/v1/auth/sessions/nope"},
	} {
		cases = append(cases, routeCase{role: "", method: r.method, path: r.path, status: 401, want: noAuthHeader})
	}
	cases = append(cases,
		routeCase{role: "viewer", method: "GET", path: "/api/v1/account/permissions", status: 200},
		routeCase{role: "viewer", method: "GET", path: "/api/v1/account/pat", status: 200, want: `{"tokens":[]}`},
		routeCase{role: "viewer", method: "GET", path: "/api/v1/account/pat/nope", status: 404, want: `{"error":"pat not found"}`},
		routeCase{role: "viewer", method: "DELETE", path: "/api/v1/account/pat/nope", status: 204},
		routeCase{role: "viewer", method: "POST", path: "/api/v1/account/pat", body: `junk`, status: 400, want: `{"error":"invalid body"}`},
		routeCase{role: "viewer", method: "POST", path: "/api/v1/account/pat", body: `{}`, status: 400, want: `{"error":"name required"}`},
		routeCase{role: "viewer", method: "POST", path: "/api/v1/account/pat", body: `{"name":"t","scopes":["admin:users"]}`, status: 403,
			want: `{"error":"scope not held by caller: admin:users"}`},
		routeCase{role: "viewer", method: "GET", path: "/api/v1/auth/sessions", status: 200},
		routeCase{role: "viewer", method: "DELETE", path: "/api/v1/auth/sessions/nope", status: 404, want: `{"error":"not found"}`},
		routeCase{role: "viewer", method: "PATCH", path: "/api/v1/auth/password", body: `{"old_password":"wrong","new_password":"x"}`, status: 403,
			want: `{"error":"current password is incorrect"}`},
		routeCase{role: "", method: "GET", path: "/api/v1/auth/info", status: 200, want: `{"product":"platypus","admin_bootstrapped":true}`},
		routeCase{role: "", method: "POST", path: "/api/v1/auth/login", body: `{"username":"nobody","password":"x"}`, status: 401,
			want: `{"error":"invalid credentials"}`},
		routeCase{role: "", method: "POST", path: "/api/v1/auth/bootstrap", body: `{"secret":"boot-secret","username":"a","password":"b"}`, status: 409,
			want: `{"error":"already bootstrapped"}`},
		routeCase{role: "", method: "POST", path: "/api/v1/auth/refresh", status: 410},
		routeCase{role: "viewer", method: "POST", path: "/api/v1/auth/logout", status: 204},
		routeCase{role: "viewer", method: "GET", path: "/api/v1/auth/sessions", status: 401, want: `{"error":"invalid token"}`},
	)
	e.check(t, cases)
}
