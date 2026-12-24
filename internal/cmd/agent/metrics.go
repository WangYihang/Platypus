package agent

import (
	"context"
	"log/slog"
	"os"
	"time"

	"github.com/WangYihang/Platypus/internal/agent/agentmetrics"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/telemetry"
	"github.com/WangYihang/Platypus/pkg/version"
)

// startAgentMetrics builds the agent metrics, hooks them into the
// link lifecycle and, when --metrics-listen is set, serves them. A
// listener that cannot bind stops the agent: the operator asked for
// it explicitly.
func startAgentMetrics(ctx context.Context, logger *slog.Logger, addr string) *agentmetrics.Metrics {
	m := agentmetrics.New(version.Version)
	link.SetClientObserver(m.LinkObserver())
	if err := m.Serve(ctx, addr); err != nil {
		logger.Error("metrics listener failed", slog.String("error", err.Error()))
		os.Exit(1)
	}
	return m
}

// startAgentTelemetry starts tracing (only when OTEL_* is set in the
// agent's environment) and the Pyroscope push (only with
// --pyroscope-url); both are off by default, since agents run on
// customer machines. It returns the function that flushes and stops
// them. A setting that cannot be honoured stops the agent.
func startAgentTelemetry(ctx context.Context, logger *slog.Logger, prof telemetry.Profiling) func() {
	tracing, err := telemetry.SetupTracing(ctx, telemetry.ServiceAgent, version.Version)
	if err != nil {
		logger.Error("tracing setup failed", slog.String("error", err.Error()))
		os.Exit(1)
	}
	prof.Service, prof.Version = telemetry.ServiceAgent, version.Version
	stopProfiling, err := telemetry.StartProfiling(prof)
	if err != nil {
		logger.Error("profiling setup failed", slog.String("error", err.Error()))
		os.Exit(1)
	}
	return func() {
		_ = stopProfiling()
		flushCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		_ = tracing.Shutdown(flushCtx)
	}
}
