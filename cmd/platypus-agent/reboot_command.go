package main

import (
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/WangYihang/Platypus/internal/agent"
	"github.com/WangYihang/Platypus/pkg/options"
)

// persistRebootCommand writes the shell command the cron-reboot plugin
// installs as an @reboot job. The bootstrap script exports the artifact
// base URL, temp directory and TLS download mode; we turn those into a
// self-contained command that re-downloads the agent artifact with curl,
// starts it detached and removes the temp binary again. No install token
// is embedded: after enrollment the persisted identity authenticates the
// agent.
func persistRebootCommand(logger *slog.Logger, opts *options.Options) {
	base := strings.TrimSpace(os.Getenv("PLATYPUS_ARTIFACT_BASE"))
	if base == "" {
		// Not launched by the bootstrap script; leave any existing
		// file untouched.
		return
	}
	if !strings.HasPrefix(base, "https://") || strings.ContainsAny(base, "\r\n\t ") {
		logger.Warn("reboot command: ignoring invalid artifact base", slog.String("value", base))
		return
	}
	identityDir := agent.ResolveIdentityDir(opts.DataDir)
	if err := os.MkdirAll(identityDir, 0o700); err != nil {
		logger.Warn("reboot command: create state dir failed", slog.String("error", err.Error()))
		return
	}

	tmpDir := envOrDefault("PLATYPUS_TMP_DIR", os.TempDir())
	curlBin := envOrDefault("PLATYPUS_CURL_BIN", "curl")
	tlsFlags := rebootTLSFlags(logger, opts, identityDir)
	pathPrefix := ""
	if p := os.Getenv("PLATYPUS_BOOTSTRAP_PATH"); p != "" && !strings.ContainsAny(p, "\r\n") {
		pathPrefix = "export PATH=" + shellQuoteArg(p) + "; "
	}

	url := strings.TrimRight(base, "/") + "/v1/artifacts/" + runtime.GOOS + "/" + runtime.GOARCH + "/latest"
	endpoint := fmt.Sprintf("%s:%d", opts.RemoteHost, opts.RemotePort)
	cmd := fmt.Sprintf(
		`%sd=%s; b=$(mktemp "$d/platypus-agent-XXXXXX") || exit 1; %s -fsSL --tlsv1.2%s %s -o "$b" || { rm -f "$b"; exit 1; }; chmod 700 "$b" || { rm -f "$b"; exit 1; }; export PLATYPUS_SERVER=%s; exec "$b" --detach --self-delete`,
		pathPrefix, shellQuoteArg(tmpDir), shellQuoteArg(curlBin), tlsFlags, shellQuoteArg(url), shellQuoteArg(endpoint),
	)
	if strings.ContainsAny(cmd, "\r\n") {
		logger.Warn("reboot command: refusing command containing newline")
		return
	}
	path := filepath.Join(identityDir, "reboot-command")
	if err := writeFileAtomic0600(path, []byte(cmd)); err != nil {
		logger.Warn("reboot command: persist failed", slog.String("error", err.Error()))
		return
	}
	logger.Info("persisted reboot command", slog.String("path", path))
}

func envOrDefault(key, fallback string) string {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" || strings.ContainsAny(v, "\r\n") {
		return fallback
	}
	return v
}

func rebootTLSFlags(logger *slog.Logger, opts *options.Options, identityDir string) string {
	switch os.Getenv("PLATYPUS_DOWNLOAD_TLS") {
	case "insecure":
		return " -k"
	case "ca":
		if len(opts.TLSCAPEM) == 0 {
			return ""
		}
		caPath := filepath.Join(identityDir, "reboot-ca.crt")
		if err := writeFileAtomic0600(caPath, opts.TLSCAPEM); err != nil {
			logger.Warn("reboot command: write CA failed", slog.String("error", err.Error()))
			return ""
		}
		return " --cacert " + shellQuoteArg(caPath)
	default:
		return ""
	}
}

func writeFileAtomic0600(path string, data []byte) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil { //nolint:gosec // G703: path is the agent's own identity dir, not user input
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

func shellQuoteArg(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
