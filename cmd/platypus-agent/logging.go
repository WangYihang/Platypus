package main

import (
	"context"
	"log/slog"
	"os"

	"github.com/WangYihang/Platypus/internal/agent/logship"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/pkg/version"
)

// setupLogging installs the agent logger: JSON (or text, per
// --log-format) on stderr, with every line also offered to the log
// shipper, which forwards what the server's level asks for. It
// returns the logger and the shipper.
func setupLogging(format, hostname string) (*slog.Logger, *logship.Shipper) {
	shipper := logship.New(logship.Options{})
	log.SetHandler(shipper.Handler(log.NewHandler(os.Stderr, format)))
	// log.L (used by all internal/agent library code) gets stable
	// per-process fields up-front. agent_id is filled in once we've
	// loaded / enrolled an Identity — until then logs render without
	// it but at least carry service+hostname so cross-host log
	// aggregation can still bucket lines.
	log.SetBaseFields(
		"service", "platypus-agent",
		"hostname", hostname,
		"build_version", version.Version,
		"build_commit", version.Commit,
	)
	slog.SetDefault(log.L)
	return log.L, shipper
}

// startLogShipping forwards the shipper's buffer over link until the
// returned function is called (when the link ends). Lines still
// buffered then go out on the next link.
func startLogShipping(ctx context.Context, link logship.Opener, shipper *logship.Shipper) func() {
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		if err := shipper.Serve(ctx, link); err != nil {
			log.L.Debug("log forwarding stopped on this link", slog.String("error", err.Error()))
		}
	}()
	return func() {
		cancel()
		<-done
	}
}
