package api

import (
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/bcrypt"

	"github.com/WangYihang/Platypus/internal/optoken"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
)

func openSharedThrottleDBs(t *testing.T) (*storage.DB, *storage.DB) {
	t.Helper()
	path := t.TempDir() + "/shared-throttle.db"
	db1, err := storage.Open(path)
	if err != nil {
		t.Fatalf("storage.Open replica 1: %v", err)
	}
	t.Cleanup(func() { _ = db1.Close() })
	db2, err := storage.Open(path)
	if err != nil {
		t.Fatalf("storage.Open replica 2: %v", err)
	}
	t.Cleanup(func() { _ = db2.Close() })
	return db1, db2
}

func TestSharedLoginThrottle_StateSharedAcrossReplicas(t *testing.T) {
	db1, db2 := openSharedThrottleDBs(t)
	now := time.Unix(1_700_000_000, 0)
	lt1 := newSharedLoginThrottle(db1)
	lt2 := newSharedLoginThrottle(db2)
	lt1.now = func() time.Time { return now }
	lt2.now = func() time.Time { return now }

	// Five failures split across two replicas fill the per-address window.
	for i := 0; i < loginRateMaxFailures; i++ {
		lt := lt1
		if i%2 == 1 {
			lt = lt2
		}
		if !lt.Allow("10.0.0.7", "alice") {
			t.Fatalf("attempt %d refused before the limit", i)
		}
		lt.Record("10.0.0.7", "alice", false)
	}
	if lt2.Allow("10.0.0.7", "alice") {
		t.Fatal("address window not visible on replica 2")
	}
	if !lt1.Allow("10.0.0.8", "alice") {
		t.Fatal("other address should still be allowed")
	}

	// The rolling window slides on both replicas.
	now = now.Add(loginRateWindow + time.Second)
	if !lt2.Allow("10.0.0.7", "alice") {
		t.Fatal("address window did not slide on replica 2")
	}

	// Clear the address window's five failures before testing the username streak.
	lt1.Record("10.0.0.7", "alice", true)
	if !lt2.Allow("10.0.0.7", "alice") {
		t.Fatal("success did not clear the address window on replica 2")
	}

	// Username backoff counts failures across replicas, regardless of address.
	for i := 0; i < userFreeFailures; i++ {
		lt := lt1
		if i%2 == 1 {
			lt = lt2
		}
		lt.Record(fmt.Sprintf("10.1.0.%d", i), "alice", false)
	}
	if !lt1.Allow("10.1.1.1", "alice") {
		t.Fatal("free username failures should not lock")
	}
	lt1.Record("10.1.1.1", "alice", false)
	if lt2.Allow("10.1.1.2", "alice") {
		t.Fatal("username lock not visible on replica 2")
	}

	// A successful sign-in clears the username streak everywhere.
	now = now.Add(userBaseLock)
	if !lt2.Allow("10.1.1.2", "alice") {
		t.Fatal("username lock did not expire")
	}
	lt2.Record("10.1.1.2", "alice", true)
	lt1.Record("10.1.1.3", "alice", false)
	if !lt2.Allow("10.1.1.4", "alice") {
		t.Fatal("success did not clear the username streak on replica 2")
	}
}

func TestLogin_SharedThrottleBlocksAcrossReplicas(t *testing.T) {
	user.SetPasswordHashCostForTest(t, bcrypt.MinCost)
	gin.SetMode(gin.TestMode)
	db1, db2 := openSharedThrottleDBs(t)

	build := func(db *storage.DB) *gin.Engine {
		cache := optoken.NewCache(64, 30*time.Second)
		verifier := NewTokenVerifier(db, cache)
		h := NewAuthHandler(db, verifier, bootstrapSecret).UseSharedLoginThrottle(db)
		r := gin.New()
		pub := r.Group("/api/v1/auth")
		pub.POST("/bootstrap", h.Bootstrap)
		pub.POST("/login", h.Login)
		return r
	}
	r1, r2 := build(db1), build(db2)

	w := jsonReq(t, r1, "POST", "/api/v1/auth/bootstrap", map[string]string{
		"secret": bootstrapSecret, "username": "root", "password": "correct horse battery staple",
	})
	if w.Code != http.StatusOK {
		t.Fatalf("bootstrap status = %d, body %s", w.Code, w.Body.String())
	}

	for i := 0; i < loginRateMaxFailures; i++ {
		r := r1
		if i%2 == 1 {
			r = r2
		}
		w := jsonReq(t, r, "POST", "/api/v1/auth/login", map[string]string{
			"username": "root", "password": "wrong-password",
		})
		if w.Code != http.StatusUnauthorized {
			t.Fatalf("failed login %d status = %d, body %s", i, w.Code, w.Body.String())
		}
	}
	w = jsonReq(t, r2, "POST", "/api/v1/auth/login", map[string]string{
		"username": "root", "password": "correct horse battery staple",
	})
	if w.Code != http.StatusTooManyRequests {
		t.Fatalf("login on replica 2 after failures on replica 1 = %d, want 429; body %s", w.Code, w.Body.String())
	}
}

func TestSharedLoginThrottle_DatabaseErrorFailsClosed(t *testing.T) {
	db, err := storage.Open(":memory:")
	if err != nil {
		t.Fatalf("storage.Open: %v", err)
	}
	lt := newSharedLoginThrottle(db)
	if err := db.Close(); err != nil {
		t.Fatalf("db.Close: %v", err)
	}
	if lt.Allow("10.0.0.1", "alice") {
		t.Fatal("Allow returned true when the shared database is unavailable")
	}
	lt.Record("10.0.0.1", "alice", false)
}
