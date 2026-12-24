package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/optoken"
	"github.com/WangYihang/Platypus/internal/pki"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
)

func projectsTestSetup(t *testing.T) (*gin.Engine, *storage.DB) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	t.Setenv(pki.KEKEnvVar, strings.Repeat("ab", 32))

	db, err := storage.Open(":memory:")
	if err != nil {
		t.Fatalf("storage.Open: %v", err)
	}
	t.Cleanup(func() { db.Close() })

	cache := optoken.NewCache(64, 30*time.Second)
	verifier := NewTokenVerifier(db, cache)
	rbac := NewRBAC(db, verifier)
	h := NewProjectsHandler(db)

	r := gin.New()
	RegisterV1ProjectsRoutes(r, h, rbac)
	return r, db
}

type projectBody struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Slug      string `json:"slug"`
	CreatedBy string `json:"created_by"`
}

func TestProjects_AdminCreatesAndLists(t *testing.T) {
	r, db := projectsTestSetup(t)
	admin := seedUserForAPITest(t, db, "admin", user.RoleAdmin)
	tok := mintBearerForUserID(t, db, admin.ID, user.RoleAdmin)

	w := probeReqWithPath(r, "POST", "/api/v1/projects", tok, map[string]string{
		"name": "Production", "slug": "prod",
	})
	if w.Code != http.StatusCreated {
		t.Fatalf("create: status=%d body=%s", w.Code, w.Body.String())
	}

	w = probeReqWithPath(r, "GET", "/api/v1/projects", tok, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("list: status=%d body=%s", w.Code, w.Body.String())
	}
	var resp struct {
		Projects []projectBody `json:"projects"`
	}
	_ = json.NewDecoder(w.Body).Decode(&resp)
	if len(resp.Projects) != 1 || resp.Projects[0].Slug != "prod" {
		t.Fatalf("listed: %+v", resp.Projects)
	}
}

// A project is created with its CA, or, when the CA cannot be
// created, not at all.
// The answer to creating a project is the project as it is stored, also in
// what the database chose.
func TestProjects_CreateAnswersTheStoredProject(t *testing.T) {
	r, db := projectsTestSetup(t)
	admin := seedUserForAPITest(t, db, "admin", user.RoleAdmin)
	tok := mintBearerForUserID(t, db, admin.ID, user.RoleAdmin)

	created := probeReqWithPath(r, "POST", "/api/v1/projects", tok, map[string]string{"name": "Production", "slug": "prod"})
	var p struct {
		ID              string `json:"id"`
		LogForwardLevel string `json:"log_forward_level"`
	}
	if err := json.Unmarshal(created.Body.Bytes(), &p); err != nil {
		t.Fatal(err)
	}
	if p.LogForwardLevel != "warn" {
		t.Errorf("log_forward_level = %q, want warn", p.LogForwardLevel)
	}
	stored := probeReqWithPath(r, "GET", "/api/v1/projects/"+p.ID, tok, nil)
	if stored.Code != http.StatusOK || created.Body.String() != stored.Body.String() {
		t.Errorf("created %s\nstored  %s", created.Body, stored.Body)
	}
}

func TestProjects_CreatedWithCA(t *testing.T) {
	r, db := projectsTestSetup(t)
	admin := seedUserForAPITest(t, db, "admin", user.RoleAdmin)
	tok := mintBearerForUserID(t, db, admin.ID, user.RoleAdmin)
	create := func(slug string) int {
		return probeReqWithPath(r, "POST", "/api/v1/projects", tok, map[string]string{"name": slug, "slug": slug}).Code
	}
	if code := create("prod"); code != http.StatusCreated {
		t.Fatalf("create: status=%d", code)
	}
	p, err := db.Projects().GetBySlug(testCtx(), "prod")
	if err != nil {
		t.Fatal(err)
	}
	if ca, err := db.ProjectCA().Get(testCtx(), p.ID); err != nil || ca.CreatedByUser != admin.ID {
		t.Fatalf("project CA = %+v, %v", ca, err)
	}

	t.Setenv(pki.KEKEnvVar, "")
	if code := create("nokey"); code != http.StatusServiceUnavailable {
		t.Fatalf("create without the CA key: status=%d; want 503", code)
	}
	if _, err := db.Projects().GetBySlug(testCtx(), "nokey"); err != storage.ErrNotFound {
		t.Fatalf("half-created project left behind: err=%v", err)
	}
}

func TestProjects_CreateForbiddenForNonAdmin(t *testing.T) {
	r, db := projectsTestSetup(t)
	bob := seedUserForAPITest(t, db, "bob", user.RoleOperator)
	tok := mintBearerForUserID(t, db, bob.ID, user.RoleOperator)

	w := probeReqWithPath(r, "POST", "/api/v1/projects", tok, map[string]string{
		"name": "Other", "slug": "other",
	})
	if w.Code != http.StatusForbidden {
		t.Fatalf("status=%d; want 403", w.Code)
	}
}

func TestProjects_ListForUserFiltersByMembership(t *testing.T) {
	r, db := projectsTestSetup(t)
	admin := seedUserForAPITest(t, db, "admin", user.RoleAdmin)
	bob := seedUserForAPITest(t, db, "bob", user.RoleOperator)

	// Admin creates two projects, adds bob to only one.
	prod := seedProjectForAPITest(t, db, "prod", admin)
	seedProjectForAPITest(t, db, "staging", admin)
	_ = db.Projects().AddMember(testCtx(), prod.ID, bob.ID, user.RoleOperator)

	bobTok := mintBearerForUserID(t, db, bob.ID, user.RoleOperator)
	w := probeReqWithPath(r, "GET", "/api/v1/projects", bobTok, nil)
	var resp struct {
		Projects []projectBody `json:"projects"`
	}
	_ = json.NewDecoder(w.Body).Decode(&resp)
	if len(resp.Projects) != 1 || resp.Projects[0].Slug != "prod" {
		t.Fatalf("bob sees: %+v; want [prod]", resp.Projects)
	}
}

func TestProjects_DeleteAdminOnly(t *testing.T) {
	r, db := projectsTestSetup(t)
	admin := seedUserForAPITest(t, db, "admin", user.RoleAdmin)
	bob := seedUserForAPITest(t, db, "bob", user.RoleOperator)
	p := seedProjectForAPITest(t, db, "prod", admin)

	bobTok := mintBearerForUserID(t, db, bob.ID, user.RoleOperator)
	w := probeReqWithPath(r, "DELETE", "/api/v1/projects/"+p.ID, bobTok, nil)
	if w.Code != http.StatusForbidden {
		t.Fatalf("bob delete status=%d; want 403", w.Code)
	}

	adminTok := mintBearerForUserID(t, db, admin.ID, user.RoleAdmin)
	w = probeReqWithPath(r, "DELETE", "/api/v1/projects/"+p.ID, adminTok, nil)
	if w.Code != http.StatusNoContent {
		t.Fatalf("admin delete status=%d body=%s", w.Code, w.Body.String())
	}
}

func TestProjects_MemberManagement(t *testing.T) {
	r, db := projectsTestSetup(t)
	admin := seedUserForAPITest(t, db, "admin", user.RoleAdmin)
	bob := seedUserForAPITest(t, db, "bob", user.RoleOperator)
	p := seedProjectForAPITest(t, db, "prod", admin)

	adminTok := mintBearerForUserID(t, db, admin.ID, user.RoleAdmin)

	// Add bob as operator.
	w := probeReqWithPath(r, "POST", "/api/v1/projects/"+p.ID+"/members", adminTok,
		map[string]string{"user_id": bob.ID, "role": "operator"})
	if w.Code != http.StatusNoContent {
		t.Fatalf("add member status=%d body=%s", w.Code, w.Body.String())
	}

	// List members includes bob.
	w = probeReqWithPath(r, "GET", "/api/v1/projects/"+p.ID+"/members", adminTok, nil)
	var resp struct {
		Members []struct {
			UserID   string `json:"user_id"`
			Username string `json:"username"`
			Role     string `json:"role"`
		} `json:"members"`
	}
	_ = json.NewDecoder(w.Body).Decode(&resp)
	if len(resp.Members) != 1 || resp.Members[0].UserID != bob.ID || resp.Members[0].Role != "operator" {
		t.Fatalf("members: %+v", resp.Members)
	}

	// Remove bob.
	w = probeReqWithPath(r, "DELETE", "/api/v1/projects/"+p.ID+"/members/"+bob.ID, adminTok, nil)
	if w.Code != http.StatusNoContent {
		t.Fatalf("remove status=%d body=%s", w.Code, w.Body.String())
	}
}

// A project admin (not global) can also manage members.
func TestProjects_ProjectAdminCanManageMembers(t *testing.T) {
	r, db := projectsTestSetup(t)
	globalAdmin := seedUserForAPITest(t, db, "root", user.RoleAdmin)
	alice := seedUserForAPITest(t, db, "alice", user.RoleOperator)
	bob := seedUserForAPITest(t, db, "bob", user.RoleOperator)
	p := seedProjectForAPITest(t, db, "prod", globalAdmin)

	// Make alice a project admin.
	_ = db.Projects().AddMember(testCtx(), p.ID, alice.ID, user.RoleAdmin)

	aliceTok := mintBearerForUserID(t, db, alice.ID, user.RoleOperator)
	w := probeReqWithPath(r, "POST", "/api/v1/projects/"+p.ID+"/members", aliceTok,
		map[string]string{"user_id": bob.ID, "role": "viewer"})
	if w.Code != http.StatusNoContent {
		t.Fatalf("project-admin add member status=%d body=%s", w.Code, w.Body.String())
	}
}

// Hosts are counted as the host list shows them: no pending or archived one,
// and only for who may read them.
func TestProjects_ListCountsHosts(t *testing.T) {
	r, db := projectsTestSetup(t)
	admin := seedUserForAPITest(t, db, "admin", user.RoleAdmin)
	bob := seedUserForAPITest(t, db, "bob", user.RoleOperator)
	prod := seedProjectForAPITest(t, db, "prod", admin)
	seedProjectForAPITest(t, db, "empty", admin)
	var hosts []*storage.Host
	for _, name := range []string{"on", "off", "pending", "archived"} {
		hosts = append(hosts, seedHostForSecurityTest(t, db, prod, name))
	}
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.ExecContext(testCtx(), q, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`UPDATE hosts SET approval_status = 'approved' WHERE id <> ?`, hosts[2].ID)
	exec(`UPDATE hosts SET approval_status = 'pending' WHERE id = ?`, hosts[2].ID)
	exec(`UPDATE hosts SET last_seen_at = ? WHERE id = ?`, time.Now().UTC().Add(-time.Hour), hosts[1].ID)
	exec(`UPDATE hosts SET archived_at = ? WHERE id = ?`, time.Now().UTC(), hosts[3].ID)
	if err := db.Roles().Create(testCtx(), &storage.Role{Slug: "blind", Name: "Blind", IsProject: true}, []string{"projects:read"}); err != nil {
		t.Fatal(err)
	}
	if err := db.Projects().AddMember(testCtx(), prod.ID, bob.ID, "blind"); err != nil {
		t.Fatal(err)
	}

	list := func(id string, role user.Role) string {
		w := probeReqWithPath(r, "GET", "/api/v1/projects", mintBearerForUserID(t, db, id, role), nil)
		var resp struct {
			Projects []struct {
				Slug   string `json:"slug"`
				Hosts  *int   `json:"host_count"`
				Online *int   `json:"online_count"`
			} `json:"projects"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
			t.Fatalf("%v: %s", err, w.Body)
		}
		got := map[string]string{}
		for _, p := range resp.Projects {
			got[p.Slug] = "none"
			if p.Hosts != nil && p.Online != nil {
				got[p.Slug] = fmt.Sprintf("%d/%d", *p.Online, *p.Hosts)
			}
		}
		return fmt.Sprint(got)
	}
	if got, want := list(admin.ID, user.RoleAdmin), "map[empty:0/0 prod:1/2]"; got != want {
		t.Errorf("admin sees %s, want %s", got, want)
	}
	if got, want := list(bob.ID, user.RoleOperator), "map[prod:none]"; got != want {
		t.Errorf("without hosts:read: %s, want %s", got, want)
	}
}
