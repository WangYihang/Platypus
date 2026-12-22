package webui

import (
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/gin-gonic/gin"
)

func init() {
	gin.SetMode(gin.TestMode)
}

// TestStubHTMLIsEmbedded pins the fallback embed: stub.html must be
// present with non-empty content so a fresh checkout's `go build`
// (no `task build -- ts`, dist/ holds only .gitkeep) still serves
// a useful "UI not embedded" page at /.
func TestStubHTMLIsEmbedded(t *testing.T) {
	if len(stubHTML) == 0 {
		t.Fatalf("stub.html is empty")
	}
	if !strings.Contains(string(stubHTML), "<html") {
		t.Fatalf("stub.html missing <html: %q", stubHTML)
	}
}

func newTestEngine(t *testing.T) *gin.Engine {
	t.Helper()
	e := gin.New()
	// Mimic main.go: register an API route first, then the webui
	// fallback. Verifies precedence with the explicit dummy /api/v1/echo.
	e.GET("/api/v1/echo", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"ok": true})
	})
	RegisterRoutes(e)
	return e
}

func TestRegisterRoutes_RootServesHTML(t *testing.T) {
	e := newTestEngine(t)
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	e.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("GET /: status %d, want 200", w.Code)
	}
	if ct := w.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
		t.Fatalf("GET /: Content-Type %q, want text/html...", ct)
	}
	if !strings.Contains(w.Body.String(), "<html") {
		t.Fatalf("GET /: body missing <html, got %q", w.Body.String())
	}
}

func TestRegisterRoutes_DeepLinkFallsBackToIndex(t *testing.T) {
	e := newTestEngine(t)
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/projects/foo/hosts", nil)
	e.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("deep link: status %d, want 200", w.Code)
	}
	if !strings.Contains(w.Body.String(), "<html") {
		t.Fatalf("deep link: body missing <html, got %q", w.Body.String())
	}
}

func TestRegisterRoutes_APIPrefixReturnsJSON404(t *testing.T) {
	e := newTestEngine(t)
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/missing", nil)
	e.ServeHTTP(w, req)

	if w.Code != http.StatusNotFound {
		t.Fatalf("api miss: status %d, want 404", w.Code)
	}
	if ct := w.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Fatalf("api miss: Content-Type %q, want application/json", ct)
	}
	if strings.Contains(w.Body.String(), "<html") {
		t.Fatalf("api miss leaked HTML body: %q", w.Body.String())
	}
}

func TestRegisterRoutes_APIPrefixDoesNotShadowRealRoute(t *testing.T) {
	e := newTestEngine(t)
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/echo", nil)
	e.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("real api: status %d, want 200", w.Code)
	}
	if !strings.Contains(w.Body.String(), `"ok":true`) {
		t.Fatalf("real api: body %q missing ok:true", w.Body.String())
	}
}

// An agent that asks for a path the server does not have must get an
// error, not the web UI: it would take the page for its new binary.
func TestRegisterRoutes_MachinePathsNeverGetThePage(t *testing.T) {
	e := newTestEngine(t)
	for _, path := range []string{
		"/v1/artifacts/linux/amd64/a%2Fb", "/v1/nothing", "/v1/", "/.well-known/oauth-protected-resource",
	} {
		w := httptest.NewRecorder()
		e.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		if ct := w.Header().Get("Content-Type"); w.Code != http.StatusNotFound || !strings.HasPrefix(ct, "application/json") {
			t.Errorf("%s = %d %s; want a 404 in JSON", path, w.Code, ct)
		}
	}
}

func TestRegisterRoutes_SwaggerPrefixReturnsJSON404(t *testing.T) {
	e := newTestEngine(t)
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/swagger/missing.json", nil)
	e.ServeHTTP(w, req)

	if w.Code != http.StatusNotFound {
		t.Fatalf("swagger miss: status %d, want 404", w.Code)
	}
	if strings.Contains(w.Body.String(), "<html") {
		t.Fatalf("swagger miss leaked HTML body: %q", w.Body.String())
	}
}

// Code is compressed for whoever takes it, a font is not, and a file that
// is not there stays a plain 404.
func TestServeFile_Compresses(t *testing.T) {
	code := strings.Repeat("export const answer = 42;\n", 500)
	files := fstest.MapFS{
		"assets/a.js":    {Data: []byte(code)},
		"assets/a.woff2": {Data: []byte(code)},
	}
	get := func(path, accept string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		c, e := gin.CreateTestContext(w)
		e.GET("/*path", func(c *gin.Context) { serveFile(c, files, c.Param("path")) })
		c.Request = httptest.NewRequest(http.MethodGet, path, nil)
		c.Request.Header.Set("Accept-Encoding", accept)
		e.ServeHTTP(w, c.Request)
		return w
	}
	for range 2 { // The second one comes from what the first one kept.
		w := get("/assets/a.js", "gzip, br")
		if w.Header().Get("Content-Encoding") != "gzip" || w.Header().Get("Vary") != "Accept-Encoding" || w.Body.Len() > len(code)/10 {
			t.Fatalf("code: headers %v, %d bytes", w.Header(), w.Body.Len())
		}
		zr, err := gzip.NewReader(w.Body)
		if err != nil {
			t.Fatal(err)
		}
		if got, err := io.ReadAll(zr); err != nil || string(got) != code {
			t.Fatalf("unpacked: %d bytes, %v", len(got), err)
		}
	}
	for path, accept := range map[string]string{"/assets/a.js": "", "/assets/a.woff2": "gzip"} {
		if w := get(path, accept); w.Header().Get("Content-Encoding") != "" || w.Body.String() != code {
			t.Errorf("%s with %q: headers %v", path, accept, w.Header())
		}
	}
	if w := get("/assets/b.js", "gzip"); w.Code != http.StatusNotFound || w.Header().Get("Content-Encoding") != "" || w.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("missing file: %d %v", w.Code, w.Header())
	}
}

func TestRegisterRoutes_AssetsAnswerHead(t *testing.T) {
	w := httptest.NewRecorder()
	newTestEngine(t).ServeHTTP(w, httptest.NewRequest(http.MethodHead, "/assets/gone.js", nil))
	if w.Code != http.StatusNotFound {
		t.Errorf("HEAD of a missing asset: status %d, want 404 as for GET", w.Code)
	}
}
