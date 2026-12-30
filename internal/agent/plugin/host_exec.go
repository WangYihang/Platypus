package plugin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"time"

	extism "github.com/extism/go-sdk"

	"github.com/WangYihang/Platypus/internal/agent/lookonly"
	"github.com/WangYihang/Platypus/internal/pluginbundle"
)

// DefaultMaxOutputBytes limits a stream of host_exec when the request has no
// max_output_bytes, so that a command that floods cannot fill the agent's
// memory. It is large because plugins built before the limit do not ask for
// more.
const DefaultMaxOutputBytes = 16 << 20 // 16 MiB

// hardMaxOutputBytes caps whatever a request asks for, so a plugin
// cannot defeat the bound by requesting an enormous limit.
const hardMaxOutputBytes = 64 << 20 // 64 MiB

// execWaitDelay is how long host_exec waits, after the command exited or
// was killed at its timeout, for children it left behind that still hold
// its output open.
const execWaitDelay = 5 * time.Second

// host_exec runs a command and returns its output. It takes both: the
// operator's grant of CapExec, and the command in the manifest's
// capabilities.exec.commands.

type execRequest struct {
	Command   string            `json:"command"`
	Args      []string          `json:"args"`
	Env       map[string]string `json:"env"`
	CWD       string            `json:"cwd"`
	TimeoutMS uint32            `json:"timeout_ms"`
	// MaxOutputBytes caps each stream: 0 means DefaultMaxOutputBytes, and no
	// more than hardMaxOutputBytes. Of a longer stream the end is kept, which
	// says most, and *Truncated is set. A plugin that relies on this requires
	// plugincompat.FeatureExecMaxOutput, as older agents ignore the field.
	MaxOutputBytes uint64 `json:"max_output_bytes"`
}

type execResponse struct {
	ExitCode int32  `json:"exit_code"`
	Stdout   string `json:"stdout"`
	Stderr   string `json:"stderr"`
	// StdoutTruncated / StderrTruncated report that the stream
	// produced more than MaxOutputBytes and only its tail was kept.
	StdoutTruncated bool `json:"stdout_truncated"`
	StderrTruncated bool `json:"stderr_truncated"`
}

// signedExitCode is the exit code as plugins and the protocol take it. Windows
// has codes over an int32, such as 0x80131506: those become negative.
func signedExitCode(code int) int32 {
	return int32(uint32(code)) //nolint:gosec // G115: the same 32 bits
}

// resolveMaxOutputBytes applies the default for an absent field and
// clamps to the hard ceiling. Factored out for testing.
func resolveMaxOutputBytes(req uint64) int {
	if req == 0 {
		return DefaultMaxOutputBytes
	}
	if req > hardMaxOutputBytes {
		return hardMaxOutputBytes
	}
	return int(req)
}

// tailCapture is an io.Writer that retains only the last `limit` bytes
// written to it, so capturing a flooding command's output costs O(limit)
// instead of growing without bound. It records whether anything was
// dropped. The buffer never exceeds `limit` bytes.
type tailCapture struct {
	limit int
	buf   []byte
	total int64
}

func (t *tailCapture) Write(p []byte) (int, error) {
	n := len(p)
	t.total += int64(n)
	if t.limit <= 0 {
		return n, nil
	}
	if n >= t.limit {
		// This write alone fills (or overfills) the window: keep only
		// its tail and discard everything buffered before it.
		t.buf = append(t.buf[:0], p[n-t.limit:]...)
		return n, nil
	}
	if len(t.buf)+n > t.limit {
		drop := len(t.buf) + n - t.limit
		t.buf = t.buf[:copy(t.buf, t.buf[drop:])]
	}
	t.buf = append(t.buf, p...)
	return n, nil
}

func (t *tailCapture) truncated() bool { return t.total > int64(t.limit) }

// String is what was kept, as UTF-8.
func (t *tailCapture) String() string { return outputText(t.buf) }

func (pctx *pluginCtx) hostExec(ctx context.Context, p *extism.CurrentPlugin, stack []uint64) {
	req, program, abort, ok := pctx.decodeAndGateExec(p, stack)
	if !ok {
		returnEnvelope(p, stack, abort)
		return
	}
	cctx := ctx
	if req.TimeoutMS > 0 {
		var cancel context.CancelFunc
		cctx, cancel = context.WithTimeout(ctx, time.Duration(req.TimeoutMS)*time.Millisecond)
		defer cancel()
	}
	// Running an operator-approved command *is* the capability. The
	// gate is gateCommand (in decodeAndGateExec), not the shape of this call.
	cmd := exec.CommandContext(cctx, program, req.Args...) //nolint:gosec // G204: allowlist-gated above
	cmd.Args[0] = req.Command
	cmd.WaitDelay = execWaitDelay
	if env, ok := pctx.applyExecEnv(ctx, cmd, program, req); !ok {
		returnEnvelope(p, stack, env)
		return
	}
	kept, _ := ctx.Value(execOutputKey{}).(*ExecOutput)
	returnEnvelope(p, stack, finishExec(cctx, cmd, kept, req))
}

// decodeAndGateExec reads and decodes the exec request and checks it against the
// capability, the manifest allowlist and, on a look-only host, the command
// table. It returns the resolved program, or ok=false with the envelope to send.
func (pctx *pluginCtx) decodeAndGateExec(p *extism.CurrentPlugin, stack []uint64) (req execRequest, program string, abort envelope, ok bool) {
	if !pctx.granted[pluginbundle.CapExec] {
		return req, "", denied("exec"), false
	}
	raw, err := readStringArg(p, stack[0])
	if err != nil {
		return req, "", failed("read_request: " + err.Error()), false
	}
	if err := json.Unmarshal([]byte(raw), &req); err != nil {
		return req, "", failed("decode_request: " + err.Error()), false
	}
	if pctx.manifest.Capabilities.Exec == nil {
		return req, "", denied("exec (no manifest spec)"), false
	}
	// "*" in the commands list is the unrestricted-exec marker. It's
	// only a sane choice for system plugins (which the operator
	// implicitly trusts via the agent build); the install-time
	// capability dialog should call out a "*" entry prominently for
	// third-party plugins so it doesn't get rubber-stamped.
	program, refusal := gateCommand(pctx.manifest.Capabilities.Exec.Commands, req.Command, req.Env, "exec")
	if refusal != nil {
		return req, "", *refusal, false
	}
	// On a look-only host, the manifest allowlist is not enough: the plugin
	// still builds the arguments, so a program it may run (systemctl, rpm,
	// docker) could be given acting arguments. The command table pins the
	// arguments too, for this plugin and the method in flight; and the child's
	// environment and working directory are the agent's, not the plugin's.
	if lookonly.Active() {
		if reason := lookonly.CheckExecCommand(pctx.id, pctx.method(), program, req.Args); reason != "" {
			return req, "", denied(reason), false
		}
	}
	return req, program, envelope{}, true
}

// applyExecEnv sets the child's environment, working directory and (for brew)
// run-as credential before it starts. It returns ok=false with the envelope to
// send when brew must not run or the plugin's environment cannot be applied.
func (pctx *pluginCtx) applyExecEnv(ctx context.Context, cmd *exec.Cmd, program string, req execRequest) (abort envelope, ok bool) {
	// Homebrew's brew refuses to run as root, so a root agent runs it as the
	// user that owns it, in the fixed short environment with that user's HOME
	// and cwd / — for every agent, look-only or not. Other commands and
	// non-root agents are untouched.
	switch handled, refuse := pctx.brewOwnerAdjust(cmd, program); {
	case refuse:
		return failed("exec: Homebrew's owner is unknown or a system account; brew is not run"), false
	case handled:
		// brewOwnerAdjust set the environment, directory and credential.
	case lookonly.Active():
		// Fixed by the agent: the plugin chooses neither the environment nor the
		// working directory, and no run-as user applies (a look-only read runs as
		// the agent). commandEnv is the same minimal environment host_command uses.
		cmd.Dir, cmd.Env = "/", commandEnv
	default:
		cmd.Dir = req.CWD
		if err := surround(ctx, cmd, nil, req.Env); err != nil {
			return failed("exec: " + err.Error()), false
		}
	}
	return envelope{}, true
}

// finishExec runs the prepared command and builds its response. Not cmd.Output,
// which loses stderr when the command succeeds. The end of each stream is kept,
// so a command that floods does not fill the agent's memory.
func finishExec(cctx context.Context, cmd *exec.Cmd, kept *ExecOutput, req execRequest) envelope {
	limit := resolveMaxOutputBytes(req.MaxOutputBytes)
	stdout := &tailCapture{limit: limit}
	stderr := &tailCapture{limit: limit}
	cmd.Stdout, cmd.Stderr = stdout, stderr
	if kept != nil {
		cmd.Stdout, cmd.Stderr = &kept.Stdout, &kept.Stderr
	}
	err := runTree(cmd)
	if errors.Is(err, exec.ErrWaitDelay) {
		err = nil // the command itself ended well
	}
	resp := execResponse{
		Stdout:          stdout.String(),
		Stderr:          stderr.String(),
		StdoutTruncated: stdout.truncated(),
		StderrTruncated: stderr.truncated(),
	}
	if exitErr, ok := err.(*exec.ExitError); ok {
		resp.ExitCode = signedExitCode(exitErr.ExitCode())
		if errors.Is(cctx.Err(), context.DeadlineExceeded) {
			// On Windows a killed process just exits with 1; say why.
			resp.Stderr += fmt.Sprintf("timed out after %d ms", req.TimeoutMS)
		}
	} else if err != nil {
		return failed("exec: " + err.Error())
	}
	return okData(resp)
}
