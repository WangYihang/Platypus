package api

import (
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestAcceptsGzip(t *testing.T) {
	for header, want := range map[string]bool{
		"":                        false,
		"gzip":                    true,
		"deflate, gzip;q=0.8":     true,
		"GZIP":                    true,
		"br, gzip;q=0":            false,
		"identity":                false,
		"x-gzip":                  false,
		"gzip ; q=0.000, deflate": false,
	} {
		if got := acceptsGzip(header); got != want {
			t.Errorf("acceptsGzip(%q) = %v; want %v", header, got, want)
		}
	}
}

func TestWriteInventoryJSON_Gzip(t *testing.T) {
	gin.SetMode(gin.TestMode)
	big := map[string]string{"data": strings.Repeat("PATH=/usr/bin ", 2000)}
	serve := func(acceptEncoding string, v any) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodGet, "/", nil)
		if acceptEncoding != "" {
			c.Request.Header.Set("Accept-Encoding", acceptEncoding)
		}
		writeInventoryJSON(c, v)
		return w
	}

	w := serve("gzip", big)
	if w.Code != http.StatusOK || w.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("code=%d encoding=%q", w.Code, w.Header().Get("Content-Encoding"))
	}
	if w.Body.Len() > 2000 {
		t.Fatalf("compressed body is %d bytes", w.Body.Len())
	}
	zr, err := gzip.NewReader(w.Body)
	if err != nil {
		t.Fatal(err)
	}
	plain, _ := io.ReadAll(zr)
	if !strings.HasPrefix(string(plain), `{"data":"PATH=/usr/bin`) {
		t.Fatalf("decoded body = %.40s", plain)
	}

	if w := serve("", big); w.Header().Get("Content-Encoding") != "" || !strings.HasPrefix(w.Body.String(), `{"data"`) {
		t.Fatal("no Accept-Encoding: body must be plain")
	}
	if w := serve("gzip", map[string]int{"n": 1}); w.Header().Get("Content-Encoding") != "" || w.Body.String() != `{"n":1}` {
		t.Fatalf("small body: encoding=%q body=%s", w.Header().Get("Content-Encoding"), w.Body.String())
	}
}
