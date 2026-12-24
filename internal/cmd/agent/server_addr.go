package agent

import (
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"github.com/WangYihang/Platypus/pkg/options"
)

// serverAddrFile, in the identity directory, holds the HOST:PORT of the
// server the agent last connected to. A start that names no server, such as
// a service whose install token is used up, takes it from there.
const serverAddrFile = "server"

// recallServer fills in the server when the start named none.
func recallServer(opts *options.Options, identityDir string) {
	if opts.RemoteHost != "" {
		return
	}
	data, err := os.ReadFile(filepath.Join(identityDir, serverAddrFile)) //nolint:gosec // G304: the agent's own directory
	if err != nil {
		return
	}
	if host, port, err := splitBundleHostPort(strings.TrimSpace(string(data))); err == nil {
		opts.RemoteHost, opts.RemotePort = host, port
	}
}

// rememberServer keeps the server the agent is connected to.
func rememberServer(logger *slog.Logger, opts *options.Options, identityDir string) {
	path := filepath.Join(identityDir, serverAddrFile)
	addr := fmt.Sprintf("%s:%d", opts.RemoteHost, opts.RemotePort)
	if old, err := os.ReadFile(path); err == nil && string(old) == addr { //nolint:gosec // G304: the agent's own directory
		return
	}
	if err := writeFileAtomic0600(path, []byte(addr)); err != nil {
		logger.Warn("remember the server address", slog.String("error", err.Error()))
	}
}
