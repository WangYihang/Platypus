package core

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/pkg/installbundle"
)

func TestServeInstallScript_BootstrapToken(t *testing.T) {
	gin.SetMode(gin.TestMode)
	const token = "plt_aaaaaaaaaaaaaaaaaaaa.aaaaaaaaaaaaaaaaaaaa"
	SetBootstrapInstall(token, func(context.Context) string { return "localhost:29443" })
	t.Cleanup(func() { SetBootstrapInstall("", nil) })
	SetInstallTrust(InstallTrust{
		ServerKey: func(context.Context) (string, error) { return testServerKey, nil },
		TLSCAPEM:  "ca-pem",
	})
	t.Cleanup(func() { SetInstallTrust(InstallTrust{}) })
	SetEnrollment(nil)
	t.Cleanup(func() { SetEnrollment(nil) })

	r := gin.New()
	r.GET("/api/v1/install/:token", (&Distributor{}).serveInstallScript)

	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet,
		"/api/v1/install/"+token+"?download_tls=insecure", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	for _, want := range []string{
		"AGENT_HOST='localhost'",
		"AGENT_PORT='29443'",
		"AGENT_TOKEN='" + token + "'",
		"AGENT_SERVER_KEY='" + testServerKey + "'",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("install script missing %q", want)
		}
	}

	for host, want := range map[string]int{"srv": 200, "srv:443": 200, "[::1]:443": 200, "srv:0": 400, "srv:x;y": 400} {
		rec = httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/api/v1/install/"+token, nil)
		req.Host = host
		r.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Errorf("Host %q: status = %d, want %d", host, rec.Code, want)
		}
	}
	SetBootstrapInstall(token, func(context.Context) string { return "localhost:x" })
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/install/"+token, nil))
	if rec.Code != http.StatusBadRequest {
		t.Errorf("a link with a bad port: status = %d, want 400", rec.Code)
	}
	SetBootstrapInstall(token, func(context.Context) string { return "localhost:29443" })

	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet,
		"/api/v1/install/"+token+"?format=bundle", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("bundle status = %d, body = %s", rec.Code, rec.Body.String())
	}
	b, err := installbundle.Decode(strings.TrimSpace(rec.Body.String()))
	if err != nil {
		t.Fatalf("Decode bundle: %v", err)
	}
	if b.Server != "localhost:29443" || b.PAT != token || b.ServerKey != testServerKey || b.TLSCAPEM != "ca-pem" {
		t.Errorf("bundle = %+v", *b)
	}
}
