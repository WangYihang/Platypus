package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
)

// The legacy single-secret exchange (/api/v1/auth/token) only works on
// first run: once a user exists it is refused and its tokens die; its
// tokens expire; the secret is compared in constant time.

func legacySetup(t *testing.T) (*gin.Engine, *Auth, *storage.DB) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	db, err := storage.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	auth := NewAuth()
	auth.RefuseLegacyAfterBootstrap(db)
	r := gin.New()
	RegisterV1Routes(r, auth)
	return r, auth, db
}

func legacyExchange(t *testing.T, r http.Handler, secret string) *httptest.ResponseRecorder {
	t.Helper()
	return jsonReq(t, r, http.MethodPost, "/api/v1/auth/token", map[string]string{"secret": secret})
}

func legacyInfo(r http.Handler, token string) int {
	req := httptest.NewRequest(http.MethodGet, "/api/v1/info", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w.Code
}

func TestLegacyToken_RefusedOnceAUserExists(t *testing.T) {
	r, auth, db := legacySetup(t)
	w := legacyExchange(t, r, auth.GetSecret())
	if w.Code != http.StatusOK {
		t.Fatalf("first-run exchange: %d %s", w.Code, w.Body.String())
	}
	token := tokenFrom(t, w.Body.String())
	if code := legacyInfo(r, token); code != http.StatusOK {
		t.Fatalf("legacy token before bootstrap: %d", code)
	}

	if err := db.Users().Create(context.Background(), &user.User{
		ID: uuid.NewString(), Username: "alice", PasswordHash: "x", Role: user.RoleAdmin, CreatedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatal(err)
	}
	if w := legacyExchange(t, r, auth.GetSecret()); w.Code != http.StatusGone {
		t.Fatalf("exchange after bootstrap: %d %s, want 410", w.Code, w.Body.String())
	}
	if code := legacyInfo(r, token); code != http.StatusUnauthorized {
		t.Fatalf("legacy token issued before bootstrap still works after it: %d", code)
	}
}

func TestLegacyToken_WrongSecret(t *testing.T) {
	r, auth, _ := legacySetup(t)
	if w := legacyExchange(t, r, auth.GetSecret()+"x"); w.Code != http.StatusUnauthorized {
		t.Fatalf("wrong secret: %d", w.Code)
	}
	if w := legacyExchange(t, r, ""); w.Code != http.StatusUnauthorized {
		t.Fatalf("empty secret: %d", w.Code)
	}
}

func TestLegacyToken_Expires(t *testing.T) {
	r, auth, _ := legacySetup(t)
	now := time.Now()
	auth.now = func() time.Time { return now }
	token := tokenFrom(t, legacyExchange(t, r, auth.GetSecret()).Body.String())
	if code := legacyInfo(r, token); code != http.StatusOK {
		t.Fatalf("fresh token: %d", code)
	}
	now = now.Add(LegacyTokenTTL + time.Second)
	if code := legacyInfo(r, token); code != http.StatusUnauthorized {
		t.Fatalf("expired token: %d", code)
	}
}

func tokenFrom(t *testing.T, body string) string {
	t.Helper()
	const key = `"token":"`
	i := strings.Index(body, key)
	if i < 0 {
		t.Fatalf("no token in %s", body)
	}
	rest := body[i+len(key):]
	return rest[:strings.IndexByte(rest, '"')]
}

// A successful bootstrap runs the handler's bootstrapped hook (the
// server deletes bootstrap.secret there); a refused one does not.
func TestBootstrap_RunsBootstrappedHook(t *testing.T) {
	_, db := authTestSetup(t)
	calls := 0
	h := NewAuthHandler(db, nil, bootstrapSecret).OnBootstrapped(func() { calls++ })
	eng := gin.New()
	eng.POST("/api/v1/auth/bootstrap", h.Bootstrap)
	if w := jsonReq(t, eng, http.MethodPost, "/api/v1/auth/bootstrap", map[string]string{
		"secret": "wrong", "username": "alice", "password": "correct-horse",
	}); w.Code == http.StatusOK || calls != 0 {
		t.Fatalf("refused bootstrap: code %d, hook calls %d", w.Code, calls)
	}
	if w := jsonReq(t, eng, http.MethodPost, "/api/v1/auth/bootstrap", map[string]string{
		"secret": bootstrapSecret, "username": "alice", "password": "correct-horse",
	}); w.Code != http.StatusOK {
		t.Fatalf("bootstrap: %d %s", w.Code, w.Body.String())
	}
	if calls != 1 {
		t.Fatalf("hook calls = %d, want 1", calls)
	}
}
