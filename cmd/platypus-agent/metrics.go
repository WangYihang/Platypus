package main

import (
	"context"
	"log/slog"
	"os"

	"github.com/WangYihang/Platypus/internal/agent/agentmetrics"
	"github.com/WangYihang/Platypus/internal/link"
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
