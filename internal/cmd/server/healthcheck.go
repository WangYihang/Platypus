package server

import (
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"net"
	"net/http"
	"time"

	"github.com/WangYihang/Platypus/internal/utils/config"
)

// healthcheckCmd is `platypus-server healthcheck`: one GET of /readyz
// on the running server, for container healthchecks in images that
// have no shell, curl or wget (the distroless image).
type healthcheckCmd struct {
	URL     string        `name:"url" placeholder:"URL" help:"Probe this URL instead of /readyz on the ops listener (--metrics-listen), or on --listen when the ops listener is off."`
	Timeout time.Duration `name:"timeout" default:"3s" help:"Give up after this long."`
}

// runHealthcheck probes the server and returns the exit code: 0 when
// it answers 200, 1 otherwise.
func runHealthcheck(cfg *config.Options, cmd healthcheckCmd, out io.Writer) int {
	url, own := cmd.URL, false
	if url == "" {
		url, own = readyzURL(cfg), true
	}
	ctx, cancel := context.WithTimeout(context.Background(), cmd.Timeout)
	defer cancel()
	status, err := probe(ctx, url, own)
	if err != nil {
		fmt.Fprintf(out, "unhealthy: %s: %v\n", url, err)
		return 1
	}
	if status != http.StatusOK {
		fmt.Fprintf(out, "unhealthy: %s: HTTP %d\n", url, status)
		return 1
	}
	return 0
}

// readyzURL is /readyz on the ops listener when it is on, else on the
// main listener (TLS unless --listen-plain), both via loopback.
func readyzURL(cfg *config.Options) string {
	if addr := cfg.MetricsAddr(); addr != "" {
		return "http://" + loopback(addr) + "/readyz"
	}
	scheme := "https"
	if cfg.ListenPlain {
		scheme = "http"
	}
	return scheme + "://" + loopback(cfg.Listen) + "/readyz"
}

// loopback rewrites a wildcard bind address (":9464", "0.0.0.0:9464",
// "[::]:9464") to the loopback address on the same port.
func loopback(addr string) string {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return addr
	}
	switch host {
	case "", "0.0.0.0":
		host = "127.0.0.1"
	case "::":
		host = "::1"
	}
	return net.JoinHostPort(host, port)
}

// probe GETs url and returns the status code. With own set, url is
// this server's loopback listener, whose certificate is the server's
// own (often self-signed): it is not verified, as the request never
// leaves this host. A --url given by the operator is verified.
func probe(ctx context.Context, url string, own bool) (int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return 0, err
	}
	client := &http.Client{Transport: &http.Transport{
		Proxy:           nil,
		TLSClientConfig: &tls.Config{InsecureSkipVerify: own}, //nolint:gosec // loopback probe of our own listener
	}}
	resp, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	return resp.StatusCode, nil
}
