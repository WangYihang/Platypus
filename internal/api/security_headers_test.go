package api

import (
	"io"
	"mime"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

// TestSecurityHeaders_EveryResponse: API routes, unknown paths and the
// SPA fallback all carry the hardening headers.
func TestSecurityHeaders_EveryResponse(t *testing.T) {
	r := CreateRESTfulAPIServer()
	r.GET("/api/v1/thing", func(c *gin.Context) { c.JSON(http.StatusOK, gin.H{}) })
	r.NoRoute(func(c *gin.Context) { c.Data(http.StatusOK, "text/html", []byte("<html></html>")) })

	for _, p := range []string{"/api/v1/thing", "/", "/projects/x/hosts", "/api/v1/missing"} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, p, nil))
		h := w.Header()
		csp := h.Get("Content-Security-Policy")
		for _, want := range []string{"default-src 'self'", "script-src 'self' 'wasm-unsafe-eval';", "frame-ancestors 'none'", "object-src 'none'", "base-uri 'none'"} {
			if !strings.Contains(csp, want) {
				t.Errorf("%s: CSP %q lacks %q", p, csp, want)
			}
		}
		if strings.Contains(strings.SplitN(strings.SplitN(csp, "script-src", 2)[1], ";", 2)[0], "unsafe-inline") {
			t.Errorf("%s: script-src allows inline script: %q", p, csp)
		}
		if got := h.Get("X-Frame-Options"); got != "DENY" {
			t.Errorf("%s: X-Frame-Options = %q", p, got)
		}
		if got := h.Get("X-Content-Type-Options"); got != "nosniff" {
			t.Errorf("%s: X-Content-Type-Options = %q", p, got)
		}
		if got := h.Get("Cross-Origin-Opener-Policy"); got != "same-origin" {
			t.Errorf("%s: Cross-Origin-Opener-Policy = %q", p, got)
		}
		if got := h.Get("Referrer-Policy"); got != "same-origin" {
			t.Errorf("%s: Referrer-Policy = %q", p, got)
		}
	}
}

// TestSecurityHeaders_SwaggerKeepsFramingBan: the swagger UI gets the
// inline script it needs but still may not be framed.
func TestSecurityHeaders_SwaggerKeepsFramingBan(t *testing.T) {
	r := CreateRESTfulAPIServer()
	RegisterSwaggerRoutes(r)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/swagger/index.html", nil))
	csp := w.Header().Get("Content-Security-Policy")
	if !strings.Contains(csp, "frame-ancestors 'none'") || w.Header().Get("X-Frame-Options") != "DENY" {
		t.Fatalf("swagger headers: CSP=%q XFO=%q", csp, w.Header().Get("X-Frame-Options"))
	}
}

func TestFileAttachment(t *testing.T) {
	for in, want := range map[string]string{
		"/etc/passwd":            "passwd",
		"/tmp/a b\".html":        "a b\".html",
		`C:\Users\x\report.pdf`:  "report.pdf",
		"/":                      "download",
		"":                       "download",
		"/srv/\u00e9t\u00e9.txt": "\u00e9t\u00e9.txt",
	} {
		v := fileAttachment(in)
		disp, params, err := mime.ParseMediaType(v)
		if err != nil || disp != "attachment" || params["filename"] != want {
			t.Errorf("fileAttachment(%q) = %q (parsed %q %v %v); want attachment filename %q", in, v, disp, params, err, want)
		}
	}
}

// TestFileRead_IsAttachment: /fs/read, ranged or not, is always
// served as a download, so a host file cannot render as a page of the
// server's origin.
func TestFileRead_IsAttachment(t *testing.T) {
	a := newRangeAgent(t, "agent-attachment")
	srv := mountRangeRoutes(t, a)
	for _, rng := range []string{"", "bytes=0-9"} {
		resp := fsReadGet(t, srv.URL, a.fixture.URL("/fs/read?path=/var/www/evil.html"), a.fixture.Token, rng)
		_, _ = io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if got := resp.Header.Get("Content-Disposition"); got != `attachment; filename=evil.html` {
			t.Errorf("range %q: Content-Disposition = %q", rng, got)
		}
		if got := resp.Header.Get("Content-Type"); got != "application/octet-stream" {
			t.Errorf("range %q: Content-Type = %q", rng, got)
		}
	}
}
