package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"strconv"
	"strings"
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
	// termOpcodeScreen is server→browser, for who comes back to a shell: its
	// whole screen, in place of all that the browser has.
	termOpcodeScreen byte = '8'
	// termOpcodeAlive is browser→server, and comes back at once: a page cannot
	// see pings.
	termOpcodeAlive byte = '9'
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
// @Description A WebSocket with a new shell on the host, which ends with the connection unless
// @Description keep is true: attach_terminal says how to come back to one. A
// @Description program sends its token in the Authorization header; a browser cannot, and sends
// @Description it as the subprotocol "Bearer.<token>" next to "tty". Every message is binary:
// @Description one character for its kind, then the content.
// @Description To the server: "1" is the size as {"columns": 80, "rows": 24}, which has to come
// @Description first and again when it changes; "0" is what the user types.
// @Description From the server: "4" is the shell that started, once; "0" is output. Ignore
// @Description other kinds: "2" and "3" are file transfers of the web UI, "5" and "6" are for its
// @Description display, and "7" is {"id"}, the ID of the terminal.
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
// @Param       keep query bool false "The shell goes on without the connection: until it is ended, or nobody attached for 24 hours. Needs a sign-in, not an access token"
// @Param       page query string false "With keep: a random name for this window. Another one has to take the terminal"
// @Success     200 "never: it answers 101 and becomes the WebSocket"
// @Failure     400 {object} errorJSON "not a WebSocket, or a name of a shell or container that cannot be one"
// @Failure     403 {object} deniedJSON "missing hosts:exec"
// @Failure     404 {object} errorJSON "no such agent in the project, or it is offline, or no such container on the host"
// @Failure     409 {object} errorJSON "several containers have the name, or Kubernetes runs it, or with keep you have 16 terminals open"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/agents/{agent_id}/terminal/ws [get]
func NewV2TerminalHandler(ops *operations.Service, recMgr *recording.Manager, hub *share.Hub, transfers *FileArchiveDeps) gin.HandlerFunc {
	d := &terminalDeps{ops: ops, recordings: recMgr, hub: hub, transfers: transfers}
	return d.open
}

// terminalDeps is what a shell needs.
type terminalDeps struct {
	ops        *operations.Service
	recordings *recording.Manager
	hub        *share.Hub
	transfers  *FileArchiveDeps // nil when they are off
}

func (d *terminalDeps) open(c *gin.Context) {
	caller, keep := restCaller(c), c.Query("keep") == "true"
	term, err := d.ops.OpenTerminal.Do(c.Request.Context(), caller, &operations.TerminalRequest{
		HostTarget: restAgentTarget(c),
		Shell:      c.Query("shell"),
		Container:  c.Query("container"),
		Keep:       keep,
	})
	if err != nil {
		writeError(c, err)
		return
	}
	if !strings.EqualFold(c.GetHeader("Upgrade"), "websocket") {
		badRequest(c, "this is a WebSocket")
		term.Closed("", errNoWebSocket)
		return
	}

	// Origin policy lives in wsAcceptOptions: strict same-origin in
	// production, InsecureSkipVerify only when PLATYPUS_DEV=1
	// (e.g. Vite-dev backend / SPA on different ports). See L1 in
	// the security audit and ws_origin_test.go for the contract.
	ws, err := websocket.Accept(c.Writer, c.Request, wsAcceptOptions("tty"))
	if err != nil {
		log.Warn("v2 terminal: ws upgrade for %s: %v", term.Host.AgentID, err)
		term.Closed("", err)
		return
	}
	defer func() { _ = ws.CloseNow() }()
	ws.SetReadLimit(termReadLimit)
	b := newTermBrowser(c.Request.Context(), ws, caller, c.Query("page"), keep)
	defer b.cancel()
	cols, rows, err := b.size()
	if err != nil {
		term.Closed("", err)
		return
	}
	s, live := d.startShell(b, term, keep, cols, rows)
	if s == nil {
		return
	}
	s.attach(b, nil, false, cols, rows)
	go live()
	s.serve(b)
	if !keep {
		<-s.over
	}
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

// overLink is a terminal or a desktop.
type overLink interface {
	EndReason(ctx context.Context) string
	Moving() bool
	Displaced() bool
}

func closeLinkLost(ctx context.Context, ws *websocket.Conn, on overLink) {
	how := linkLostEnd(ctx, on)
	_ = ws.Close(how.code, truncateCloseReason(how.reason))
}

// linkLostEnd is how something ended whose link to the agent did, for a better
// reason if there is one. Deleting a project cuts the links too.
func linkLostEnd(ctx context.Context, on overLink) terminalEnd {
	// What ended the link may end ctx in this moment.
	reason := on.EndReason(context.WithoutCancel(ctx))
	switch {
	case reason != "":
		return terminalEnd{accessEndedCloseCode, reason}
	case on.Displaced():
		return terminalEnd{agentReconnectedCloseCode, agentReconnectedReason}
	}
	return terminalEnd{linkLostCloseCode, linkLostReason}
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

// closeOnDrain closes a stream that never ends by itself, such as a terminal,
// when the server begins to stop: waiting for it would take the whole grace.
// Closing (rather than cancelling the context, which makes the WebSocket library
// drop the connection without a close frame) lets the browser see the reason;
// the read loop then ends and the agent stream with it.
func closeOnDrain(ctx context.Context, ws *websocket.Conn, dr *drain.State) {
	select {
	case <-dr.Begun():
		_ = ws.Close(websocket.StatusCode(drain.CloseCode), drain.CloseReason)
	case <-ctx.Done():
	}
}

// closeIfMoved closes what was cut by a drain, here or on the replica holding
// the agent's link (it is moving), with the reason that the web UI has a text for.
func closeIfMoved(ws *websocket.Conn, dr *drain.State, on overLink) {
	if dr.Draining() || on.Moving() {
		_ = ws.Close(websocket.StatusCode(drain.CloseCode), drain.CloseReason)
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
	grp.Use(ForTerminals, rbac.RequireAuthWS())
	grp.GET("/terminal/ws", NewV2TerminalHandler(ops, recMgr, hub, terminalTransfers(ops, opts)))
}
