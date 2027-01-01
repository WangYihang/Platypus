// Package cli is the program platypus-cli, the tool for the machine of an
// operator or a plugin author. It works through the API of the server, with
// the Go client in sdk/go. It is apart from the server and the agent, so that
// they do not ship commands for developers.
package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"slices"
	"syscall"

	"github.com/alecthomas/kong"
	"golang.org/x/term"

	"github.com/WangYihang/Platypus/pkg/version"
)

// commands are the commands of the program. A group has its leaves in a file
// of its own.
type commands struct {
	Login    loginCmd    `cmd:"" help:"Sign in to a server with a code from the web UI."`
	Logout   logoutCmd   `cmd:"" help:"Sign out: revoke the access token and forget it."`
	Status   statusCmd   `cmd:"" help:"Show where you are signed in, and whether that still works."`
	Profiles profileCmd  `cmd:"" name:"profile" help:"Work with several servers or users: one profile each."`
	Projects projectCmd  `cmd:"" name:"project" help:"List the projects, and choose the one to work with."`
	Host     hostCmd     `cmd:"" help:"List hosts, and show one."`
	Alert    alertCmd    `cmd:"" help:"List, show and acknowledge alerts."`
	Problem  problemCmd  `cmd:"" help:"List what is broken on hosts now."`
	Exec     execCmd     `cmd:"" help:"Run a command on hosts."`
	Cp       cpCmd       `cmd:"" help:"Copy files and directories to a host, or from hosts."`
	Terminal terminalCmd `cmd:"" help:"Open a terminal on a host."`
	SSH      sshCmd      `cmd:"" name:"ssh" help:"Work with hosts by your own ssh, scp, rsync and editors."`
	Task     taskCmd     `cmd:"" help:"List, follow, cancel and repeat what runs on many hosts."`
	Forward  forwardCmd  `cmd:"" help:"Forward ports, or a SOCKS proxy, through a host."`
	Plugin   pluginCmd   `cmd:"" help:"Install plugins on hosts, search the marketplace, and build plugins of your own."`

	Completion completionCmd `cmd:"" help:"Print the script that completes commands, flags and host names in a shell."`
}

// Main runs the program and returns its exit code.
func Main() int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	updateSSH(os.Stderr, os.Args[1:])
	return run(&runContext{
		Context: ctx, in: os.Stdin, out: os.Stdout, errOut: os.Stderr,
		terminal: term.IsTerminal(int(os.Stdin.Fd())) && term.IsTerminal(int(os.Stderr.Fd())),
	}, os.Args[1:])
}

func run(rc *runContext, args []string) int {
	parser, err := kong.New(&commands{},
		kong.Name("platypus-cli"),
		kong.Description("Platypus from your own machine. Print the version with platypus-cli --version."),
		kong.Vars{"severity": severityHelp},
		kong.Writers(rc.out, rc.errOut),
		kong.Bind(rc),
	)
	if err != nil {
		return rc.report(err)
	}
	if len(args) > 0 && args[0] == completeCommand {
		return rc.complete(parser.Model.Node, args[1:])
	}
	// No flag for kong: it would allow none of this name in a command.
	if len(args) > 0 && args[0] == "--version" {
		_, err := fmt.Fprintln(rc.out, version.Version)
		return rc.report(err)
	}
	args = rc.takeCommand(args)
	kctx, err := parser.Parse(args)
	if err != nil {
		rc.json = wantsJSON(args) // kong did not get as far as the flag
		return rc.report(usageError{err})
	}
	return rc.report(kctx.Run(rc))
}

func wantsJSON(args []string) bool {
	if end := slices.Index(args, "--"); end >= 0 {
		args = args[:end]
	}
	return slices.Contains(args, "--json")
}

// runContext is what every command gets. Its Context ends with Ctrl+C.
type runContext struct {
	context.Context
	in          io.Reader
	out, errOut io.Writer
	terminal    bool // somebody is there to answer a question
	json        bool // the result is for a program
	command     []string
}

// takeCommand keeps what is after the first "--" of exec: a command for hosts,
// in which nothing is a flag of ours.
func (rc *runContext) takeCommand(args []string) []string {
	if len(args) == 0 || args[0] != "exec" {
		return args
	}
	if end := slices.Index(args, "--"); end >= 0 {
		rc.command = args[end+1:]
		return args[:end]
	}
	return args
}

// jsonFlag is for a command whose result a program may want.
type jsonFlag struct {
	JSON bool `name:"json" help:"Write the result as JSON, and an error as {\"error\", \"code\"}."`
}

// AfterApply is called by kong.
func (j jsonFlag) AfterApply(rc *runContext) error {
	rc.json = j.JSON
	return nil
}
