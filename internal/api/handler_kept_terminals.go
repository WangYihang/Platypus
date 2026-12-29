package api

import (
	"net/http"

	"github.com/coder/websocket"
	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/operations"
)

// The terminals of a user that go on without a browser
// (docs/design/terminal-stays.md).

// keptShell is the shell of the URL if this replica has it. The request is
// for the operation, which refuses one without a shell.
func (h *shareHandler) keptShell(c *gin.Context) (*hostShell, *operations.KeptRequest) {
	req := &operations.KeptRequest{Project: c.Param("pid")}
	if sh := h.hub.Get(c.Param("id")); sh != nil {
		if s, ok := sh.Stream.(*hostShell); ok && s.kept {
			req.Terminal = s.term
			return s, req
		}
	}
	return nil, req
}

// attach comes back to a terminal.
//
// @Summary     Come back to your terminal
// @Description A WebSocket to a terminal that you opened with keep=true, here or on another device.
// @Description One connection has it at a time. All is as for open_terminal, but after "4" to "7"
// @Description comes "8", the whole screen with the lines above it, in place of all that was shown
// @Description before. "9" to the server comes back at once, to see whether the connection works.
// @Description It closes with code 4005 when another page has the terminal now, or had it since
// @Description this one, unless take is true. When the terminal ended within the last hour it
// @Description closes with the code and reason of that.
// @Description Needs a sign-in, not an access token, and hosts:exec. A command line has the one of
// @Description exchange_terminal_code.
// @ID          attach_terminal
// @Tags        agents
// @Param       pid  path  string true  "Project ID"
// @Param       id   path  string true  "ID of the terminal, from list_terminals"
// @Param       page query string false "The random name of this window"
// @Param       take query bool   false "Take the terminal from another page"
// @Success     200 "never: it answers 101 and becomes the WebSocket"
// @Failure     400 {object} errorJSON "not a WebSocket"
// @Failure     403 {object} deniedJSON "missing hosts:exec"
// @Failure     404 {object} errorJSON "it is not open, or not yours, or this is an access token"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/terminals/{id}/ws [get]
func (h *shareHandler) attach(c *gin.Context) {
	caller := restCaller(c)
	s, req := h.keptShell(c)
	if s == nil && h.sayHowItEnded(c, caller) {
		return
	}
	seat, err := h.ops.AttachTerminal.Do(c.Request.Context(), caller, req)
	if err != nil {
		writeError(c, err)
		return
	}
	ws, ctx, end := h.accept(c)
	if ws == nil {
		return
	}
	defer end()
	b := newTermBrowser(ctx, ws, caller, c.Query("page"), true)
	defer b.cancel()
	cols, rows, err := b.size()
	if err != nil {
		return
	}
	if !s.attach(b, seat, c.Query("take") == "true", cols, rows) {
		b.close(terminalEnd{takenElsewhereCode, takenElsewhereReason})
		return
	}
	s.serve(b)
}

// sayHowItEnded answers a page that comes back to a terminal that is over. It
// is false if nothing is known of that.
func (h *shareHandler) sayHowItEnded(c *gin.Context, caller *operations.Caller) bool {
	how, known := h.hub.Ending(c.Param("id"), caller.UserID)
	if !known || !caller.KeepsTerminals() {
		return false
	}
	if ws, _, end := h.accept(c); ws != nil {
		_ = ws.Close(websocket.StatusCode(how.Code), truncateCloseReason(how.Reason))
		end()
	}
	return true
}

// closeKept ends a terminal, whether or not a page has it.
//
// @Summary     End your terminal
// @Description Ends a terminal that you opened with keep=true, on whatever device.
// @Description Needs a sign-in, not an access token, and hosts:exec. A command line has the one of
// @Description exchange_terminal_code.
// @ID          close_terminal
// @Tags        agents
// @Param       pid path string true "Project ID"
// @Param       id  path string true "ID of the terminal, from list_terminals"
// @Success     204
// @Failure     403 {object} deniedJSON "missing hosts:exec"
// @Failure     404 {object} errorJSON "it is not open, or not yours, or this is an access token"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/terminals/{id} [delete]
func (h *shareHandler) closeKept(c *gin.Context) {
	s, req := h.keptShell(c)
	if _, err := h.ops.CloseTerminal.Do(c.Request.Context(), restCaller(c), req); err != nil {
		writeError(c, err)
		return
	}
	s.endWith(errClosedByUser)
	c.Status(http.StatusNoContent)
}

// listKept lists them.
//
// @Summary     List your open terminals
// @Description The terminals that you opened with keep=true, on all devices and in all projects
// @Description where you have hosts:exec, the oldest first. For an access token there are none.
// @ID          list_terminals
// @Tags        agents
// @Produce     json
// @Success     200 {object} operations.KeptTerminals
// @Security    BearerAuth
// @Router      /api/v1/terminals [get]
func (h *shareHandler) listKept(c *gin.Context) {
	out, err := h.ops.ListTerminals.Do(c.Request.Context(), restCaller(c), &operations.KeptListRequest{})
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, out)
}
