package page

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

func TestFallback(t *testing.T) {
	h := Fallback(fstest.MapFS{"index.html": {Data: []byte("the page")}})
	for _, tc := range []struct {
		method, path string
		status       int
	}{
		{http.MethodGet, "/projects/default/hosts/h1/timeline", http.StatusOK},
		{http.MethodGet, "/login", http.StatusOK},
		{http.MethodGet, "/assets/gone-1a2b.js", http.StatusNotFound},
		{http.MethodPost, "/login", http.StatusNotFound},
	} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(tc.method, tc.path, nil))
		if w.Code != tc.status || strings.Contains(w.Body.String(), "the page") != (tc.status == http.StatusOK) {
			t.Errorf("%s %s: %d %q", tc.method, tc.path, w.Code, w.Body)
		}
	}
}
