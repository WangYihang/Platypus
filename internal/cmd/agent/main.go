// Package agent is the program platypus-agent: its flags, how it starts and
// stays the only one, and its connection to the server.
package agent

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/WangYihang/Platypus/internal/agent/sshserve"
	"github.com/WangYihang/Platypus/pkg/options"
)

// Main runs the program and returns its exit code.
func Main() int {
	if len(os.Args) > 1 && os.Args[1] == sshserve.Command {
		return sshserve.Main(os.Args[2:])
	}
	if len(os.Args) > 1 && os.Args[1] == lookOnlyCommand {
		return lookOnlyMain(os.Args[2:])
	}
	opts, err := options.InitOptions()
	if err != nil {
		printUsage(err)
		return 1
	}
	if opts.Service != "" {
		if err := manageService(opts); err != nil {
			fmt.Fprintln(os.Stderr, "platypus-agent: "+err.Error())
			return 1
		}
		return 0
	}
	// Re-exec into the background before clearing the token env so the
	// detached child inherits the bootstrap environment it needs.
	if maybeDetach(opts) || runAsService(opts) {
		return 0
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	run(ctx, opts, os.Stderr)
	return 0
}

// checkInputs enforces that the agent knows a server and, until it is
// enrolled, has an install token.
func checkInputs(opts *options.Options, identityDir string, enrolled func(string) bool) error {
	if opts.Token == "" && !enrolled(identityDir) {
		return options.ErrMissingToken
	}
	if opts.RemoteHost == "" || opts.RemotePort == 0 {
		return options.ErrMissingServer
	}
	return nil
}

// printUsage writes a short hint to stderr when bootstrap inputs
// (token / server address) are missing in a state that can't
// recover from persisted identity. kong already produces a full
// flags listing on --help; this is just the "you ran the binary
// with no args and have no enrolled state on disk" guidance.
func printUsage(err error) {
	fmt.Fprintln(os.Stderr, "platypus-agent — connect a host to a Platypus server")
	fmt.Fprintln(os.Stderr)
	fmt.Fprintln(os.Stderr, "First-run bootstrap needs an install token, the server address and the")
	fmt.Fprintln(os.Stderr, "server's link key (all three are in the install command from the Web UI).")
	fmt.Fprintln(os.Stderr, "Pass them as: platypus-agent --server HOST:PORT --server-key=KEY <install-token>")
	fmt.Fprintln(os.Stderr, "Or with a join key, which needs no address: platypus-agent join pjoin_...")
	fmt.Fprintln(os.Stderr, "Or as a single install bundle: platypus-agent pinst_...")
	fmt.Fprintln(os.Stderr, "Or as a single token from the Web UI: platypus-agent <HOST:PORT@token>")
	fmt.Fprintln(os.Stderr, "Or via env: "+options.EnvServerAddr+" + "+options.EnvInstallToken)
	fmt.Fprintln(os.Stderr)
	fmt.Fprintln(os.Stderr, "After enrollment, persisted identity under --data-dir lets re-runs need")
	fmt.Fprintln(os.Stderr, "neither value. Run with --help for the full flag listing.")
	if err != nil {
		fmt.Fprintln(os.Stderr)
		fmt.Fprintln(os.Stderr, "Error:", err.Error())
	}
}
