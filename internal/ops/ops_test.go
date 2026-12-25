package ops

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

func TestListenEmptyIsDisabled(t *testing.T) {
	ln, err := Listen("")
	if ln != nil || err != nil {
		t.Fatalf("Listen(\"\") = %v, %v; want disabled", ln, err)
	}
}

func TestIsLoopback(t *testing.T) {
	cases := map[string]bool{
		"127.0.0.1:9464": true, "[::1]:9464": true, "localhost:9464": true, "127.1.2.3:1": true,
		"0.0.0.0:9464": false, ":9464": false, "[::]:9464": false, "10.0.0.1:9464": false,
		"example.com:9464": false, "garbage": false,
	}
	for addr, want := range cases {
		if got := IsLoopback(addr); got != want {
			t.Errorf("IsLoopback(%q) = %v; want %v", addr, got, want)
		}
	}
}

func TestReadyzReportsEachCheck(t *testing.T) {
	p := NewProbes(
		Check{Name: "good", Fn: func(context.Context) error { return nil }},
		Check{Name: "bad", Fn: func(context.Context) error { return errors.New("broken") }},
	)
	rec := httptest.NewRecorder()
	p.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, PathReadyz, nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("code = %d; want 503", rec.Code)
	}
	var rep Report
	if err := json.Unmarshal(rec.Body.Bytes(), &rep); err != nil {
		t.Fatal(err)
	}
	if rep.Status != StatusFail || rep.Checks["good"].Status != StatusOK ||
		rep.Checks["bad"].Status != StatusFail || rep.Checks["bad"].Error != "broken" {
		t.Errorf("report = %+v", rep)
	}
}

func TestCheckTimeoutApplies(t *testing.T) {
	p := NewProbes(Check{Name: "slow", Fn: func(ctx context.Context) error {
		<-ctx.Done()
		return ctx.Err()
	}})
	p.timeout = 10 * time.Millisecond
	if rep := p.Ready(context.Background()); rep.Status != StatusFail {
		t.Errorf("slow check = %+v; want fail after the timeout", rep)
	}
}

func TestCachedReusesResult(t *testing.T) {
	var calls atomic.Int32
	fn := Cached(time.Hour, func(context.Context) error { calls.Add(1); return nil })
	for range 5 {
		_ = fn(context.Background())
	}
	if calls.Load() != 1 {
		t.Errorf("underlying check ran %d times; want 1", calls.Load())
	}
}

func TestDataDirCheck(t *testing.T) {
	dir := t.TempDir()
	if err := DataDirCheck(dir, 0).Fn(context.Background()); err != nil {
		t.Errorf("writable dir: %v", err)
	}
	if m, _ := filepath.Glob(filepath.Join(dir, ".readyz-*")); len(m) != 0 {
		t.Errorf("probe left files behind: %v", m)
	}
	missing := filepath.Join(dir, "gone")
	err := DataDirCheck(missing, 0).Fn(context.Background())
	if err == nil || strings.Contains(err.Error(), dir) {
		t.Errorf("missing dir: err = %v; want a failure without the path", err)
	}
}

func TestMuxRoutes(t *testing.T) {
	reg := NewRegistry()
	c := prometheus.NewCounter(prometheus.CounterOpts{Name: "platypus_test_total", Help: "t"})
	reg.MustRegister(c)
	mux := NewMux(reg, NewProbes())
	for path, want := range map[string]string{
		PathMetrics: "platypus_test_total", PathLivez: `"ok"`, PathHealthz: `"ok"`, PathReadyz: `"ok"`,
	} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), want) {
			t.Errorf("%s = %d %q; want 200 containing %q", path, rec.Code, rec.Body.String(), want)
		}
	}
	// The agent's mux has no readiness checks.
	rec := httptest.NewRecorder()
	NewMux(reg, nil).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, PathReadyz, nil))
	if rec.Code != http.StatusNotFound {
		t.Errorf("readyz without probes = %d; want 404", rec.Code)
	}
}

func TestServeStopsWithContext(t *testing.T) {
	ln, err := Listen("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- Serve(ctx, ln, NewMux(nil, nil)) }()
	resp, err := http.Get("http://" + ln.Addr().String() + PathLivez) //nolint:noctx // test
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("Serve = %v; want nil on shutdown", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Serve did not return after cancel")
	}
}

// pprof is on the ops mux (the server's and, when enabled, the
// agent's), minus /cmdline, which would print the agent's command
// line and so possibly its install token.
func TestMuxServesPprof(t *testing.T) {
	mux := NewMux(nil, nil)
	for path, want := range map[string]int{
		PathPprof:                       http.StatusOK,
		PathPprof + "heap?debug=1":      http.StatusOK,
		PathPprof + "goroutine?debug=1": http.StatusOK,
		PathPprof + "allocs?debug=1":    http.StatusOK,
		PathPprof + "mutex?debug=1":     http.StatusOK,
		PathPprof + "block?debug=1":     http.StatusOK,
		PathPprof + "profile?seconds=1": http.StatusOK,
		PathPprof + "trace?seconds=0.1": http.StatusOK,
		PathPprof + "symbol":            http.StatusOK,
		PathPprof + "cmdline":           http.StatusNotFound,
	} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != want {
			t.Errorf("GET %s = %d; want %d", path, rec.Code, want)
		}
	}
}

// Over a real ops listener pprof answers, CPU profile included.
func TestServePprofOverListener(t *testing.T) {
	ln, err := Listen("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go func() { _ = Serve(ctx, ln, NewMux(nil, nil)) }()
	base := "http://" + ln.Addr().String()
	for path, want := range map[string]int{
		PathPprof + "goroutine?debug=1": http.StatusOK,
		PathPprof + "profile?seconds=1": http.StatusOK,
	} {
		resp, err := http.Get(base + path) //nolint:noctx // test
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != want {
			t.Errorf("GET %s = %d; want %d", path, resp.StatusCode, want)
		}
	}
}

// A check that is degraded leaves the server ready once it passed; one that
// fails does not, whatever else there is.
func TestDegraded(t *testing.T) {
	var full, down error
	p := NewProbes(Check{"full", func(context.Context) error { return full }}, Check{"down", func(context.Context) error { return down }})
	for _, step := range []struct {
		full, down error
		want       string
	}{
		{notWritable(syscall.ENOSPC), nil, StatusFail}, // it just started
		{nil, nil, StatusOK},
		{notWritable(syscall.ENOSPC), nil, StatusDegraded},
		{notWritable(syscall.ENOSPC), errors.New("down"), StatusFail},
		{notWritable(syscall.EACCES), nil, StatusFail},
	} {
		full, down = step.full, step.down
		if rep := p.Ready(t.Context()); rep.Status != step.want {
			t.Errorf("%v, %v: %+v, want %s", step.full, step.down, rep, step.want)
		}
	}
}
