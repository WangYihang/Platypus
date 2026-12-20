package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
)

func TestInstallTrust(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	h := &InstallTokensHandler{}
	r.GET("/trust", h.Trust)

	core.SetInstallTrust(core.InstallTrust{})
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/trust", nil))
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("no key configured: status = %d, want 503", w.Code)
	}

	core.SetInstallTrust(core.InstallTrust{
		ServerKey: func(context.Context) (string, error) { return "the-key", nil },
		TLSCAPEM:  "the-ca",
	})
	t.Cleanup(func() { core.SetInstallTrust(core.InstallTrust{}) })
	w = httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/trust", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d", w.Code)
	}
	var got installTrustResponse
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.ServerKey != "the-key" || got.TLSCAPEM != "the-ca" {
		t.Fatalf("got %+v", got)
	}
}

// Issue refuses a server_endpoint the agent link would not answer.
func TestInstallIssue_RejectsUnservedHost(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, err := storage.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	admin := seedUserForAPITest(t, db, "admin", user.RoleAdmin)
	proj := seedProjectForAPITest(t, db, "prod", admin)
	r := gin.New()
	r.Use(func(c *gin.Context) {
		SetPrincipal(c, &Principal{UserID: admin.ID, Role: user.RoleAdmin})
	})
	h := (&InstallTokensHandler{db: db}).WithAllowedHosts(func(h string) bool { return h == "platypus.example.com" })
	r.POST("/projects/:pid/issue", h.Issue)
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/projects/"+proj.ID+"/issue",
		strings.NewReader(`{"server_endpoint":"other.example.com:443"}`))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400; body = %s", w.Code, w.Body.String())
	}
}
