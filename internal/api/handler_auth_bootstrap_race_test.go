package api

import (
	"fmt"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/bcrypt"

	"github.com/WangYihang/Platypus/internal/optoken"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
)

// TestBootstrap_ConcurrentCreatesOneAdmin: bootstraps racing on a
// fresh install create one admin; every other one gets 409.
func TestBootstrap_ConcurrentCreatesOneAdmin(t *testing.T) {
	user.SetPasswordHashCostForTest(t, bcrypt.MinCost)
	gin.SetMode(gin.TestMode)
	// A file database: several connections really run concurrently.
	db, err := storage.Open(t.TempDir() + "/race.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	h := NewAuthHandler(db, NewTokenVerifier(db, optoken.NewCache(64, 30*time.Second)), bootstrapSecret)
	r := gin.New()
	r.POST("/api/v1/auth/bootstrap", h.Bootstrap)

	const n = 12
	codes := make([]int, n)
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			w := jsonReq(t, r, "POST", "/api/v1/auth/bootstrap", map[string]string{
				"secret": bootstrapSecret, "username": fmt.Sprintf("admin%d", i), "password": "pw-long-enough",
			})
			codes[i] = w.Code
		}()
	}
	close(start)
	wg.Wait()
	ok := 0
	for i, c := range codes {
		switch c {
		case http.StatusOK, http.StatusCreated:
			ok++
		case http.StatusConflict:
		default:
			t.Errorf("bootstrap %d: status %d", i, c)
		}
	}
	if ok != 1 {
		t.Fatalf("%d bootstraps succeeded (%v), want exactly 1", ok, codes)
	}
	users, err := db.Users().List(t.Context())
	if err != nil || len(users) != 1 {
		t.Fatalf("users = %d (%v), want 1", len(users), err)
	}
}
