package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/optoken"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/storage/pgtest"
	"github.com/WangYihang/Platypus/internal/storage/storagetest"
	"github.com/WangYihang/Platypus/internal/user"
)

// onEachBackend runs test on a fresh SQLite and a fresh PostgreSQL
// database.
func onEachBackend(t *testing.T, test func(*testing.T, *storage.DB)) {
	t.Helper()
	for name, open := range map[string]func(*testing.T) (*storage.DB, error){
		"sqlite":   func(*testing.T) (*storage.DB, error) { return storage.Open(":memory:") },
		"postgres": func(t *testing.T) (*storage.DB, error) { return storage.OpenURL(pgtest.NewDatabase(t, "")) },
	} {
		t.Run(name, func(t *testing.T) {
			db, err := open(t)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = db.Close() })
			test(t, db)
		})
	}
}

// userChecks serves the user and role routes to callers with different
// global roles and scopes. Each caller has its own target, "lead-" and
// the caller: a global viewer and admin of project P.
type userChecks struct {
	*hostAuthzEnv
	db *storage.DB
}

func newUserChecks(t *testing.T, db *storage.DB) *userChecks {
	t.Helper()
	ctx := context.Background()
	root := seedUserForAPITest(t, db, "root", user.RoleAdmin)
	project := seedProjectForAPITest(t, db, "p", root)
	for name, role := range map[string]user.Role{
		"lead-manager": user.RoleAdmin, "lead-scoped": user.RoleAdmin, "lead-super": user.RoleAdmin, "reader": user.RoleViewer,
	} {
		u := seedUserForAPITest(t, db, name, user.RoleViewer)
		if err := db.Projects().AddMember(ctx, project.ID, u.ID, role); err != nil {
			t.Fatal(err)
		}
	}
	seedUserForAPITest(t, db, "plain", user.RoleViewer)

	perms := func(role user.Role, more ...authz.Action) []string {
		r, err := db.Roles().Get(ctx, string(role))
		if err != nil {
			t.Fatal(err)
		}
		out := slices.Clone(r.Permissions)
		for _, p := range more {
			out = append(out, string(p))
		}
		return out
	}
	// manager holds what an operator does and may manage users and roles.
	// super holds every permission, but is not the admin role.
	now := time.Now().UTC()
	for slug, held := range map[string][]string{
		"manager": perms(user.RoleOperator, authz.AdminUsers, authz.AdminRoles),
		"super":   perms(user.RoleAdmin),
	} {
		if err := db.Roles().Create(ctx, &storage.Role{Slug: slug, Name: slug, IsGlobal: true, CreatedAt: now, UpdatedAt: now}, held); err != nil {
			t.Fatal(err)
		}
	}
	e := &userChecks{db: db, hostAuthzEnv: &hostAuthzEnv{tokens: map[string]string{
		"root":    mintSessionForTest(t, db, root),
		"manager": mintSessionForTest(t, db, seedUserForAPITest(t, db, "mgr", "manager")),
		"super":   mintSessionForTest(t, db, seedUserForAPITest(t, db, "sup", "super")),
		"lead":    mintSessionForTest(t, db, &user.User{ID: "u-lead-super", Username: "lead-super", Role: user.RoleViewer}),
		"scoped": mintEnforcedPAT(t, db, root,
			perms(user.RoleViewer, authz.AdminUsers, authz.AdminRoles)),
	}}}
	rbac := NewRBAC(db, NewTokenVerifier(db, optoken.NewCache(64, 30*time.Second)))
	r := gin.New()
	RegisterV1UsersRoutes(r, NewUsersHandler(db), rbac)
	RegisterV1ProjectsRoutes(r, NewProjectsHandler(db), rbac)
	RegisterV1AdminRolesRoutes(r, NewAdminRolesHandler(db), rbac)
	e.srv = httptest.NewServer(r)
	t.Cleanup(e.srv.Close)
	return e
}

func (e *userChecks) passwordHash(t *testing.T, id string) string {
	t.Helper()
	u, err := e.db.Users().GetByID(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return u.PasswordHash
}

const newPassword = `{"password":"correct-horse-battery"}`

func TestChangingUsersChecksProjectRoles(t *testing.T) {
	onEachBackend(t, func(t *testing.T, db *storage.DB) {
		e := newUserChecks(t, db)
		callers := []string{"manager", "scoped", "super"}
		var cases []routeCase
		for _, caller := range callers {
			lead := "/api/v1/users/u-lead-" + caller
			cases = append(cases,
				routeCase{role: caller, method: "PATCH", path: lead, body: newPassword, status: http.StatusForbidden},
				routeCase{role: caller, method: "PATCH", path: lead, body: `{"role":"viewer","password":"correct-horse-battery"}`, status: http.StatusForbidden},
				routeCase{role: caller, method: "DELETE", path: lead, status: http.StatusForbidden},
				routeCase{role: caller, method: "PATCH", path: "/api/v1/users/u-plain", body: `{"role":"admin"}`, status: http.StatusForbidden},
			)
		}
		cases = append(cases,
			// Every permission is not the admin role.
			routeCase{role: "super", method: "PATCH", path: "/api/v1/users/u-root", body: newPassword, status: http.StatusForbidden},
			routeCase{role: "super", method: "POST", path: "/api/v1/users", body: `{"username":"n","password":"correct-horse","role":"admin"}`, status: http.StatusForbidden},
		)
		e.check(t, cases)
		for _, caller := range callers {
			if h := e.passwordHash(t, "u-lead-"+caller); h != storagetest.PasswordHash() {
				t.Fatalf("%s: a refused change was written", caller)
			}
		}
		lead := "/api/v1/users/u-lead-manager"
		// Still allowed: users without a project role above the caller's.
		e.check(t, []routeCase{
			{role: "manager", method: "PATCH", path: "/api/v1/users/u-plain", body: newPassword, status: http.StatusOK},
			{role: "scoped", method: "PATCH", path: "/api/v1/users/u-reader", body: newPassword, status: http.StatusOK},
			{role: "manager", method: "PATCH", path: lead, body: `{"role":"operator"}`, status: http.StatusOK},
			{role: "root", method: "PATCH", path: lead, body: newPassword, status: http.StatusOK},
			{role: "root", method: "DELETE", path: lead, status: http.StatusNoContent},
			{role: "manager", method: "DELETE", path: "/api/v1/users/u-plain", status: http.StatusNoContent},
		})
	})
}

func TestEditingRolesChecksProjectsUsingThem(t *testing.T) {
	onEachBackend(t, func(t *testing.T, db *storage.DB) {
		e := newUserChecks(t, db)
		viewer := "/api/v1/admin/roles/viewer"
		more := `{"permissions":["projects:read","hosts:read","hosts:exec"]}`
		e.check(t, []routeCase{
			{role: "manager", method: "PATCH", path: viewer, body: more, status: http.StatusForbidden},
			{role: "manager", method: "PATCH", path: viewer, body: `{"permissions":[]}`, status: http.StatusForbidden},
			{role: "scoped", method: "PATCH", path: viewer, body: more, status: http.StatusForbidden},
			// A role no member has.
			{role: "manager", method: "POST", path: "/api/v1/admin/roles", body: `{"slug":"r","name":"r","is_project":true,"permissions":["hosts:read"]}`, status: http.StatusCreated},
			{role: "manager", method: "PATCH", path: "/api/v1/admin/roles/r", body: `{"permissions":["hosts:exec"]}`, status: http.StatusOK},
			{role: "root", method: "PATCH", path: viewer, body: more, status: http.StatusOK},
		})
	})
}

// A user change is checked whole before anything is written.
func TestInvalidUserChangeWritesNothing(t *testing.T) {
	onEachBackend(t, func(t *testing.T, db *storage.DB) {
		e := newUserChecks(t, db)
		e.check(t, []routeCase{
			{role: "root", method: "PATCH", path: "/api/v1/users/u-plain", body: `{"role":"operator","password":""}`, status: http.StatusBadRequest},
			{role: "root", method: "PATCH", path: "/api/v1/users/u-plain", body: `{"role":"nope","password":"correct-horse"}`, status: http.StatusBadRequest},
		})
		u, err := db.Users().GetByID(context.Background(), "u-plain")
		if err != nil {
			t.Fatal(err)
		}
		if u.Role != user.RoleViewer || u.PasswordHash != storagetest.PasswordHash() {
			t.Fatalf("written: role %s, hash changed %v", u.Role, u.PasswordHash != storagetest.PasswordHash())
		}
	})
}
