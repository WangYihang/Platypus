package core

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/core/artifact"
)

// With no source of agent binaries the distributor still answers, with
// 503 and the reason, so install links fail with a message.
func TestDistributorUnavailableStore(t *testing.T) {
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	d := &Distributor{Store: artifact.Unavailable{Reason: "dev build has no release"}}
	engine.GET("/v1/manifest/:channel", d.handleManifest)
	engine.GET("/v1/artifacts/:os/:arch/:version", d.handleArtifact)
	for _, path := range []string{"/v1/manifest/stable", "/v1/artifacts/linux/amd64/latest"} {
		rec := httptest.NewRecorder()
		engine.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), "dev build has no release") {
			t.Errorf("%s = %d %s", path, rec.Code, rec.Body.String())
		}
	}
}
