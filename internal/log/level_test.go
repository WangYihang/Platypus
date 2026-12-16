package log

import (
	"context"
	"log/slog"
	"testing"
)

func TestSetLevel(t *testing.T) {
	defer SetLevel("info")
	for name, want := range map[string]slog.Level{
		"debug": slog.LevelDebug, "WARN": slog.LevelWarn, "error": slog.LevelError, "bogus": slog.LevelInfo,
	} {
		SetLevel(name)
		if !L.Enabled(context.Background(), want) || (want > slog.LevelDebug && L.Enabled(context.Background(), want-1)) {
			t.Errorf("SetLevel(%q): logger not at %v", name, want)
		}
	}
}
