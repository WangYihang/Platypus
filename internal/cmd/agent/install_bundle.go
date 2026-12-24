package agent

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/WangYihang/Platypus/pkg/installbundle"
	"github.com/WangYihang/Platypus/pkg/options"
)

// expandInstallBundle replaces a `pinst_` bundle in opts.Token by the PAT in
// it, and fills the server's address, key and CA from it where they are not
// set. Without a bundle it does nothing.
func expandInstallBundle(opts *options.Options) error {
	if !installbundle.Looks(opts.Token) {
		return nil
	}
	b, err := installbundle.Decode(opts.Token)
	if err != nil {
		return fmt.Errorf("install bundle: %w", err)
	}
	opts.Token = b.PAT
	if opts.RemoteHost == "" || opts.RemotePort == 0 {
		// Bundle's server endpoint fills in only when the operator
		// didn't override on the CLI / env var.
		host, port, err := splitBundleHostPort(b.Server)
		if err != nil {
			return fmt.Errorf("install bundle: %w", err)
		}
		opts.RemoteHost = host
		opts.RemotePort = port
	}
	if opts.ServerKey == "" {
		opts.ServerKey = b.ServerKey
	}
	if len(opts.TLSCAPEM) == 0 && b.TLSCAPEM != "" {
		opts.TLSCAPEM = []byte(b.TLSCAPEM)
	}
	return nil
}

// splitBundleHostPort splits a "host:port" string. Mirrors the
// pkg/options helper but kept local here so this package has
// no cross-package dep just for one trivial parse.
func splitBundleHostPort(s string) (string, int, error) {
	i := strings.LastIndex(s, ":")
	if i <= 0 || i == len(s)-1 {
		return "", 0, fmt.Errorf("expected host:port, got %q", s)
	}
	host := s[:i]
	port, err := strconv.Atoi(s[i+1:])
	if err != nil {
		return "", 0, fmt.Errorf("port: %w", err)
	}
	return host, port, nil
}
