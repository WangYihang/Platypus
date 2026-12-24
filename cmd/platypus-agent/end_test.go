package main

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/WangYihang/Platypus/internal/agent/ending"
	"github.com/WangYihang/Platypus/pkg/options"
)

// A stopped agent stays stopped, also if the line that starts it at boot has a
// token. An install command starts it.
func TestStayStopped(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("nothing but the service starts at boot there")
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ending.StoppedFile), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	opts := &options.Options{DataDir: dir, Token: "plt_x"}
	t.Setenv("PLATYPUS_ARTIFACT_BASE", "")
	if !stayStopped(opts) {
		t.Error("a token alone starts it")
	}
	t.Setenv("PLATYPUS_ARTIFACT_BASE", "https://platypus.example")
	if stayStopped(opts) || ending.Stopped(dir) != "" {
		t.Error("an install command does not start it")
	}
}
