package api

import (
	"net/http"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/optoken"
	"github.com/WangYihang/Platypus/internal/user"
)

// authWithSession is an Auth as the server makes it, and the token of a user
// who is signed in.
func authWithSession(t *testing.T) (*Auth, *TokenVerifier, string) {
	t.Helper()
	_, db := authTestSetup(t)
	auth, verifier := NewAuth(), NewTokenVerifier(db, optoken.NewCache(64, 30*time.Second))
	auth.SetOpaqueVerifier(verifier)
	return auth, verifier, mintSessionForTest(t, db, seedUserForAPITest(t, db, "alice", user.RoleViewer))
}

func TestAuthSecretCheck(t *testing.T) {
	auth := NewAuth()
	secret := auth.GetSecret()
	if secret == "" {
		t.Fatal("expected non-empty secret")
	}
	if len(secret) != 64 { // 32 bytes = 64 hex chars
		t.Fatalf("expected 64 char secret, got %d", len(secret))
	}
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
