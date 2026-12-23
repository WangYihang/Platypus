package plugin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"time"

	extism "github.com/extism/go-sdk"

	"github.com/WangYihang/Platypus/internal/pluginbundle"
)

// DefaultMaxOutputBytes bounds a captured stream when a host_exec
// request omits max_output_bytes (0). Generous so plugins built before
// the cap existed keep working — their output is almost always far
// smaller — while still removing the unbounded buffer: a command that
// floods (package lists, journalctl, `log show`, Windows event logs)
// can no longer grow the agent's memory without limit.
const DefaultMaxOutputBytes = 16 << 20 // 16 MiB

// hardMaxOutputBytes caps whatever a request asks for, so a plugin
// cannot defeat the bound by requesting an enormous limit.
const hardMaxOutputBytes = 64 << 20 // 64 MiB

// execWaitDelay is how long host_exec waits, after the command exited or
// was killed at its timeout, for children it left behind that still hold
// its output open.
const execWaitDelay = 5 * time.Second

// host_exec lets a plugin spawn one of an explicit command allowlist
// (manifest.capabilities.exec.commands) and capture its stdout +
// stderr. Capability gate: CapExec.
//
// Two enforcement layers: the operator-confirmed CapExec grant
// (catalog) and the manifest's per-command allowlist. Both must be
// present for the call to proceed.

type execRequest struct {
	Command   string            `json:"command"`
	Args      []string          `json:"args"`
	Env       map[string]string `json:"env"`
	CWD       string            `json:"cwd"`
	TimeoutMS uint32            `json:"timeout_ms"`
	// MaxOutputBytes caps each captured stream independently. 0 (the
	// field absent, as in every plugin built before the cap existed)
	// means DefaultMaxOutputBytes; any value is clamped to
	// hardMaxOutputBytes. When a stream overflows, its TAIL is kept —
	// the end of a command's output (the final lines of a log, the
	// error that ended it) is what a plugin usually needs — and the
	// matching *Truncated flag is set. Plugins that rely on the cap
	// being enforced or on the truncated flags must declare the
	// plugincompat.FeatureExecMaxOutput feature; an older agent
	// ignores this field and never truncates.
	MaxOutputBytes uint64 `json:"max_output_bytes"`
}

type execResponse struct {
	ExitCode int    `json:"exit_code"`
	Stdout   string `json:"stdout"`
	Stderr   string `json:"stderr"`
	// StdoutTruncated / StderrTruncated report that the stream
	// produced more than MaxOutputBytes and only its tail was kept.
	StdoutTruncated bool `json:"stdout_truncated"`
	StderrTruncated bool `json:"stderr_truncated"`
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
	if !pctx.granted[pluginbundle.CapExec] {
		returnEnvelope(p, stack, denied("exec"))
		return
	}
	raw, err := readStringArg(p, stack[0])
	if err != nil {
		returnEnvelope(p, stack, failed("read_request: "+err.Error()))
		return
	}
	var req execRequest
	if err := json.Unmarshal([]byte(raw), &req); err != nil {
		returnEnvelope(p, stack, failed("decode_request: "+err.Error()))
		return
	}
	if pctx.manifest.Capabilities.Exec == nil {
		returnEnvelope(p, stack, denied("exec (no manifest spec)"))
		return
	}
	// "*" in the commands list is the unrestricted-exec marker. It's
	// only a sane choice for system plugins (which the operator
	// implicitly trusts via the agent build); the install-time
	// capability dialog should call out a "*" entry prominently for
	// third-party plugins so it doesn't get rubber-stamped.
	program, refusal := gateCommand(pctx.manifest.Capabilities.Exec.Commands, req.Command, req.Env, "exec")
	if refusal != nil {
		returnEnvelope(p, stack, *refusal)
		return
	}

	cctx := ctx
	if req.TimeoutMS > 0 {
		var cancel context.CancelFunc
		cctx, cancel = context.WithTimeout(ctx, time.Duration(req.TimeoutMS)*time.Millisecond)
		defer cancel()
	}
	// Running an operator-approved command *is* the capability. The
	// gate is gateCommand above, not the shape of this call.
	cmd := exec.CommandContext(cctx, program, req.Args...) //nolint:gosec // G204: allowlist-gated above
	cmd.Args[0] = req.Command
	cmd.Dir = req.CWD
	cmd.WaitDelay = execWaitDelay
	if len(req.Env) > 0 {
		env := make([]string, 0, len(req.Env))
		for k, v := range req.Env {
			env = append(env, k+"="+v)
		}
		cmd.Env = env
	}
	// Capture stdout + stderr into separate bounded buffers. The
	// previous cmd.Output() form lost stderr on exit_code=0 because
	// *only* ExitError carries the .Stderr fallback; a successful run
	// with stderr writes (e.g. progress messages) silently dropped
	// them. tailCapture keeps only the last max bytes of each stream
	// so a flooding command cannot grow the agent's memory without
	// bound; the tail is kept because the end of the output is what a
	// plugin usually needs.
	limit := resolveMaxOutputBytes(req.MaxOutputBytes)
	stdout := &tailCapture{limit: limit}
	stderr := &tailCapture{limit: limit}
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	err = runTree(cmd)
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
		resp.ExitCode = exitErr.ExitCode()
		if errors.Is(cctx.Err(), context.DeadlineExceeded) {
			// On Windows a killed process just exits with 1; say why.
			resp.Stderr += fmt.Sprintf("timed out after %d ms", req.TimeoutMS)
		}
	} else if err != nil {
		returnEnvelope(p, stack, failed("exec: "+err.Error()))
		return
	}
	returnEnvelope(p, stack, okData(resp))
}
