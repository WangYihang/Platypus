// Package ops is the operational surface shared by the server and the
// agent: the internal "ops" HTTP listener (Prometheus /metrics today,
// pprof later), liveness / readiness probes, and the Prometheus
// registry both binaries build their metrics on.
//
// The ops listener is separate from the public listener on purpose:
// metrics describe the fleet (agent counts, plugin usage, error
// rates) and must not be reachable by whoever can reach the public
// port. Probes are cheap and reveal nothing sensitive, so they are
// served on both.
package ops

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

// Paths served by the ops mux and, for the probes, the public
// listener.
const (
	PathMetrics = "/metrics"
	PathLivez   = "/livez"
	PathReadyz  = "/readyz"
	PathHealthz = "/healthz" // alias of /livez
)

// NewRegistry returns a private Prometheus registry (never the global
// default one) with the Go runtime and process collectors registered.
func NewRegistry() *prometheus.Registry {
	reg := prometheus.NewRegistry()
	reg.MustRegister(
		collectors.NewGoCollector(),
		collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}),
	)
	return reg
}

// MetricsHandler serves reg in the Prometheus exposition format.
func MetricsHandler(reg *prometheus.Registry) http.Handler {
	return promhttp.HandlerFor(reg, promhttp.HandlerOpts{
		Registry:            reg, // promhttp_metric_handler_errors_total
		MaxRequestsInFlight: 4,
		Timeout:             10 * time.Second,
	})
}

// Mux is the ops listener's router. It is a plain http.ServeMux so
// later additions (pprof, #417) are one Handle call.
type Mux struct {
	*http.ServeMux
}

// NewMux returns an ops mux serving /metrics from reg plus the probes
// from probes (nil probes serves liveness only).
func NewMux(reg *prometheus.Registry, probes *Probes) *Mux {
	m := &Mux{ServeMux: http.NewServeMux()}
	if reg != nil {
		m.Handle("GET "+PathMetrics, MetricsHandler(reg))
	}
	m.HandleFunc("GET "+PathLivez, LivezHandler)
	m.HandleFunc("GET "+PathHealthz, LivezHandler)
	if probes != nil {
		m.Handle("GET "+PathReadyz, probes)
	}
	return m
}

// Listen opens the ops listener on addr. An empty addr means the ops
// listener is disabled: Listen returns (nil, nil).
func Listen(addr string) (net.Listener, error) {
	if addr == "" {
		return nil, nil
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("ops listener %s: %w", addr, err)
	}
	return ln, nil
}

// Serve serves h on ln until ctx ends, then shuts the server down.
// It returns nil on a clean shutdown.
func Serve(ctx context.Context, ln net.Listener, h http.Handler) error {
	srv := &http.Server{
		Handler:           h,
		ReadHeaderTimeout: 5 * time.Second,
		WriteTimeout:      30 * time.Second,
	}
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdownCtx)
	}()
	if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// IsLoopback reports whether addr (HOST:PORT) binds only the loopback
// interface: a loopback IP literal or "localhost". An empty host
// binds every interface and is not loopback.
func IsLoopback(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil || host == "" {
		return false
	}
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
