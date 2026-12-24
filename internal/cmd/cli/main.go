// Package cli is the program platypus-cli, the tool for the machine of an operator or a plugin
// author: port forwarding through a host, and making, signing and checking
// plugins. It is apart from the server and the agent, so that they do not ship
// commands for developers.
package cli

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/alecthomas/kong"

	"github.com/WangYihang/Platypus/pkg/version"
)

// cli is the top-level kong root. Each top-level subcommand groups
// related operations (`forward` is one by itself); leaves are the actual
// commands kong routes to.
var cli struct {
	Version kong.VersionFlag `help:"Print platypus-cli version and exit."`
	Forward forwardCmd       `cmd:"" help:"Forward ports, or a SOCKS proxy, through a host."`
	Plugin  pluginCmd        `cmd:"" help:"Plugin author tooling: keygen, sign, verify, validate."`
}

// Main runs the program and returns its exit code.
func Main() int {
	kctx := kong.Parse(&cli,
		kong.Name("platypus-cli"),
		kong.Description("Platypus on your own machine: port forwarding through a host, and tools for plugin authors."),
		kong.Vars{"version": version.Version},
		kong.UsageOnError(),
	)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := kctx.Run(&runContext{Context: ctx}); err != nil {
		fmt.Fprintf(os.Stderr, "platypus-cli: %v\n", err)
		return 1
	}
	return 0
}

// runContext is the single argument every subcommand's Run method
// accepts. Holds the cancellable context so a long-running command
// (like building or verifying a large .wasm) is interruptable with
// Ctrl-C.
type runContext struct {
	context.Context
}
