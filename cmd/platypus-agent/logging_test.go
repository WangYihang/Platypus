package main

import (
	"io"
	"testing"

	"github.com/WangYihang/Platypus/internal/log"
)

// The agent logger tees every line at or above the forwarding level
// (warn by default) into the shipper.
func TestSetupLoggingTeesIntoShipper(t *testing.T) {
	logger, shipper := setupLogging(io.Discard, "text", "test-host")
	logger.Info("not forwarded at the default level")
	log.L.Warn("forwarded")
	if got := shipper.Stats().Buffered; got != 1 {
		t.Fatalf("buffered %d lines, want 1", got)
	}
}
