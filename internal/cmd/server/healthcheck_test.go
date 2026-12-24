package server

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/utils/config"
)

func TestReadyzURL(t *testing.T) {
	cases := []struct {
		name string
		cfg  config.Options
		want string
	}{
		{"ops listener", config.Options{MetricsListen: "0.0.0.0:9464", Listen: "0.0.0.0:9443"}, "http://127.0.0.1:9464/readyz"},
		{"ops listener, no host", config.Options{MetricsListen: ":9464"}, "http://127.0.0.1:9464/readyz"},
		{"ops listener, v6 wildcard", config.Options{MetricsListen: "[::]:9464"}, "http://[::1]:9464/readyz"},
		{"ops listener, loopback", config.Options{MetricsListen: "127.0.0.1:9464"}, "http://127.0.0.1:9464/readyz"},
		{"ops off: main listener", config.Options{MetricsListen: "off", Listen: "0.0.0.0:9443"}, "https://127.0.0.1:9443/readyz"},
		{"ops off, plain", config.Options{MetricsListen: "", Listen: "0.0.0.0:8080", ListenPlain: true}, "http://127.0.0.1:8080/readyz"},
	}
	for _, c := range cases {
		if got := readyzURL(&c.cfg); got != c.want {
			t.Errorf("%s: readyzURL = %q; want %q", c.name, got, c.want)
		}
	}
}

func TestRunHealthcheck(t *testing.T) {
	status := http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/readyz" {
			http.NotFound(w, r)
			return
		}
		w.WriteHeader(status)
	}))
	defer srv.Close()
	addr := strings.TrimPrefix(srv.URL, "http://")
	cfg := &config.Options{MetricsListen: addr}
	cmd := healthcheckCmd{Timeout: 2 * time.Second}

	var out bytes.Buffer
	if code := runHealthcheck(cfg, cmd, &out); code != 0 {
		t.Fatalf("ready server: exit %d (%s)", code, out.String())
	}
	status = http.StatusServiceUnavailable
	out.Reset()
	if code := runHealthcheck(cfg, cmd, &out); code != 1 || !strings.Contains(out.String(), "HTTP 503") {
		t.Fatalf("unready server: exit %d, %q", code, out.String())
	}
	srv.Close()
	out.Reset()
	if code := runHealthcheck(cfg, cmd, &out); code != 1 || !strings.Contains(out.String(), "unhealthy") {
		t.Fatalf("server down: exit %d, %q", code, out.String())
	}
}

// --url is the operator's own target: its certificate is verified.
func TestHealthcheckURLVerifiesTLS(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {}))
	defer srv.Close()
	var out bytes.Buffer
	code := runHealthcheck(&config.Options{}, healthcheckCmd{URL: srv.URL + "/readyz", Timeout: 2 * time.Second}, &out)
	if code != 1 || !strings.Contains(out.String(), "certificate") {
		t.Fatalf("self-signed --url: exit %d, %q; want a certificate error", code, out.String())
	}
}
