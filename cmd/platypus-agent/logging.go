package main

import (
	"context"
	"io"
	"log/slog"

	"github.com/WangYihang/Platypus/internal/agent/logship"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/pkg/version"
)

// setupLogging installs the agent logger: JSON (or text, per
// --log-format) on w, with every line also offered to the log
// shipper, which forwards what the server's level asks for. It
// returns the logger and the shipper.
func setupLogging(w io.Writer, format, hostname string) (*slog.Logger, *logship.Shipper) {
	shipper := logship.New(logship.Options{})
	log.SetHandler(shipper.Handler(log.NewHandler(w, format)))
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
	return whileLinked(ctx, "log forwarding", func(ctx context.Context) error { return shipper.Serve(ctx, link) })
}
