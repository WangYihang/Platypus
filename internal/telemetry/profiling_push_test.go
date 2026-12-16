package telemetry

import (
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"sync"
	"testing"
)

// A real push to a fake Pyroscope ingest endpoint: profiles arrive
// labelled with service and version, with basic auth and the tenant
// header, and the stop function flushes and restores the runtime
// sampling rates.
func TestPyroscopePush(t *testing.T) {
	var mu sync.Mutex
	var names []string
	var auth, tenant string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if r.URL.Path == "/ingest" {
			names = append(names, r.URL.Query().Get("name"))
			u, p, _ := r.BasicAuth()
			auth, tenant = u+":"+p, r.Header.Get("X-Scope-OrgID")
		}
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(srv.Close)

	stop, err := StartProfiling(Profiling{
		URL: srv.URL, User: "user", Password: "secret", Tenant: "tenant-a",
		Service: ServiceServer, Version: "v1.2.3",
	})
	if err != nil {
		t.Fatal(err)
	}
	if runtime.SetMutexProfileFraction(-1) != MutexProfileFraction {
		t.Error("mutex profiling not enabled while pushing")
	}
	if err := stop(); err != nil {
		t.Fatalf("stop: %v", err)
	}
	if runtime.SetMutexProfileFraction(-1) != 0 {
		t.Error("mutex profiling left on after stop")
	}

	mu.Lock()
	defer mu.Unlock()
	if len(names) == 0 {
		t.Fatal("no profile pushed")
	}
	if !strings.HasPrefix(names[0], ServiceServer+"{") || !strings.Contains(names[0], ",version=v1.2.3") ||
		!strings.Contains(names[0], ",service="+ServiceServer) {
		t.Errorf("pushed name %q; want %s{...,service=%[2]s,version=v1.2.3}", names[0], ServiceServer)
	}
	if auth != "user:secret" || tenant != "tenant-a" {
		t.Errorf("auth %q tenant %q", auth, tenant)
	}
}
