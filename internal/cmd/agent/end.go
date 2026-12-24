package agent

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"

	"github.com/WangYihang/Platypus/internal/agent"
	"github.com/WangYihang/Platypus/internal/agent/ending"
	pluginrt "github.com/WangYihang/Platypus/internal/agent/plugin"
	"github.com/WangYihang/Platypus/pkg/options"
)

// stayStopped reports whether the agent must not start: it was stopped from
// the server. An install command, known by --self-delete, lifts that. A token
// alone does not: it may be in what starts the agent at boot. On Windows only
// the service, which has none, starts by itself.
func stayStopped(opts *options.Options) bool {
	data := agent.ResolveIdentityDir(opts.DataDir)
	if opts.Token != "" && (opts.SelfDelete || runtime.GOOS == "windows") {
		if err := ending.Start(data); err != nil {
			fmt.Fprintln(os.Stderr, "platypus-agent: "+err.Error())
		}
		return false
	}
	file := ending.Stopped(data)
	if file != "" {
		fmt.Fprintf(os.Stderr, "platypus-agent: stopped from the web UI. To start it again, delete %s first\n", file)
	}
	return file != ""
}

// newEnder returns what stops or removes this agent when the server says so.
// installed is its binary if it starts after a reboot.
func newEnder(opts *options.Options, data, installed string, end context.CancelFunc) *ending.Ender {
	if abs, err := filepath.Abs(data); err == nil {
		data = abs
	}
	program := installed
	if program == "" {
		program, _ = agent.ResolveBinaryPath()
	}
	var args []string
	if runtime.GOOS != "windows" {
		args = append(args, "--detach")
	}
	if opts.DataDir != "" {
		args = append(args, "--data-dir", data)
	}
	if opts.NoForwarding {
		args = append(args, noForwardingFlag)
	}
	home, _ := pluginrt.HomeDir()
	e := &ending.Ender{
		Data: data, Program: program, OwnProgram: isServiceProgram(program),
		StartArgs: args, Detached: opts.Detach, End: end,
	}
	return e.OnThisHost(home)
}
