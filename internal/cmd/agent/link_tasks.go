package agent

import (
	"context"
	"log/slog"

	"github.com/WangYihang/Platypus/internal/agent"
	"github.com/WangYihang/Platypus/internal/agent/usage"
	"github.com/WangYihang/Platypus/internal/log"
)

// startCertRenewal renews the agent's certificate over link while it
// is up (agent.CertRenewer); call the returned func when the link ends.
func startCertRenewal(ctx context.Context, sess agent.LinkOpener, identityDir string) func() {
	r := &agent.CertRenewer{Root: identityDir}
	return whileLinked(ctx, "certificate renewal", func(ctx context.Context) error { return r.Serve(ctx, sess) })
}

// startUsage sends what meter measures over link until the returned
// func is called.
func startUsage(ctx context.Context, sess usage.Opener, meter *usage.Meter) func() {
	return whileLinked(ctx, "usage reporting", func(ctx context.Context) error { return meter.Serve(ctx, sess) })
}

// whileLinked runs serve in the background; the returned func ends it and
// waits for it.
func whileLinked(ctx context.Context, what string, serve func(ctx context.Context) error) func() {
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		if err := serve(ctx); err != nil {
			log.L.Debug(what+" stopped on this link", slog.String("error", err.Error()))
		}
	}()
	return func() {
		cancel()
		<-done
	}
}
