package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"strconv"
	"strings"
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
	"github.com/WangYihang/Platypus/internal/share"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// Terminal WS opcodes — mirror what the browser's xterm.js adapter
// (desktop/frontend) speaks. Kept as bytes for zero-allocation
// prefix handling; the first byte of every frame is the opcode.
const (
	termOpcodeInput  byte = '0' // browser→server: stdin bytes
	termOpcodeResize byte = '1' // browser→server: JSON {columns, rows}
	// File transfer with sz and rz, both ways: control messages (JSON)
	// and file bytes. See handler_terminal_transfer.go.
	termOpcodeTransfer byte = '2'
	termOpcodeFileData byte = '3'
	// termOpcodeShell is server→browser: the shell that started (its
	// path, UTF-8), sent once before any output so the UI can show
	// which shell of the fallback chain is running.
	termOpcodeShell byte = '4'
	// termOpcodeRecording is server→browser, once after the shell: "on",
	// "off" as recording is turned off, or "failed" as it cannot begin.
	termOpcodeRecording byte = '5'
	// termOpcodeHostUser is server→browser, once after these two, if the role
	// of the caller names a user of the host: that user.
	termOpcodeHostUser byte = '6'
)

// Close of a terminal whose shell could not start: a private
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
	// The terminal may not go on, for a reason of operations.Tunnel…: the user
	// signed out or may use no shell here any more, or the project was deleted.
	accessEndedCloseCode = 4004
	// The shell ended by itself; its exit code follows. The WebSocket closes
	// normally.
	shellExitReason = "exit:"
	// maxCloseReason is the WebSocket limit on a close reason (125
	// bytes of control-frame payload less the 2-byte code).
	maxCloseReason = 123
)

var errNoWebSocket = errors.New("not a WebSocket")

// shellOpenError is the agent's refusal to start every shell of the
// chain (a missing binary, a denied allowlist entry).
type shellOpenError struct{ msg string }

func (e *shellOpenError) Error() string { return "agent open error: " + e.msg }

// shellExit is the end of a terminal whose shell exited, which is no failure.
type shellExit struct{ code int32 }

func (e *shellExit) Error() string { return shellExitReason + strconv.Itoa(int(e.code)) }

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

// NewV2TerminalHandler serves a host's terminal. open_terminal
// authorizes the caller (hosts:exec) and finds the agent's link, here or on
// another replica; the handler carries the bytes between xterm.js and the
// agent's STREAM_TYPE_PROCESS_OPEN. With recMgr it records them.
//
// @Summary     Open a terminal on a host
// @Description A WebSocket with a new shell on the host, which ends with the connection. A
// @Description program sends its token in the Authorization header; a browser cannot, and sends
// @Description it as the subprotocol "Bearer.<token>" next to "tty". Every message is binary:
// @Description one character for its kind, then the content.
// @Description To the server: "1" is the size as {"columns": 80, "rows": 24}, which has to come
// @Description first and again when it changes; "0" is what the user types.
// @Description From the server: "4" is the shell that started, once; "0" is output. Ignore
// @Description other kinds: "2" and "3" are file transfers of the web UI, "6" is for sharing the
// @Description terminal there.
// @Description When the shell exits, the WebSocket closes with code 1000 and the reason
// @Description "exit:" and the exit code, such as "exit:7"; -1 is a shell that a signal ended.
// @Description Other ends: 1012 the server restarts, 4001 the shell did not start, 4002 the
// @Description agent connected again, 4003 the connection to the host was lost, 4004 the
// @Description access ended.
// @Description Terminals are in the activity log, and recorded if the server does that. Needs
// @Description hosts:exec.
// @ID          open_terminal
// @Tags        agents
// @Param       pid path string true "Project ID"
// @Param       agent_id path string true "Agent ID"
// @Param       shell query string false "The shell, such as /bin/zsh; without it the usual one of the host"
// @Param       container query string false "The full ID or the name of a Docker or Podman container of the host: the shell, bash or else sh, runs in it"
// @Success     200 "never: it answers 101 and becomes the WebSocket"
// @Failure     400 {object} errorJSON "not a WebSocket, or a name of a shell or container that cannot be one"
// @Failure     403 {object} deniedJSON "missing hosts:exec"
// @Failure     404 {object} errorJSON "no such agent in the project, or it is offline, or no such container on the host"
// @Failure     409 {object} errorJSON "several containers have the name, or Kubernetes runs it"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/agents/{agent_id}/terminal/ws [get]
func NewV2TerminalHandler(ops *operations.Service, recMgr *recording.Manager, hub *share.Hub, transfers *FileArchiveDeps) gin.HandlerFunc {
	return func(c *gin.Context) {
		caller := restCaller(c)
		term, err := ops.OpenTerminal.Do(c.Request.Context(), caller, &operations.TerminalRequest{
			HostTarget: restAgentTarget(c),
			Shell:      c.Query("shell"),
			Container:  c.Query("container"),
		})
		if err != nil {
			writeError(c, err)
			return
		}
		agentID := term.Host.AgentID
		if !strings.EqualFold(c.GetHeader("Upgrade"), "websocket") {
			badRequest(c, "this is a WebSocket")
			term.Closed(errNoWebSocket)
			return
		}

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
		ws.SetReadLimit(termReadLimit)

		ctx, cancel := context.WithCancel(c.Request.Context())
		defer cancel()
		// A draining server lets the terminal run until its
		// grace ends, then closes it with a reason the UI shows as
		// "connection moved, reopen".
		dr := drain.FromContext(c.Request.Context())
		defer dr.Track()()
		go closeOnDrainExpiry(ctx, ws, dr)
		// The caller's access is checked again while the terminal is open.
		// Only the shell's stream ends with it: ending a read of ws drops
		// the connection without a close frame.
		endable, end := context.WithCancelCause(ctx)
		defer end(nil)
		shellCtx, stopWatch := term.WatchAccess(endable)
		defer stopWatch()
		defer context.AfterFunc(shellCtx, func() {
			if operations.AccessEnded(shellCtx) {
				closeAccessEnded(ws, operations.AccessEndReason(shellCtx))
			}
		})()

		// The operation wrote the "shell.open" row; Closed writes the
		// matching "shell.close" row with the session's lifetime.
		recMeta := recording.BeginInput{
			AgentID:   agentID,
			HostID:    term.Host.ID,
			ProjectID: term.Host.ProjectID,
			UserID:    caller.UserID,
			Username:  caller.Username,
			HostUser:  term.HostUser(),
			Title:     term.RecordingTitle(),
			// Shell is filled in once runV2Terminal knows which shell
			// of term.Shells the agent actually started.
			StartedAt: time.Now().UTC(),
		}
		runErr := runV2Terminal(ctx, shellCtx, ws, term, recMgr, recMeta, caller, transfers, func(b *terminalBridge, recorded string) *sharedTerminal {
			return openToGuests(hub, term, caller, b, recorded, end)
		})
		runErr = closeIfEnded(shellCtx, ws, runErr)
		if runErr != nil && !errors.Is(runErr, context.Canceled) {
			log.Debug("v2 terminal %s: %v", agentID, runErr)
		}
		closeIfMoved(ws, dr, term)
		closeIfShellFailed(ws, runErr)
		closeIfLinkLost(ctx, ws, term, runErr)
		term.Closed(runErr)
	}
}

// closeIfEnded closes ws if the caller's access ended or the shell exited, and
// returns what is left as a failure: an exit is none.
func closeIfEnded(shellCtx context.Context, ws *websocket.Conn, runErr error) error {
	var exit *shellExit
	exited := errors.As(runErr, &exit)
	if operations.AccessEnded(shellCtx) {
		closeAccessEnded(ws, operations.AccessEndReason(shellCtx))
		return operations.ErrAccessEnded
	}
	if exited {
		_ = ws.Close(websocket.StatusNormalClosure, exit.Error())
		return nil
	}
	return runErr
}

// openShellWithFallback opens the first shell of chain that the agent can
// start. If the agent says that it cannot, as for bash on a host without it,
// the next one is tried; an error of the link ends it at once. The last error
// of the agent is returned. chain is not empty (resolveShells).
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

func closeAccessEnded(ws *websocket.Conn, reason string) {
	_ = ws.Close(websocket.StatusCode(accessEndedCloseCode), truncateCloseReason(reason))
}

// closeIfShellFailed closes a terminal whose shell did not start with
// the agent's reason, so the Web UI can show it.
func closeIfShellFailed(ws *websocket.Conn, runErr error) {
	if se, ok := errors.AsType[*shellOpenError](runErr); ok {
		_ = ws.Close(websocket.StatusCode(shellFailedCloseCode), truncateCloseReason(shellFailedReason+se.msg))
	}
}

// closeIfLinkLost closes a terminal whose agent link ended with the reason,
// unless closeIfMoved knew a better one. Deleting a project cuts the links too.
func closeIfLinkLost(ctx context.Context, ws *websocket.Conn, term *operations.Terminal, runErr error) {
	if _, ok := errors.AsType[*linkLostError](runErr); !ok {
		return
	}
	closeLinkLost(ctx, ws, term)
}

// overLink is a terminal or a desktop.
type overLink interface {
	EndReason(ctx context.Context) string
	Moving() bool
	Displaced() bool
}

func closeLinkLost(ctx context.Context, ws *websocket.Conn, on overLink) {
	reason := on.EndReason(ctx)
	switch {
	case reason != "":
		closeAccessEnded(ws, reason)
	case on.Displaced():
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
func openTerminalShell(ctx context.Context, term *operations.Terminal, cols, rows uint32) (io.ReadWriteCloser, string, error) {
	if term.Container != nil {
		return openContainerShell(ctx, term, cols, rows)
	}
	return openShellWithFallback(term.Shells, func(sh string) (io.ReadWriteCloser, string, error) {
		st, oerr := term.OpenShell(ctx, &v2pb.ProcessOpenRequest{
			Command: sh,
			Cols:    cols,
			Rows:    rows,
			Pty:     true,
		})
		if oerr != nil {
			return nil, "", &linkLostError{oerr}
		}
		return awaitProcess(st, term.StartedAs)
	})
}

// awaitProcess reads the agent's answer to the open of a process: its error,
// if the process did not start, or else gives started its number. If the link
// broke, st is closed.
func awaitProcess(st io.ReadWriteCloser, started func(pid int64)) (io.ReadWriteCloser, string, error) {
	var ack v2pb.ProcessOpenResponse
	if err := link.ReadFrame(st, &ack); err != nil {
		_ = st.Close()
		_, noUser := errors.AsType[*core.HostUserError](err)
		if _, noPlugin := errors.AsType[*core.PluginMissingError](err); noUser || noPlugin {
			return nil, "", &shellOpenError{msg: err.Error()} // no other shell helps
		}
		return nil, "", &linkLostError{err}
	}
	if ack.Error == "" && started != nil {
		started(ack.GetPid())
	}
	return st, ack.Error, nil
}

// closeOnDrainExpiry closes a long-lived terminal with the moved
// reason when the drain grace ends. Closing (rather than cancelling the
// context, which makes the WebSocket library drop the connection
// without a close frame) lets the browser see the reason; the read
// loop then ends and the agent stream with it.
func closeOnDrainExpiry(ctx context.Context, ws *websocket.Conn, dr *drain.State) {
	select {
	case <-dr.Expired():
		_ = ws.Close(websocket.StatusCode(drain.CloseCode), drain.CloseReason)
	case <-ctx.Done():
	}
}

// closeIfMoved closes what was cut by a drain, here (the grace
// ended) or on the replica holding the agent's link (it is moving),
// with the reason the Web UI shows as "connection moved, reopen".
func closeIfMoved(ws *websocket.Conn, dr *drain.State, on overLink) {
	if dr.IsExpired() || on.Moving() {
		_ = ws.Close(websocket.StatusCode(drain.CloseCode), drain.CloseReason)
	}
}

// runV2Terminal drives one session. The first frame must be the size ('1'), as
// vim or tmux break when a terminal starts with 0×0. Then it opens the
// process, sends the name of the shell ('4') and copies both ways.
//
// It returns with the WebSocket open and its input still read, so that the
// caller can close it with a reason: cancelling a read drops the connection
// without a close frame. That reading ends when the caller closes ws or
// ctx ends. The shell's stream, and a file transfer, end with shellCtx.
func runV2Terminal(ctx, shellCtx context.Context, ws *websocket.Conn, term *operations.Terminal, recMgr *recording.Manager, recMeta recording.BeginInput, caller *operations.Caller, transfers *FileArchiveDeps, open func(b *terminalBridge, recorded string) *sharedTerminal) error {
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

	stream, shell, err := openTerminalShell(shellCtx, term, cols, rows)
	if err != nil {
		return err
	}
	defer func() { _ = stream.Close() }()
	// Record the shell that actually started, for the .cast metadata
	// and the shell.close audit row.
	recMeta.Shell = shell
	term.Started(shell)

	// Begin recording AFTER the agent acknowledges the PTY open — a
	// rejected open should not leave an empty .cast on disk. When the
	// manager is disabled Begin returns a no-op session.
	recSess, recorded := beginTerminalRecording(recMgr, recMeta, term)
	defer recSess.Finish(context.Background(), "") // nil-safe

	// Tell the browser which shell started, whether it is recorded and as whom it
	// runs (no pump runs yet, so these writes need no lock).
	frames := []string{string(termOpcodeShell) + shell, string(termOpcodeRecording) + recorded}
	if user := term.HostUser(); user != "" {
		frames = append(frames, string(termOpcodeHostUser)+user)
	}
	for _, frame := range frames {
		if err := ws.Write(ctx, websocket.MessageBinary, []byte(frame)); err != nil {
			return err
		}
	}

	bridge := newTerminalBridge(ctx, shellCtx, ws, stream, term, caller, transfers, recSess)

	bridge.shared = open(bridge, recorded)
	defer bridge.shared.guests.Close()
	bridge.shared.guests.Resize(cols, rows)
	if err := bridge.shared.tell(shareMessage{ID: term.WorkID}); err != nil {
		return err
	}

	// WS → stream pump. When the browser is gone it stops the main pump,
	// and with it a transfer; closing the stream ends the agent-side PTY.
	// So a silent disconnect leaks neither.
	defer bridge.stop(nil)
	go func() {
		defer func() { _ = stream.Close() }()
		pumpTerminalInput(ctx, ws, bridge, recSess)
	}()
	go keepSocketAlive(ctx, ws, socketPing, socketGone, &bridge.reading)

	return bridge.run(stream)
}

// beginTerminalRecording begins to record the terminal, and says what the
// browser is told (termOpcodeRecording). The terminal opens in any case. The
// *recording.Session methods are nil-safe.
func beginTerminalRecording(recMgr *recording.Manager, recMeta recording.BeginInput, term *operations.Terminal) (*recording.Session, string) {
	if recMgr == nil {
		return nil, "off"
	}
	// Use a context detached from the request so the row finalisation
	// can run after the WS has closed.
	recSess, err := recMgr.Begin(context.Background(), recMeta)
	if err != nil {
		log.L.Warn("recording_begin_failed",
			"agent_id", term.Host.AgentID,
			"error", err.Error(),
		)
	}
	term.Recorded(recSess.ID(), err)
	switch {
	case err != nil:
		return nil, "failed"
	case recSess.ID() == "":
		return nil, "off"
	}
	return recSess, "on"
}

// pumpTerminalInput is the WS → stream pump: it forwards browser
// input and resize frames to the agent's process stream until the WS
// read or a stdin write fails.
func pumpTerminalInput(ctx context.Context, ws *websocket.Conn, bridge *terminalBridge, recSess *recording.Session) {
	for {
		bridge.reading.Store(true)
		typ, data, err := ws.Read(ctx)
		bridge.reading.Store(false)
		if err != nil {
			bridge.stop(nil)
			return
		}
		if typ != websocket.MessageBinary || len(data) == 0 {
			continue
		}
		switch data[0] {
		case termOpcodeInput:
			if err := bridge.input(bridge.caller.Username, data[1:]); err != nil {
				return
			}
		case termOpcodeResize:
			cols, rows, perr := parseResizeFrame(data)
			if perr != nil {
				continue
			}
			recSess.WriteResize(cols, rows)
			bridge.shared.guests.Resize(cols, rows)
			_ = bridge.send(&v2pb.ProcessFrame{
				Payload: &v2pb.ProcessFrame_Resize{Resize: &v2pb.WindowSize{Cols: cols, Rows: rows}},
			})
		case termOpcodeTransfer, termOpcodeFileData:
			bridge.fromBrowser(data[0], data[1:])
		case termOpcodeShare:
			bridge.shared.answer(data[1:])
		}
	}
}

// parseResizeFrame unpacks the opcode-'1' JSON body into cols+rows.
// Accepts a frame with or without the leading opcode byte so callers
// that already stripped it still work. A small size is passed on as it
// is: full-screen programs draw wrongly if the shell believes its pane is
// larger. The browser leaves out the sizes a pane has while it opens.
func parseResizeFrame(data []byte) (cols, rows uint32, err error) {
	body := data
	if len(body) > 0 && body[0] == termOpcodeResize {
		body = body[1:]
	}
	var r termResize
	if err := json.Unmarshal(body, &r); err != nil {
		return 0, 0, err
	}
	// No pane has 0 of either: the caller left it out.
	if r.Columns == 0 {
		r.Columns = 80
	}
	if r.Rows == 0 {
		r.Rows = 24
	}
	return r.Columns, r.Rows, nil
}

// RegisterV2TerminalRoute mounts the terminal's WebSocket at GET
// /api/v1/projects/:pid/agents/:agent_id/terminal/ws, with authentication
// only: open_terminal requires hosts:exec and refuses an agent of another
// project. RequireAuthWS, because a browser cannot set a header on a
// WebSocket.
func RegisterV2TerminalRoute(engine *gin.Engine, svc *core.AgentLinkService, rbac *RBAC, recMgr *recording.Manager, hub *share.Hub, opts ...TerminalOption) {
	ops := newRESTOperations(rbac, svc, nil)
	grp := engine.Group("/api/v1/projects/:pid/agents/:agent_id")
	grp.Use(rbac.RequireAuthWS())
	grp.GET("/terminal/ws", NewV2TerminalHandler(ops, recMgr, hub, terminalTransfers(ops, opts)))
}
