package api

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/WangYihang/Platypus/docs"
)

func getSwagger(path, accept string) *httptest.ResponseRecorder {
	r := CreateRESTfulAPIServer()
	RegisterSwaggerRoutes(r)
	req := httptest.NewRequest(http.MethodGet, path, nil)
	req.Header.Set("Accept-Encoding", accept)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func TestSwaggerDescription(t *testing.T) {
	if w := getSwagger("/swagger/doc.json", ""); w.Code != http.StatusOK || !bytes.Equal(w.Body.Bytes(), docs.SwaggerJSON) {
		t.Fatalf("status %d, %d bytes of %d", w.Code, w.Body.Len(), len(docs.SwaggerJSON))
	}
	w := getSwagger("/swagger/doc.json", "gzip")
	if w.Header().Get("Content-Encoding") != "gzip" || w.Body.Len()*5 > len(docs.SwaggerJSON) {
		t.Fatalf("%d bytes, headers %v", w.Body.Len(), w.Header())
	}
	zr, err := gzip.NewReader(w.Body)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := io.ReadAll(zr); err != nil || !bytes.Equal(got, docs.SwaggerJSON) {
		t.Fatalf("not the same description: %v", err)
	}
}

// Bookmarks of the Swagger UI, which is gone, lead to Help; nothing else does.
func TestSwaggerUILeadsToHelp(t *testing.T) {
	for path, want := range map[string]string{
		"/swagger":                   "/swagger/",
		"/swagger/":                  "/help/api-reference",
		"/swagger/index.html":        "/help/api-reference",
		"/swagger/swagger-ui.css":    "",
		"/swagger/index.html/nested": "",
	} {
		w := getSwagger(path, "")
		if got := w.Header().Get("Location"); got != want || (want == "") != (w.Code == http.StatusNotFound) {
			t.Errorf("%s: status %d, to %q; want %q", path, w.Code, got, want)
		}
	}
}
