package api

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/optoken"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
)

// Every revocation path must clear the REST token verification cache,
// so the revoked token is refused on the very next request rather
// than after the cache TTL. Each test primes the cache with a
// successful request first; the TTL is an hour so only an explicit
// invalidation can make the next request fail.

type revocationEnv struct {
	engine   *gin.Engine
	db       *storage.DB
	verifier *TokenVerifier
	cache    *optoken.Cache
	auth     *Auth
}

// newRevocationEnv wires the auth, users and PAT routes the way
// internal/server does.
func newRevocationEnv(t *testing.T) *revocationEnv {
	t.Helper()
	gin.SetMode(gin.TestMode)
	db, err := storage.Open(":memory:")
	if err != nil {
		t.Fatalf("storage.Open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	cache := optoken.NewCache(64, time.Hour)
	verifier := NewTokenVerifier(db, cache)
	auth := NewAuth()
	auth.SetOpaqueVerifier(verifier)
	rbac := NewRBAC(db, verifier)
	authH := NewAuthHandler(db, verifier, "seekret").WithCodes(auth.Codes())
	usersH := NewUsersHandler(db).WithUserChangeHook(verifier.InvalidateUser)

	engine := CreateRESTfulAPIServer()
	RegisterV1AuthRoutes(engine, authH, usersH, rbac)
	RegisterV1AccountPATRoutes(engine, NewAccountPATHandler(db, verifier), rbac)
	return &revocationEnv{engine: engine, db: db, verifier: verifier, cache: cache, auth: auth}
}

func (e *revocationEnv) seedUser(t *testing.T, role user.Role) *user.User {
	t.Helper()
	hash, err := user.HashPassword("old-password")
	if err != nil {
		t.Fatal(err)
	}
	u := &user.User{
		ID:           uuid.NewString(),
		Username:     "u-" + uuid.NewString()[:8],
		PasswordHash: hash,
		Role:         role,
		CreatedAt:    time.Now().UTC(),
	}
	if err := e.db.Users().Create(testCtx(), u); err != nil {
		t.Fatalf("create user: %v", err)
	}
	return u
}

// expect asserts the status of one request.
func (e *revocationEnv) expect(t *testing.T, want int, method, path, bearer string, body any) {
	t.Helper()
	w := probeReqWithPath(e.engine, method, path, bearer, body)
	if w.Code != want {
		t.Fatalf("%s %s: status=%d want %d body=%s", method, path, w.Code, want, w.Body.String())
	}
}

// primed asserts bearer works and is now in the verification cache.
func (e *revocationEnv) primed(t *testing.T, bearer, path string) {
	t.Helper()
	e.expect(t, http.StatusOK, "GET", path, bearer, nil)
	if e.cache.Len() == 0 {
		t.Fatal("cache not primed")
	}
}

func tokenIDOf(t *testing.T, raw string) string {
	t.Helper()
	_, prefix, ok := optoken.DetectKind(raw)
	if !ok {
		t.Fatalf("not an opaque token: %q", raw)
	}
	id, _, err := optoken.Parse(raw, prefix)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

const sessionsPath = "/api/v1/auth/sessions"

func TestRevocation_Logout(t *testing.T) {
	e := newRevocationEnv(t)
	tok := mintSessionForTest(t, e.db, e.seedUser(t, user.RoleViewer))
	e.primed(t, tok, sessionsPath)

	e.expect(t, http.StatusNoContent, "POST", "/api/v1/auth/logout", tok, nil)
	e.expect(t, http.StatusUnauthorized, "GET", sessionsPath, tok, nil)
}

func TestRevocation_SessionRevoke(t *testing.T) {
	e := newRevocationEnv(t)
	u := e.seedUser(t, user.RoleViewer)
	a, b := mintSessionForTest(t, e.db, u), mintSessionForTest(t, e.db, u)
	e.primed(t, b, sessionsPath)

	e.expect(t, http.StatusNoContent, "DELETE", sessionsPath+"/"+tokenIDOf(t, b), a, nil)
	e.expect(t, http.StatusUnauthorized, "GET", sessionsPath, b, nil)
	e.expect(t, http.StatusOK, "GET", sessionsPath, a, nil)
}

func TestRevocation_PATRevoke(t *testing.T) {
	e := newRevocationEnv(t)
	sess := mintSessionForTest(t, e.db, e.seedUser(t, user.RoleAdmin))
	w := probeReqWithPath(e.engine, "POST", "/api/v1/account/pat", sess, map[string]any{"name": "ci"})
	if w.Code != http.StatusCreated {
		t.Fatalf("issue pat: %d %s", w.Code, w.Body.String())
	}
	var issued struct {
		TokenID string `json:"token_id"`
		Token   string `json:"token"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &issued); err != nil {
		t.Fatal(err)
	}
	e.primed(t, issued.Token, "/api/v1/account/pat")

	e.expect(t, http.StatusNoContent, "DELETE", "/api/v1/account/pat/"+issued.TokenID, sess, nil)
	e.expect(t, http.StatusUnauthorized, "GET", "/api/v1/account/pat", issued.Token, nil)
}

func TestRevocation_OwnPasswordChange(t *testing.T) {
	e := newRevocationEnv(t)
	u := e.seedUser(t, user.RoleViewer)
	current, other := mintSessionForTest(t, e.db, u), mintSessionForTest(t, e.db, u)
	e.primed(t, other, sessionsPath)

	e.expect(t, http.StatusNoContent, "PATCH", "/api/v1/auth/password", current,
		map[string]string{"old_password": "old-password", "new_password": "new-password"})
	e.expect(t, http.StatusUnauthorized, "GET", sessionsPath, other, nil)
	e.expect(t, http.StatusOK, "GET", sessionsPath, current, nil)
}

func TestRevocation_AdminPasswordReset(t *testing.T) {
	e := newRevocationEnv(t)
	admin := mintSessionForTest(t, e.db, e.seedUser(t, user.RoleAdmin))
	target := e.seedUser(t, user.RoleOperator)
	tok := mintSessionForTest(t, e.db, target)
	e.primed(t, tok, sessionsPath)

	e.expect(t, http.StatusOK, "PATCH", "/api/v1/users/"+target.ID, admin, map[string]string{"password": "reset-password"})
	e.expect(t, http.StatusUnauthorized, "GET", sessionsPath, tok, nil)
}

func TestRevocation_AdminRoleChange(t *testing.T) {
	e := newRevocationEnv(t)
	admin := mintSessionForTest(t, e.db, e.seedUser(t, user.RoleAdmin))
	target := e.seedUser(t, user.RoleAdmin)
	tok := mintSessionForTest(t, e.db, target)
	e.primed(t, tok, "/api/v1/users")

	e.expect(t, http.StatusOK, "PATCH", "/api/v1/users/"+target.ID, admin, map[string]string{"role": "viewer", "account_password": "old-password"})
	e.expect(t, http.StatusForbidden, "GET", "/api/v1/users", tok, nil)
	// The session itself survives a demotion.
	e.expect(t, http.StatusOK, "GET", sessionsPath, tok, nil)
}

func TestRevocation_UserDelete(t *testing.T) {
	e := newRevocationEnv(t)
	admin := mintSessionForTest(t, e.db, e.seedUser(t, user.RoleAdmin))
	target := e.seedUser(t, user.RoleOperator)
	tok := mintSessionForTest(t, e.db, target)
	e.primed(t, tok, sessionsPath)

	e.expect(t, http.StatusNoContent, "DELETE", "/api/v1/users/"+target.ID, admin, nil)
	e.expect(t, http.StatusUnauthorized, "GET", sessionsPath, tok, nil)
}

// A WebSocket ticket minted with a token must die with the token, or
// it could open a /notify socket after the revocation.
func TestRevocation_DropsWSTickets(t *testing.T) {
	e := newRevocationEnv(t)
	u := e.seedUser(t, user.RoleViewer)
	tok := mintSessionForTest(t, e.db, u)
	p, reason, err := e.verifier.Verify(testCtx(), tok, "192.0.2.1")
	if err != nil || reason != "success" {
		t.Fatalf("verify: %v %s", err, reason)
	}
	other := &Principal{TokenID: "other", UserID: "someone-else"}

	byToken, byUser, kept := e.auth.IssueWSTicketFor(p), e.auth.IssueWSTicketFor(p), e.auth.IssueWSTicketFor(other)
	legacy := e.auth.IssueWSTicket()

	e.verifier.Invalidate(p.TokenID)
	if _, ok := e.auth.ConsumeWSTicketPrincipal(byToken); ok {
		t.Fatal("ticket survived token invalidation")
	}
	e.verifier.InvalidateUser(u.ID)
	if _, ok := e.auth.ConsumeWSTicketPrincipal(byUser); ok {
		t.Fatal("ticket survived user invalidation")
	}
	if _, ok := e.auth.ConsumeWSTicketPrincipal(kept); !ok {
		t.Fatal("another user's ticket was dropped")
	}
	if !e.auth.ConsumeWSTicket(legacy) {
		t.Fatal("legacy ticket was dropped")
	}
}

// Role permission edits clear the cached scopes of the role's holders.
func TestRevocation_RolePermissionEdit(t *testing.T) {
	e := newRevocationEnv(t)
	tok := mintSessionForTest(t, e.db, e.seedUser(t, user.RoleViewer))
	before, _, err := e.verifier.Verify(testCtx(), tok, "192.0.2.1")
	if err != nil {
		t.Fatal(err)
	}
	role, err := e.db.Roles().Get(testCtx(), "viewer")
	if err != nil {
		t.Fatal(err)
	}
	if len(role.Permissions) < 2 {
		t.Fatalf("viewer has too few permissions to drop one: %v", role.Permissions)
	}
	// The edit goes through the role operation, which runs the hook.
	rolesH := NewAdminRolesHandler(e.db).WithRoleChangeHook(e.verifier.InvalidateRole)
	admin := &operations.Caller{UserID: "global-admin", Role: user.RoleAdmin, Origin: operations.OriginREST}
	perms := role.Permissions[1:]
	if _, err := rolesH.ops.UpdateRole.Do(testCtx(), admin, &operations.UpdateRoleRequest{Slug: "viewer", Permissions: &perms}); err != nil {
		t.Fatal(err)
	}

	after, _, err := e.verifier.Verify(testCtx(), tok, "192.0.2.1")
	if err != nil {
		t.Fatal(err)
	}
	if len(after.Scopes) != len(before.Scopes)-1 {
		t.Fatalf("scopes after edit = %v, want one fewer than %v", after.Scopes, before.Scopes)
	}
}
