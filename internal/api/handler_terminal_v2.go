package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/coder/websocket"
	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/drain"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/recording"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// Terminal WS opcodes — mirror what the browser's xterm.js adapter
// (desktop/frontend) speaks. Kept as bytes for zero-allocation
// prefix handling; the first byte of every frame is the opcode.
const (
	termOpcodeInput  byte = '0' // browser→server: stdin bytes
	termOpcodeResize byte = '1' // browser→server: JSON {columns, rows}
	termOpcodePause  byte = '2' // ignored (legacy zmodem)
	termOpcodeResume byte = '3' // ignored (legacy zmodem)
	// termOpcodeShell is server→browser: the shell that started (its
	// path, UTF-8), sent once before any output so the UI can show
	// which shell of the fallback chain is running (#500).
	termOpcodeShell byte = '4'
)

// Close of a terminal whose shell could not start (#500): a private
// WebSocket close code and a reason prefix the Web UI recognises, so
// an explicitly chosen shell the host lacks says so instead of the
// connection just dropping. The agent's error text follows the prefix.
const (
	shellFailedCloseCode = 4001
	shellFailedReason    = "shell_failed: "
	// The link to the agent ended under a running terminal: the agent
	// connected again, or it is just gone.
	agentReconnectedCloseCode = 4002
	agentReconnectedReason    = "agent_reconnected"
	linkLostCloseCode         = 4003
	linkLostReason            = "link_lost"
	// maxCloseReason is the WebSocket limit on a close reason (125
	// bytes of control-frame payload less the 2-byte code).
	maxCloseReason = 123
)

// shellOpenError is the agent's refusal to start every shell of the
// chain (a missing binary, a denied allowlist entry).
type shellOpenError struct{ msg string }

func (e *shellOpenError) Error() string { return "agent open error: " + e.msg }

// linkLostError is the end of the agent's stream without the shell's exit.
type linkLostError struct{ err error }

func (e *linkLostError) Error() string { return "agent link lost: " + e.err.Error() }
func (e *linkLostError) Unwrap() error { return e.err }

// termResize is the JSON shape the browser sends after the '1'
// opcode.
type termResize struct {
	Columns uint32 `json:"columns"`
	Rows    uint32 `json:"rows"`
}

// NewV2TerminalHandler returns the Gin handler for the v2 browser
// terminal endpoint. The open_terminal operation authorizes the caller
// (hosts:exec on :pid), checks the agent belongs to :pid and resolves
// its live link, here or on the replica holding it (#425); the handler
// bridges the xterm.js WS protocol to the STREAM_TYPE_PROCESS_OPEN
// stream the returned handle opens. When recMgr is non-nil and
// enabled, the handler also streams every stdout/stderr/resize event
// into an asciinema v2 cast file via the recording.Manager so
// operators can replay the session later.
func NewV2TerminalHandler(ops *operations.Service, recMgr *recording.Manager) gin.HandlerFunc {
	return func(c *gin.Context) {
		caller := restCaller(c)
		term, err := ops.OpenTerminal.Do(c.Request.Context(), caller, &operations.TerminalRequest{
			HostTarget: restAgentTarget(c),
			Shell:      c.Query("shell"),
		})
		if err != nil {
			writeOpTextError(c, err)
			return
		}
		agentID := term.Host.AgentID

		// Origin policy lives in wsAcceptOptions: strict same-origin in
		// production, InsecureSkipVerify only when PLATYPUS_DEV=1
		// (e.g. Vite-dev backend / SPA on different ports). See L1 in
		// the security audit and ws_origin_test.go for the contract.
		ws, err := websocket.Accept(c.Writer, c.Request, wsAcceptOptions("tty"))
		if err != nil {
			log.Warn("v2 terminal: ws upgrade for %s: %v", agentID, err)
			term.Closed(err)
			return
		}
		defer func() { _ = ws.CloseNow() }()

		ctx, cancel := context.WithCancel(c.Request.Context())
		defer cancel()
		// A draining server (#438) lets the terminal run until its
		// grace ends, then closes it with a reason the UI shows as
		// "connection moved, reopen".
		dr := drain.FromContext(c.Request.Context())
		defer dr.Track()()
		go closeOnDrainExpiry(ctx, ws, dr)

		// The operation wrote the "shell.open" row; Closed writes the
		// matching "shell.close" row with the session's lifetime.
		recMeta := recording.BeginInput{
			AgentID:   agentID,
			HostID:    term.Host.ID,
			ProjectID: term.Host.ProjectID,
			UserID:    caller.UserID,
			// Shell is filled in once runV2Terminal knows which shell
			// of term.Shells the agent actually started.
			StartedAt: time.Now().UTC(),
		}
		runErr := runV2Terminal(ctx, ws, term, recMgr, recMeta)
		if runErr != nil && !errors.Is(runErr, context.Canceled) {
			log.Debug("v2 terminal %s: %v", agentID, runErr)
		}
		closeIfMoved(ws, dr, term)
		closeIfShellFailed(ws, runErr)
		closeIfLinkLost(ws, term, runErr)
		term.Closed(runErr)
	}
}

// openShellWithFallback opens the first shell in chain that the agent
// can start. open runs one candidate: it returns the live stream and
// the agent's open-ack error ("" on success). A transport error (open's
// third return) aborts at once — the link is gone, not the shell. An
// agent open error (a missing binary on a bash-less host) closes that
// stream and tries the next candidate; the last candidate's error is
// returned when none start. chain is never empty (resolveShells
// guarantees it).
func openShellWithFallback(chain []string, open func(shell string) (io.ReadWriteCloser, string, error)) (io.ReadWriteCloser, string, error) {
	var lastAgentErr string
	for _, sh := range chain {
		stream, ackErr, err := open(sh)
		if err != nil {
			return nil, "", err
		}
		if ackErr == "" {
			return stream, sh, nil
		}
		_ = stream.Close()
		lastAgentErr = ackErr
	}
	return nil, "", &shellOpenError{msg: lastAgentErr}
}

// closeIfShellFailed closes a terminal whose shell did not start with
// the agent's reason, so the Web UI can show it (#500).
func closeIfShellFailed(ws *websocket.Conn, runErr error) {
	var se *shellOpenError
	if errors.As(runErr, &se) {
		_ = ws.Close(websocket.StatusCode(shellFailedCloseCode), truncateCloseReason(shellFailedReason+se.msg))
	}
}

// closeIfLinkLost closes a terminal whose agent link ended with the
// reason, unless closeIfMoved knew a better one.
func closeIfLinkLost(ws *websocket.Conn, term *operations.Terminal, runErr error) {
	var le *linkLostError
	switch {
	case !errors.As(runErr, &le):
	case term.Displaced():
		_ = ws.Close(websocket.StatusCode(agentReconnectedCloseCode), agentReconnectedReason)
	default:
		_ = ws.Close(websocket.StatusCode(linkLostCloseCode), linkLostReason)
	}
}

// truncateCloseReason trims s to the close-reason limit on a rune
// boundary.
func truncateCloseReason(s string) string {
	if len(s) <= maxCloseReason {
		return s
	}
	s = s[:maxCloseReason]
	for len(s) > 0 && !utf8.ValidString(s) {
		s = s[:len(s)-1]
	}
	return s
}

// openTerminalShell opens the PTY on the agent with the first shell of
// term.Shells it can start, reading each candidate's open ack.
func openTerminalShell(term *operations.Terminal, cols, rows uint32) (io.ReadWriteCloser, string, error) {
	return openShellWithFallback(term.Shells, func(sh string) (io.ReadWriteCloser, string, error) {
		st, oerr := term.OpenShell(&v2pb.ProcessOpenRequest{
			Command: sh,
			Cols:    cols,
			Rows:    rows,
			Pty:     true,
		})
		if oerr != nil {
			return nil, "", &linkLostError{oerr}
		}
		var ack v2pb.ProcessOpenResponse
		if rerr := link.ReadFrame(st, &ack); rerr != nil {
			_ = st.Close()
			return nil, "", &linkLostError{rerr}
		}
		return st, ack.Error, nil
	})
}

// closeOnDrainExpiry closes a long-lived terminal with the moved
// reason when the drain grace ends. Closing (rather than cancelling the
// context, which makes the WebSocket library drop the connection
// without a close frame) lets the browser see the reason; the read
// loop then ends and the agent stream with it (#438).
func closeOnDrainExpiry(ctx context.Context, ws *websocket.Conn, dr *drain.State) {
	select {
	case <-dr.Expired():
		_ = ws.Close(websocket.StatusCode(drain.CloseCode), drain.CloseReason)
	case <-ctx.Done():
	}
}

// closeIfMoved closes a terminal cut by a drain, here (the grace
// ended) or on the replica holding the agent's link (it is moving),
// with the reason the Web UI shows as "connection moved, reopen".
func closeIfMoved(ws *websocket.Conn, dr *drain.State, term *operations.Terminal) {
	if dr.IsExpired() || term.Moving() {
		_ = ws.Close(websocket.StatusCode(drain.CloseCode), drain.CloseReason)
	}
}

// runV2Terminal drives one browser WS session. Flow:
//
//  1. Read the first frame. It must be opcode '1' (resize) so we can
//     pass real dimensions when opening the process stream —
//     starting at 0×0 breaks ncurses apps (vim, tmux) until the
//     first SIGWINCH.
//  2. Open STREAM_TYPE_PROCESS_OPEN with those dimensions.
//  3. Read ProcessOpenResponse; abort on Error (the handler then
//     closes with shell_failed). Send the started shell (opcode '4').
//  4. Open a recording session (no-op when recMgr is disabled).
//  5. Run two pumps: WS → stream, stream → WS.
//
// It returns with the WebSocket still open and its input pump still
// reading, so that the caller can close it with a reason: cancelling a
// read drops the connection without a close frame (#532). The pump ends
// when the caller closes ws or ctx ends.
func runV2Terminal(ctx context.Context, ws *websocket.Conn, term *operations.Terminal, recMgr *recording.Manager, recMeta recording.BeginInput) error {
	agentID := term.Host.AgentID
	firstType, firstData, err := ws.Read(ctx)
	if err != nil {
		return err
	}
	if firstType != websocket.MessageBinary || len(firstData) == 0 {
		return errors.New("first frame must be binary resize opcode")
	}
	cols, rows, err := parseResizeFrame(firstData)
	if err != nil {
		return err
	}

	recMeta.Cols = cols
	recMeta.Rows = rows

	stream, shell, err := openTerminalShell(term, cols, rows)
	if err != nil {
		return err
	}
	defer func() { _ = stream.Close() }()
	// Tell the browser which shell started (no pump runs yet, so this
	// write needs no lock).
	if err := ws.Write(ctx, websocket.MessageBinary, append([]byte{termOpcodeShell}, shell...)); err != nil {
		return err
	}

	// Record the shell that actually started, for the .cast metadata
	// and the shell.close audit row.
	recMeta.Shell = shell
	term.Started(shell)

	// Begin recording AFTER the agent acknowledges the PTY open — a
	// rejected open should not leave an empty .cast on disk. When the
	// manager is disabled Begin returns a no-op session.
	recSess := beginTerminalRecording(recMgr, recMeta, agentID)
	defer recSess.Finish(context.Background(), "") // nil-safe

	// writeWS serialises the single browser-facing write stream.
	var wsMu sync.Mutex
	writeWS := func(op byte, payload []byte) error {
		wsMu.Lock()
		defer wsMu.Unlock()
		buf := make([]byte, 1+len(payload))
		buf[0] = op
		copy(buf[1:], payload)
		return ws.Write(ctx, websocket.MessageBinary, buf)
	}

	// WS → stream pump. Closing the stream unblocks link.ReadFrame on the
	// main pump, so a silent browser disconnect does not leak the
	// goroutine and the agent-side PTY.
	var browserGone atomic.Bool
	go func() {
		defer func() { _ = stream.Close() }()
		browserGone.Store(pumpTerminalInput(ctx, ws, stream, recSess))
	}()

	// stream → WS pump.
	for {
		var f v2pb.ProcessFrame
		if err := link.ReadFrame(stream, &f); err != nil {
			if browserGone.Load() {
				return nil
			}
			return &linkLostError{err}
		}
		switch p := f.Payload.(type) {
		case *v2pb.ProcessFrame_Stdout:
			recSess.WriteOutput(p.Stdout)
			if err := writeWS(termOpcodeInput, p.Stdout); err != nil {
				return nil
			}
		case *v2pb.ProcessFrame_Stderr:
			recSess.WriteOutput(p.Stderr)
			if err := writeWS(termOpcodeInput, p.Stderr); err != nil {
				return nil
			}
		case *v2pb.ProcessFrame_Exit:
			// Agent-side exit ends the session. Propagate an empty
			// input frame so xterm shows the usual "process exited"
			// beat and close the WS.
			return nil
		}
	}
}

// beginTerminalRecording opens a recording session for the terminal.
// It returns nil when recording is disabled (recMgr == nil); a Begin
// failure is logged and Begin's result is returned as is. The
// *recording.Session methods are nil-safe.
func beginTerminalRecording(recMgr *recording.Manager, recMeta recording.BeginInput, agentID string) *recording.Session {
	if recMgr == nil {
		return nil
	}
	// Use a context detached from the request so the row finalisation
	// can run after the WS has closed.
	recSess, err := recMgr.Begin(context.Background(), recMeta)
	if err != nil {
		log.L.Warn("recording_begin_failed",
			"agent_id", agentID,
			"error", err.Error(),
		)
	}
	return recSess
}

// pumpTerminalInput is the WS → stream pump: it forwards browser
// input and resize frames to the agent's process stream until the WS
// read (the browser is gone) or a stdin write fails.
func pumpTerminalInput(ctx context.Context, ws *websocket.Conn, stream io.Writer, recSess *recording.Session) (browserGone bool) {
	for {
		typ, data, err := ws.Read(ctx)
		if err != nil {
			return true
		}
		if typ != websocket.MessageBinary || len(data) == 0 {
			continue
		}
		switch data[0] {
		case termOpcodeInput:
			recSess.WriteInput(data[1:])
			if err := link.WriteFrame(stream, &v2pb.ProcessFrame{
				Payload: &v2pb.ProcessFrame_Stdin{Stdin: data[1:]},
			}); err != nil {
				return false
			}
		case termOpcodeResize:
			cols, rows, perr := parseResizeFrame(data)
			if perr != nil {
				continue
			}
			recSess.WriteResize(cols, rows)
			_ = link.WriteFrame(stream, &v2pb.ProcessFrame{
				Payload: &v2pb.ProcessFrame_Resize{Resize: &v2pb.WindowSize{Cols: cols, Rows: rows}},
			})
		case termOpcodePause, termOpcodeResume:
			// ignored
		}
	}
}

// Sub-MIN dims indicate a layout transient on the browser side
// (xterm-fit reading from a drawer/panel that's still animating).
// Forwarding them to the agent's PTY thrashes the live shell AND
// pollutes the recorded .cast with "huge text" jumps mid-stream.
// The browser already filters this; the server clamp is defense in
// depth so an old / third-party client can't ship 9×7 either.
const (
	minTermCols = 40
	minTermRows = 10
)

// parseResizeFrame unpacks the opcode-'1' JSON body into cols+rows.
// Accepts a frame with or without the leading opcode byte so callers
// that already stripped it still work. Floors absurdly-small values
// to a sane minimum (see minTerm*) — see the comment on those consts.
func parseResizeFrame(data []byte) (cols, rows uint32, err error) {
	body := data
	if len(body) > 0 && body[0] == termOpcodeResize {
		body = body[1:]
	}
	var r termResize
	if err := json.Unmarshal(body, &r); err != nil {
		return 0, 0, err
	}
	// Treat a missing field (0) as "use the conventional default"
	// rather than the floor — most callers that omit the field
	// genuinely want 80×24, not 20×5.
	if r.Columns == 0 {
		r.Columns = 80
	} else if r.Columns < minTermCols {
		r.Columns = minTermCols
	}
	if r.Rows == 0 {
		r.Rows = 24
	} else if r.Rows < minTermRows {
		r.Rows = minTermRows
	}
	return r.Columns, r.Rows, nil
}

// RegisterV2TerminalRoute mounts the project-scoped terminal WS
// endpoint at GET /api/v1/projects/:pid/agents/:agent_id/terminal/ws.
// The route carries authentication only; the open_terminal operation
// requires hosts:exec on :pid and refuses an agent of another project
// (a cross-project pivot through a forged agent_id), #441.
//
// Auth uses RequireAuthWS (not RequireAuth) because browsers can't set
// Authorization headers on WebSocket upgrade requests. The browser
// passes the token as a "Bearer.<token>" Sec-WebSocket-Protocol entry;
// the middleware extracts it and sets the principal the operation
// authorizes.
func RegisterV2TerminalRoute(engine *gin.Engine, svc *core.AgentLinkService, rbac *RBAC, recMgr *recording.Manager) {
	ops := newRESTOperations(rbac, svc, nil)
	grp := engine.Group("/api/v1/projects/:pid/agents/:agent_id")
	grp.Use(rbac.RequireAuthWS())
	grp.GET("/terminal/ws", NewV2TerminalHandler(ops, recMgr))
}
