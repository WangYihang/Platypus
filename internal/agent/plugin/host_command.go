package plugin

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"

	extism "github.com/extism/go-sdk"

	"github.com/WangYihang/Platypus/internal/agent/lookonly"
	"github.com/WangYihang/Platypus/internal/pluginbundle"
)

// host_command runs a command line of the manifest by its name. The plugin
// can add nothing: see docs/design/fixed-commands.md.

// commandEnv is the whole environment. PATH has no /usr/local, where a group
// may write on Debian. Without a home most programs find no file with
// settings or passwords of a user; psql before 15 still does.
var commandEnv = []string{"PATH=/usr/sbin:/usr/bin:/sbin:/bin", "LC_ALL=C", "HOME=/dev/null"}

// Why a command does not run. A plugin tells them apart by the first word.
var (
	errUnsafeProgram    = errors.New("unsafe_program")
	errCannotSwitchUser = errors.New("cannot_switch_user")
)

func (pctx *pluginCtx) hostCommand(ctx context.Context, p *extism.CurrentPlugin, stack []uint64) {
	name, err := readStringArg(p, stack[0])
	if err != nil {
		returnEnvelope(p, stack, failed("read_request: "+err.Error()))
		return
	}
	returnEnvelope(p, stack, pctx.command(ctx, name))
}

func (pctx *pluginCtx) command(ctx context.Context, name string) envelope {
	if !pctx.granted[pluginbundle.CapCommands] {
		return denied("commands")
	}
	c, ok := pctx.manifest.Capabilities.Commands.Find(name)
	if !ok {
		return denied(fmt.Sprintf("commands: the manifest has no %q", name))
	}
	// On a look-only host, only a named command the command table mirrors may
	// run — the same program candidates and the same fixed arguments the
	// manifest declares, for this plugin and the method in flight (#710 c).
	if lookonly.Active() {
		if reason := lookonly.CheckFixedCommand(pctx.id, pctx.method(), c.Program, c.Args); reason != "" {
			return denied(reason)
		}
	}
	resp, err := runCommand(ctx, c)
	if err != nil {
		return failed(err.Error())
	}
	return okData(resp)
}

func runCommand(ctx context.Context, c pluginbundle.FixedCommand) (*execResponse, error) {
	ctx, cancel := context.WithTimeout(ctx, time.Duration(c.TimeoutSeconds)*time.Second)
	defer cancel()
	cmd, done, err := safeCommand(ctx, c)
	if err != nil {
		return nil, err
	}
	defer done()
	stdout, stderr := &tailCapture{limit: c.MaxOutputKB << 10}, &tailCapture{limit: c.MaxOutputKB << 10}
	cmd.Stdout, cmd.Stderr = stdout, stderr // Stdin is nil: /dev/null
	cmd.Env, cmd.Dir, cmd.WaitDelay = commandEnv, "/", execWaitDelay
	err = runTree(cmd)
	resp := &execResponse{
		Stdout: stdout.String(), Stderr: stderr.String(),
		StdoutTruncated: stdout.truncated(), StderrTruncated: stderr.truncated(),
	}
	var exit *exec.ExitError
	switch {
	case errors.As(err, &exit):
		resp.ExitCode = signedExitCode(exit.ExitCode())
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			resp.Stderr += fmt.Sprintf("timed out after %d s", c.TimeoutSeconds)
		}
	case err != nil && !errors.Is(err, exec.ErrWaitDelay):
		return nil, fmt.Errorf("command: %w", err)
	}
	return resp, nil
}

// scriptInterpreter reads the first line of a script as the kernel does: the
// interpreter, and all the rest as one argument. A program in machine code
// has none.
func scriptInterpreter(head []byte) (interpreter string, arg []string, err error) {
	if bytes.HasPrefix(head, []byte("\x7fELF")) {
		return "", nil, nil
	}
	line, _, whole := bytes.Cut(head, []byte("\n"))
	line, script := bytes.CutPrefix(line, []byte("#!"))
	if !script || !whole {
		return "", nil, fmt.Errorf("%w: neither a program nor a script with a first line for its interpreter", errUnsafeProgram)
	}
	interpreter = strings.Trim(string(line), " \t")
	if i := strings.IndexAny(interpreter, " \t"); i >= 0 {
		interpreter, arg = interpreter[:i], []string{strings.TrimLeft(interpreter[i:], " \t")}
	}
	if !strings.HasPrefix(interpreter, "/") || strings.HasSuffix(interpreter, "/env") {
		return "", nil, fmt.Errorf("%w: the script does not name its interpreter with a full path", errUnsafeProgram)
	}
	return interpreter, arg, nil
}
