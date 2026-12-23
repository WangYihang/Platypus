package mesh

import (
	"context"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"net"
	"strconv"
	"strings"
	"time"

	"github.com/grandcat/zeroconf"
)

const (
	mdnsService = "_platypus-mesh._tcp"
	mdnsDomain  = "local."
)

func (n *Node) runDiscovery(ctx context.Context) {
	if !n.cfg.discoveryLAN() {
		return
	}

	// We can only advertise if we have a listener.
	// If ListenAddr is ":0", ListenerAddr() will return the actual bound port
	// after ln.Serve starts. But n.Start calls ln.Serve in a goroutine.
	// We should wait a bit or use a more robust way.
	go func() {
		// Wait up to 5 seconds for the listener to be ready.
		for i := 0; i < 50; i++ {
			addr := n.ListenerAddr()
			if addr != "" {
				n.advertise(ctx, addr)
				return
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(100 * time.Millisecond):
			}
		}
		n.logger.Warn("mdns advertise: listener not ready after 5s, discovery disabled")
	}()

	go n.browse(ctx)
}

func (n *Node) advertise(ctx context.Context, addr string) {
	_, portStr, err := net.SplitHostPort(addr)
	if err != nil {
		n.logger.Error("mdns advertise: split host port", slog.String("error", err.Error()), slog.String("addr", addr))
		return
	}
	port, _ := strconv.Atoi(portStr)

	txt := []string{
		fmt.Sprintf("project_id=%s", n.cfg.ProjectID),
		fmt.Sprintf("role=%s", n.cfg.Role),
		fmt.Sprintf("bootstrap_service=%v", n.cfg.BootstrapEnabled),
	}

	server, err := zeroconf.Register(n.NodeID(), mdnsService, mdnsDomain, port, txt, nil)
	if err != nil {
		n.logger.Error("mdns register", slog.String("error", err.Error()))
		return
	}
	defer server.Shutdown()

	n.logger.Info("mdns advertising", slog.Int("port", port), slog.String("project_id", n.cfg.ProjectID))

	<-ctx.Done()
}

func (n *Node) browse(ctx context.Context) {
	n.logger.Info("mdns browsing started", slog.Duration("initial_interval", n.currentBrowseInterval()))

	// Initial scan
	n.doBrowse(ctx)

	for {
		// Re-read interval + enable flag each cycle so admin toggles
		// take effect without a restart.
		if !n.cfg.discoveryLAN() {
			// Poll at the current cadence until discovery is re-enabled.
			select {
			case <-ctx.Done():
				return
			case <-time.After(n.currentBrowseInterval()):
				continue
			}
		}
		interval := n.currentBrowseInterval()
		// Add up to 20% jitter to the interval
		// Spreading announce timings so peers do not synchronise.
		// Nothing here is a secret or a token.
		jitter := time.Duration(float64(interval) * 0.2 * (2.0*rand.Float64() - 1.0)) //nolint:gosec // G404: scheduling jitter, not security
		select {
		case <-ctx.Done():
			return
		case <-time.After(interval + jitter):
			n.doBrowse(ctx)
		}
	}
}

// currentBrowseInterval clamps the configured discovery interval to a
// 10s floor to avoid flooding the LAN on a misconfiguration.
func (n *Node) currentBrowseInterval() time.Duration {
	d := n.cfg.discoveryInterval()
	if d < 10*time.Second {
		return 30 * time.Second
	}
	return d
}

// logBrowseFailure logs the first of a row of failures as an error and the
// others at debug: a host without multicast fails in every cycle.
func (n *Node) logBrowseFailure(msg string, err error) {
	level := slog.LevelError
	if n.browseFailed {
		level = slog.LevelDebug
	}
	n.browseFailed = true
	n.logger.Log(context.Background(), level, msg, slog.String("error", err.Error()))
}

func (n *Node) doBrowse(ctx context.Context) {
	// Per-cycle context so zeroconf's internal goroutines (mainloop,
	// periodicQuery, two recv pumps for ipv4/ipv6) shut down at the
	// end of every browse window. Without this they ride the parent
	// ctx — which lives for the entire mesh node — and every cycle
	// (every 30s by default) leaks ~4 goroutines plus the multicast
	// socket handlers behind them. Over a day that turns into
	// thousands of stuck goroutines, which was the symptom we were
	// chasing.
	browseCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	resolver, err := zeroconf.NewResolver(nil)
	if err != nil {
		n.logBrowseFailure("mdns resolver", err)
		return
	}

	entries := make(chan *zeroconf.ServiceEntry)
	if err := resolver.Browse(browseCtx, mdnsService, mdnsDomain, entries); err != nil {
		n.logBrowseFailure("mdns browse", err)
		return
	}
	n.browseFailed = false

	// Give it some time to collect results (mDNS is somewhat asynchronous)
	timeout := time.After(5 * time.Second)

loop:
	for {
		select {
		case entry, ok := <-entries:
			if !ok {
				return
			}
			n.handleDiscoveryEntry(entry)
		case <-timeout:
			break loop
		case <-ctx.Done():
			break loop
		}
	}

	// Cancel zeroconf so its mainloop closes `entries` and tears down
	// the periodicQuery + recv goroutines. Drain `entries` until it
	// closes — mainloop may be blocked on a final send that won't
	// observe ctx.Done() until we read.
	cancel()
	for range entries {
	}
}

func (n *Node) handleDiscoveryEntry(entry *zeroconf.ServiceEntry) {
	if entry.Instance == n.NodeID() {
		return
	}

	// Parse TXT records for ProjectID
	var projectID string
	for _, t := range entry.Text {
		if strings.HasPrefix(t, "project_id=") {
			projectID = strings.TrimPrefix(t, "project_id=")
			break
		}
	}

	if projectID != n.cfg.ProjectID {
		return
	}

	// We found a peer in the same project!
	var addrs []string
	for _, ip := range entry.AddrIPv4 {
		addrs = append(addrs, net.JoinHostPort(ip.String(), strconv.Itoa(entry.Port)))
	}
	for _, ip := range entry.AddrIPv6 {
		addrs = append(addrs, net.JoinHostPort(ip.String(), strconv.Itoa(entry.Port)))
	}

	if len(addrs) == 0 {
		return
	}

	// If we don't have a link yet, tell the dialer to ensure we have one.
	if !n.hasLink(entry.Instance) {
		n.logger.Info("discovered lan peer", slog.String("peer", entry.Instance), slog.Any("addrs", addrs))
		n.dialer.EnsurePeer(context.Background(), entry.Instance, addrs)
	}
}
