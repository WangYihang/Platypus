package plugin

import (
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"sync"
	"sync/atomic"
	"time"

	extism "github.com/extism/go-sdk"

	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/pluginbundle"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// host_process_* gives plugins streaming process spawn — the wasm
// migration target for the legacy STREAM_TYPE_PROCESS_OPEN handler.
// Three host fns:
//
//   host_process_spawn(spec_json) -> {handle_id, pid}
//     Validates the requested command against the manifest's
//     capabilities.process.commands allowlist, spawns a child
//     (PTY-backed when spec.pty=true), records a per-plugin handle,
//     returns the OS pid.
//
//   host_process_relay(handle_id) -> {exit_code, signal, error}
//     Runs the bidirectional pump on the host: server-side wire ↔
//     child stdin/stdout/stderr. Blocks until the child exits or
//     the wire closes. The wasm method is single-threaded so no
//     other host fn runs on this plugin during the relay; the host
//     owns the wire bytes for the relay's lifetime.
//
//   host_process_kill(handle_id) -> ok|error
//     Best-effort kill. Mostly used by plugin shutdown paths so a
//     mid-flight orphaned process gets reaped.
//
// All three require CapProcess in the granted set.
//
// Per-plugin handle table lives on pluginCtx; cleanup runs when the
// plugin instance is torn down. Handles are uint32 not uint64 so the
// JSON envelope stays small.

// processHandleRequest is the JSON arg for host_process_spawn.
// Mirrors v2pb.ProcessOpenRequest's fields, hand-modeled here so the
// wasm side doesn't need to drag in proto codegen.
type processHandleRequest struct {
	Command string            `json:"command"`
	Args    []string          `json:"args,omitempty"`
	Cwd     string            `json:"cwd,omitempty"`
	Env     map[string]string `json:"env,omitempty"`
	Pty     bool              `json:"pty,omitempty"`
	Cols    uint32            `json:"cols,omitempty"`
	Rows    uint32            `json:"rows,omitempty"`
}

type processHandleSpawnResponse struct {
	Handle uint32 `json:"handle"`
	Pid    int32  `json:"pid"`
}

type processHandleRelayResponse struct {
	ExitCode int32  `json:"exit_code"`
	Signal   string `json:"signal,omitempty"`
	Error    string `json:"error,omitempty"`
}

// processHandle is the per-spawn agent-side state. Either pty is set
// (PTY mode) or cmd and the three pipe fields are (plain mode).
type processHandle struct {
	id         uint32
	cmd        *exec.Cmd
	pty        ptySession
	stdin      io.WriteCloser
	stdoutPipe io.ReadCloser
	stderrPipe io.ReadCloser
	relayed    atomic.Bool // set true on the first relay; relay is one-shot
	killed     atomic.Bool
}

// nextProcessHandleID is plugin-scoped (lives on pluginCtx). Wrapped
// to a method so concurrent spawns from a single plugin (which can't
// happen today but might someday) stay safe.
func (pctx *pluginCtx) nextProcessHandleID() uint32 {
	return atomic.AddUint32(&pctx.processHandleCounter, 1)
}

// hostProcessSpawn validates + spawns. Returns {handle, pid} on
// success; envelope.error otherwise. The spawn is rejected without
// touching the OS if the manifest's allowlist doesn't include the
// requested command (mirrors host_exec's check).
func (pctx *pluginCtx) hostProcessSpawn(_ context.Context, p *extism.CurrentPlugin, stack []uint64) {
	if !pctx.granted[pluginbundle.CapProcess] {
		returnEnvelope(p, stack, denied("process"))
		return
	}
	raw, err := readStringArg(p, stack[0])
	if err != nil {
		returnEnvelope(p, stack, failed("read_arg: "+err.Error()))
		return
	}
	var req processHandleRequest
	if err := json.Unmarshal([]byte(raw), &req); err != nil {
		returnEnvelope(p, stack, failed("decode_request: "+err.Error()))
		return
	}
	if req.Command == "" {
		returnEnvelope(p, stack, failed("empty_command"))
		return
	}
	if pctx.manifest.Capabilities.Process == nil {
		returnEnvelope(p, stack, denied("process (no manifest spec)"))
		return
	}
	program, refusal := gateCommand(pctx.manifest.Capabilities.Process.Commands, req.Command, req.Env, "spawn")
	if refusal = cmp.Or(refusal, pctx.processHandlesFull()); refusal != nil {
		returnEnvelope(p, stack, *refusal)
		return
	}

	// Same as host_exec: the command allowlist above is the gate.
	cmd := exec.Command(program, req.Args...) //nolint:gosec // G204: allowlist-gated above
	cmd.Args[0] = req.Command
	if req.Cwd != "" {
		cmd.Dir = req.Cwd
	}
	if len(req.Env) > 0 {
		cmd.Env = append(os.Environ(), envSliceFromMap(req.Env)...)
	}

	h := &processHandle{}
	if req.Pty {
		sess, perr := startPTY(cmd, ptyDim(req.Cols), ptyDim(req.Rows))
		if perr != nil {
			returnEnvelope(p, stack, failed("spawn_pty: "+perr.Error()))
			return
		}
		h.pty = sess
	} else {
		stdin, perr := cmd.StdinPipe()
		if perr != nil {
			returnEnvelope(p, stack, failed("stdin_pipe: "+perr.Error()))
			return
		}
		stdoutP, perr := cmd.StdoutPipe()
		if perr != nil {
			returnEnvelope(p, stack, failed("stdout_pipe: "+perr.Error()))
			return
		}
		stderrP, perr := cmd.StderrPipe()
		if perr != nil {
			returnEnvelope(p, stack, failed("stderr_pipe: "+perr.Error()))
			return
		}
		if perr := cmd.Start(); perr != nil {
			returnEnvelope(p, stack, failed("spawn: "+perr.Error()))
			return
		}
		h.cmd = cmd
		h.stdin = stdin
		h.stdoutPipe = stdoutP
		h.stderrPipe = stderrP
	}

	pctx.processMu.Lock()
	if pctx.processHandles == nil {
		pctx.processHandles = make(map[uint32]*processHandle)
	}
	h.id = pctx.nextProcessHandleID()
	pctx.processHandles[h.id] = h
	pctx.processMu.Unlock()

	returnEnvelope(p, stack, okData(processHandleSpawnResponse{Handle: h.id, Pid: h.pid()}))
}

// hostProcessRelay drives the bidirectional pump. The wire is
// extracted from the active stream slot — the bridge dispatcher
// (DispatchLegacyWasmStream) sets it to the underlying agent stream.
// Returns when the child exits OR the wire closes.
func (pctx *pluginCtx) hostProcessRelay(ctx context.Context, p *extism.CurrentPlugin, stack []uint64) {
	if !pctx.granted[pluginbundle.CapProcess] {
		returnEnvelope(p, stack, denied("process"))
		return
	}
	id, err := readUint32Arg(p, stack[0])
	if err != nil {
		returnEnvelope(p, stack, failed("read_arg: "+err.Error()))
		return
	}
	pctx.processMu.Lock()
	h := pctx.processHandles[id]
	pctx.processMu.Unlock()
	if h == nil {
		returnEnvelope(p, stack, failed("unknown_handle"))
		return
	}
	// Check the stream before claiming the handle, so a refused relay
	// leaves it to the reaper instead of leaking it.
	s := pctx.activeStream()
	if s == nil || s.wire == nil {
		returnEnvelope(p, stack, failed("stream_not_legacy_bridge"))
		return
	}
	if !h.relayed.CompareAndSwap(false, true) {
		returnEnvelope(p, stack, failed("already_relayed"))
		return
	}
	moved := true
	s.clock.pause()
	defer s.clock.resume(&moved)

	resp := relayProcess(ctx, s.wire, h)

	// Cleanup the handle entry — it's exhausted now (the child has
	// exited and the relay drained both directions). Leaving the
	// entry would just clutter the table; the wasm can re-spawn.
	pctx.processMu.Lock()
	delete(pctx.processHandles, id)
	pctx.processMu.Unlock()

	returnEnvelope(p, stack, okData(resp))
}

// hostProcessKill best-effort kills a handle. Mostly defensive — the
// relay is the normal happy-path exit; kill is for the wasm panicking
// or wanting an early termination.
func (pctx *pluginCtx) hostProcessKill(_ context.Context, p *extism.CurrentPlugin, stack []uint64) {
	if !pctx.granted[pluginbundle.CapProcess] {
		returnEnvelope(p, stack, denied("process"))
		return
	}
	id, err := readUint32Arg(p, stack[0])
	if err != nil {
		returnEnvelope(p, stack, failed("read_arg: "+err.Error()))
		return
	}
	pctx.processMu.Lock()
	h := pctx.processHandles[id]
	pctx.processMu.Unlock()
	if h == nil {
		returnEnvelope(p, stack, failed("unknown_handle"))
		return
	}
	h.killed.Store(true)
	h.kill()
	returnEnvelope(p, stack, envelope{Ok: true})
}

// pid is the child's OS process id, or 0 if unknown.
func (h *processHandle) pid() int32 {
	switch {
	case h.pty != nil:
		return int32(h.pty.Pid())
	case h.cmd != nil && h.cmd.Process != nil:
		return int32(h.cmd.Process.Pid)
	}
	return 0
}

// kill terminates the child, best effort.
func (h *processHandle) kill() {
	switch {
	case h.pty != nil:
		_ = h.pty.Kill()
	case h.cmd != nil && h.cmd.Process != nil:
		_ = h.cmd.Process.Kill()
	}
}

// relayProcess runs the bidirectional pump on the wire ↔ child. Same
// semantics as the legacy process_stream.go's pumpPTY / pumpPipes,
// hoisted here so the wasm bridge owns the byte-pumping
// infrastructure while the wasm plugin owns spawn policy. Blocks
// until the child exits.
func relayProcess(ctx context.Context, wire io.ReadWriter, h *processHandle) processHandleRelayResponse {
	// Without it a child that outlives ctx would hold the relay.
	exited := context.AfterFunc(ctx, h.kill)
	defer exited()
	if h.pty != nil {
		return relayPTY(ctx, wire, h, exited)
	}
	return relayPipes(ctx, wire, h)
}

// ptyDrainGrace is how long relayPTY lets the reader drain the
// terminal after the child exits before it closes the terminal.
const ptyDrainGrace = 300 * time.Millisecond

// closePTYAfterDrain closes s once the child has exited, after giving
// its reader (which closes readerDone when Read fails) a moment to
// drain what the child wrote: on Unix, closing the master discards
// unread output. On Windows the console's output stays open after the
// child exits, so the reader only finishes after Close and this waits
// out the grace.
func closePTYAfterDrain(s ptySession, readerDone <-chan struct{}) error {
	select {
	case <-readerDone:
	case <-time.After(ptyDrainGrace):
	}
	return s.Close()
}

func relayPTY(ctx context.Context, wire io.ReadWriter, h *processHandle, exited func() bool) processHandleRelayResponse {
	var writeMu sync.Mutex
	write := func(f *v2pb.ProcessFrame) error {
		writeMu.Lock()
		defer writeMu.Unlock()
		return link.WriteFrame(wire, f)
	}

	// server -> PTY
	go func() {
		for {
			var f v2pb.ProcessFrame
			if err := link.ReadFrame(wire, &f); err != nil {
				if !h.killed.Load() {
					h.kill()
				}
				return
			}
			switch p := f.Payload.(type) {
			case *v2pb.ProcessFrame_Stdin:
				if _, err := h.pty.Write(p.Stdin); err != nil {
					return
				}
			case *v2pb.ProcessFrame_Resize:
				_ = h.pty.Resize(ptyDim(p.Resize.Cols), ptyDim(p.Resize.Rows))
			}
		}
	}()

	// PTY -> server. After a wire write fails, keep reading and
	// discarding until Read fails: on Windows, ClosePseudoConsole can
	// block until the console's output pipe is drained.
	ptyDone := make(chan struct{})
	go func() {
		defer close(ptyDone)
		buf := make([]byte, 4096)
		wireOK := true
		for {
			n, err := h.pty.Read(buf)
			if n > 0 && wireOK {
				wireOK = write(&v2pb.ProcessFrame{
					Payload: &v2pb.ProcessFrame_Stdout{Stdout: append([]byte(nil), buf[:n]...)},
				}) == nil
			}
			if err != nil {
				return
			}
		}
	}()

	code, _ := h.pty.Wait()
	exited()

	_ = closePTYAfterDrain(h.pty, ptyDone)
	select {
	case <-ptyDone:
	case <-ctx.Done():
	}

	exit := &v2pb.ExitInfo{Code: code}
	_ = write(&v2pb.ProcessFrame{Payload: &v2pb.ProcessFrame_Exit{Exit: exit}})
	return processHandleRelayResponse{
		ExitCode: exit.GetCode(),
		Signal:   exit.GetSignal(),
	}
}

func relayPipes(ctx context.Context, wire io.ReadWriter, h *processHandle) processHandleRelayResponse {
	var writeMu sync.Mutex
	write := func(f *v2pb.ProcessFrame) error {
		writeMu.Lock()
		defer writeMu.Unlock()
		return link.WriteFrame(wire, f)
	}

	// server -> stdin
	go func() {
		for {
			var f v2pb.ProcessFrame
			if err := link.ReadFrame(wire, &f); err != nil {
				_ = h.stdin.Close()
				return
			}
			if p, ok := f.Payload.(*v2pb.ProcessFrame_Stdin); ok {
				if _, err := h.stdin.Write(p.Stdin); err != nil {
					return
				}
			}
		}
	}()

	stdoutDone := make(chan struct{})
	go func() {
		defer close(stdoutDone)
		buf := make([]byte, 4096)
		for {
			n, err := h.stdoutPipe.Read(buf)
			if n > 0 {
				if wErr := write(&v2pb.ProcessFrame{
					Payload: &v2pb.ProcessFrame_Stdout{Stdout: append([]byte(nil), buf[:n]...)},
				}); wErr != nil {
					h.kill() // the peer is gone, and nobody drains the pipe
					return
				}
			}
			if err != nil {
				return
			}
		}
	}()

	stderrDone := make(chan struct{})
	go func() {
		defer close(stderrDone)
		buf := make([]byte, 4096)
		for {
			n, err := h.stderrPipe.Read(buf)
			if n > 0 {
				if wErr := write(&v2pb.ProcessFrame{
					Payload: &v2pb.ProcessFrame_Stderr{Stderr: append([]byte(nil), buf[:n]...)},
				}); wErr != nil {
					h.kill() // the peer is gone, and nobody drains the pipe
					return
				}
			}
			if err != nil {
				return
			}
		}
	}()

	// Drain both pipes to EOF *before* Wait. cmd.StdoutPipe and
	// cmd.StderrPipe hand back pipes that Wait closes the moment it
	// reaps the process, which is why os/exec documents that "it is
	// incorrect to call Wait before all reads from the pipe have
	// completed". Waiting first raced the two reader goroutines: for a
	// short-lived command the close often won, the pending Read
	// returned an error instead of the bytes, and the consumer saw an
	// exit frame with no stdout frame at all. `/bin/echo hello` lost
	// its output roughly one run in three.
	//
	// Not calling Wait yet is safe: the process keeps running, and its
	// exit is what closes the write ends and lands us here. The
	// ctx.Done() escapes bound the case where a forked child inherits
	// the pipes and holds them open past its parent's exit.
	select {
	case <-stdoutDone:
	case <-ctx.Done():
	}
	select {
	case <-stderrDone:
	case <-ctx.Done():
	}
	waitErr := h.cmd.Wait()

	exit := waitInfoFor(h.cmd, waitErr)
	_ = write(&v2pb.ProcessFrame{Payload: &v2pb.ProcessFrame_Exit{Exit: exit}})
	return processHandleRelayResponse{
		ExitCode: exit.GetCode(),
		Signal:   exit.GetSignal(),
	}
}

// waitInfoFor turns os/exec's wait result into the proto ExitInfo
// shape. Mirrors the helper in internal/agent/process_stream.go;
// duplicated here rather than imported to keep the agent → plugin
// dependency direction one-way.
//
// The proto's ExitInfo carries `code` (int32) + `signal` (string).
// We populate code from cmd.ProcessState.ExitCode(); a child killed
// by a signal lands as exit code -1 with no separate signal field
// today (matches the legacy handler's behaviour, which also dropped
// signal name on the floor).
func waitInfoFor(cmd *exec.Cmd, waitErr error) *v2pb.ExitInfo {
	info := &v2pb.ExitInfo{}
	if cmd.ProcessState != nil {
		info.Code = int32(cmd.ProcessState.ExitCode())
	} else if waitErr != nil {
		info.Code = -1
	}
	return info
}

func envSliceFromMap(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k, v := range m {
		out = append(out, k+"="+v)
	}
	return out
}

// readUint32Arg reads a JSON-encoded uint32 from the wasm stack
// position. Used for the handle_id arguments to the relay/kill fns.
func readUint32Arg(p *extism.CurrentPlugin, ptr uint64) (uint32, error) {
	raw, err := readStringArg(p, ptr)
	if err != nil {
		return 0, err
	}
	var v uint32
	if err := json.Unmarshal([]byte(raw), &v); err != nil {
		return 0, fmt.Errorf("parse uint32: %w", err)
	}
	return v, nil
}

// reaperOnClose iterates any orphaned handles and kills them. Called
// by Registry.Close (or per-plugin teardown) so a plugin that crashed
// mid-relay doesn't leak a child.
func (pctx *pluginCtx) reapProcessHandles() {
	pctx.processMu.Lock()
	handles := pctx.processHandles
	pctx.processHandles = nil
	pctx.processMu.Unlock()
	for _, h := range handles {
		h.kill()
		// A relay owns Wait and Close of its child. For a child that was
		// never relayed, claim it so a late relay is refused, then reap
		// it: Kill alone leaves a zombie and its pipes or the pty master
		// fd (Unix), or the pseudo console, its conhost, pipes and job
		// (Windows). Wait comes before Close because Close releases the
		// process handle Wait uses on Windows.
		if h.relayed.CompareAndSwap(false, true) {
			go func() {
				if h.pty == nil {
					_ = h.cmd.Wait()
					return
				}
				_, _ = h.pty.Wait()
				_ = h.pty.Close()
			}()
		}
	}
}

// (silence unused-decl if base64 path lands in a follow-up — the
// import is still needed because future write_stdin paths will want
// raw bytes.)
var _ = base64.StdEncoding

// ptyDim narrows a wire-supplied terminal dimension to the uint16 the
// pty layer takes (TIOCSWINSZ on Unix; ConPTY narrows further). A plain conversion wraps — 65616 columns
// would arrive as 80 — which is a confusing way to answer a nonsense
// request. Saturating says what we mean, and nothing legitimate is
// anywhere near the ceiling.
func ptyDim(v uint32) uint16 {
	if v > math.MaxUint16 {
		return math.MaxUint16
	}
	return uint16(v)
}
