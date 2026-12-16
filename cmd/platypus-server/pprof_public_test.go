package main_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/api"
	"github.com/WangYihang/Platypus/internal/ops"
	"github.com/WangYihang/Platypus/internal/webui"
)

// pprof lives on the ops listener only. The public engine (built as
// main.go builds it: middleware, probes, SPA fallback) must not serve
// it, even though importing net/http/pprof registers it on
// http.DefaultServeMux.
func TestPprofNotOnPublicListener(t *testing.T) {
	engine := api.CreateRESTfulAPIServer()
	api.RegisterProbeRoutes(engine, ops.NewProbes())
	webui.RegisterRoutes(engine)

	markers := []string{"Types of profiles available", "goroutine profile:", "heap profile:", "go tool pprof"}
	for _, path := range []string{
		ops.PathPprof, ops.PathPprof + "heap?debug=1", ops.PathPprof + "goroutine?debug=1",
		ops.PathPprof + "cmdline", ops.PathPprof + "symbol",
	} {
		rec := httptest.NewRecorder()
		engine.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		for _, m := range markers {
			if strings.Contains(rec.Body.String(), m) {
				t.Errorf("public GET %s served pprof (%q)", path, m)
			}
		}
	}

	// The same paths do answer on the ops mux.
	rec := httptest.NewRecorder()
	ops.NewMux(nil, nil).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, ops.PathPprof, nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Types of profiles available") {
		t.Errorf("ops mux %s = %d", ops.PathPprof, rec.Code)
	}
}
