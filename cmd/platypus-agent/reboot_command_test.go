package main

import (
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/pkg/options"
)

func TestPersistRebootCommandInsecure(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PLATYPUS_ARTIFACT_BASE", "https://example.test:443")
	t.Setenv("PLATYPUS_TMP_DIR", "/tmp")
	t.Setenv("PLATYPUS_CURL_BIN", "/usr/bin/curl")
	t.Setenv("PLATYPUS_DOWNLOAD_TLS", "insecure")
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	opts := &options.Options{DataDir: dir, RemoteHost: "example.test", RemotePort: 443}
	persistRebootCommand(logger, opts)
	data, err := os.ReadFile(filepath.Join(dir, "reboot-command"))
	if err != nil {
		t.Fatalf("read reboot-command: %v", err)
	}
	cmd := string(data)
	for _, want := range []string{
		"https://example.test:443/v1/artifacts/" + runtime.GOOS + "/" + runtime.GOARCH + "/latest",
		"-fsSL --tlsv1.2 -k",
		"/usr/bin/curl",
		"PLATYPUS_SERVER='example.test:443'",
		"--detach --self-delete",
		"mktemp \"$d/platypus-agent-XXXXXX\"",
	} {
		if !strings.Contains(cmd, want) {
			t.Errorf("reboot command missing %q:\n%s", want, cmd)
		}
	}
	if strings.ContainsAny(cmd, "\r\n") {
		t.Errorf("reboot command contains newline: %q", cmd)
	}
}

func TestPersistRebootCommandNoEnvIsNoop(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PLATYPUS_ARTIFACT_BASE", "")
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	persistRebootCommand(logger, &options.Options{DataDir: dir})
	if _, err := os.Stat(filepath.Join(dir, "reboot-command")); !os.IsNotExist(err) {
		t.Fatalf("reboot-command should not exist without bootstrap env, err=%v", err)
	}
}
