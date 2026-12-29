package platypus

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"

	"github.com/coder/websocket"

	"github.com/WangYihang/Platypus/sdk/go/v2/api"
)

// The kinds of a message (open_terminal in the API).
const (
	terminalData     = '0' // both ways
	terminalSize     = '1'
	terminalTransfer = '2' // both ways
	terminalShell    = '4'
	terminalID       = '7'
	terminalScreen   = '8'
)

const (
	terminalReadLimit = 1 << 20   // more than the server sends in one message
	terminalChunk     = 128 << 10 // less than it takes in one
)

// TerminalError is the end of a terminal whose shell did not end by itself.
type TerminalError struct {
	// Code and Reason are those of the WebSocket: open_terminal in the API
	// lists them.
	Code   int
	Reason string
}

func (e *TerminalError) Error() string {
	return fmt.Sprintf("the terminal ended: %s (%d)", e.Reason, e.Code)
}

// TerminalOption changes Terminal.
type TerminalOption func(*terminalOptions)

type terminalOptions struct {
	shell      string
	container  string
	onTransfer func()
	keep       *Client
}

// WithShell starts this shell, such as /usr/bin/fish. Without it the host's
// usual one starts.
func WithShell(shell string) TerminalOption { return func(o *terminalOptions) { o.shell = shell } }

// InContainer starts the shell in a container of the host, by its name or its
// full ID: bash, or else sh. The container has to run in Docker or Podman.
func InContainer(container string) TerminalOption {
	return func(o *terminalOptions) { o.container = container }
}

// Keep lets the shell go on without the connection, until it exits, somebody
// ends it or nobody had it for 24 hours. AttachTerminal comes back to it. as is
// a client with the token of ExchangeTerminalCode for the same server, which a
// person has to sign in for: an access token keeps no terminal.
func Keep(as *Client) TerminalOption { return func(o *terminalOptions) { o.keep = as } }

// OnTransfer is called by Read when somebody starts sz or rz on the host. The
// terminal cancels both: use Upload and Download.
func OnTransfer(f func()) TerminalOption { return func(o *terminalOptions) { o.onTransfer = f } }

// Terminal is a shell on a host with a terminal. One goroutine may read while
// another writes and resizes.
type Terminal struct {
	// ID is that of a terminal with Keep, for AttachTerminal.
	ID string
	// Shell is the program that started, such as /bin/bash.
	Shell string
	// ExitCode is that of the shell, once Read returned io.EOF; -1 if a signal
	// ended it.
	ExitCode int

	onTransfer func()

	ctx  context.Context // of Terminal: Read and Write have none
	ws   *websocket.Conn
	rest []byte // read from ws, not yet by the caller
}

// Terminal starts a shell on the host in a terminal of this size. It ends with
// ctx or Close, or with Keep goes on.
func (h *Host) Terminal(ctx context.Context, columns, rows int, opts ...TerminalOption) (*Terminal, error) {
	var o terminalOptions
	for _, opt := range opts {
		opt(&o)
	}
	project, err := h.client.ProjectID(ctx)
	if err != nil {
		return nil, err
	}
	if o.keep != nil {
		ws, err := o.keep.api.OpenKeptTerminal(ctx, project, h.AgentID, o.container, o.shell, rand.Text())
		return o.start(ctx, ws, err, columns, rows, terminalID)
	}
	ws, err := h.client.api.OpenContainerTerminal(ctx, project, h.AgentID, o.container, o.shell)
	return o.start(ctx, ws, err, columns, rows, terminalShell)
}

// AttachTerminal comes back to a terminal of ListTerminals, and takes it from
// who has it. The first that Read gives is the whole screen, after ESC c, which
// clears the one before. c is as for Keep.
func (c *Client) AttachTerminal(ctx context.Context, project, id string, columns, rows int, opts ...TerminalOption) (*Terminal, error) {
	var o terminalOptions
	for _, opt := range opts {
		opt(&o)
	}
	ws, err := c.api.AttachTerminal(ctx, project, id, rand.Text(), true)
	return o.start(ctx, ws, err, columns, rows, terminalID)
}

// start begins what is in ws, if err is nil, up to the message last.
func (o *terminalOptions) start(ctx context.Context, ws *websocket.Conn, err error, columns, rows int, last byte) (*Terminal, error) {
	if err != nil {
		return nil, err
	}
	ws.SetReadLimit(terminalReadLimit)
	t := &Terminal{ctx: ctx, ws: ws, onTransfer: o.onTransfer}
	err = t.Resize(columns, rows) // the server waits for it
	if err == nil {
		err = t.await(last)
	}
	if err != nil {
		_ = ws.CloseNow()
		return nil, err
	}
	return t, nil
}

// await reads what the server says about the terminal, up to the message last.
func (t *Terminal) await(last byte) error {
	for {
		kind, data, err := t.message()
		if err != nil {
			return err
		}
		switch kind {
		case terminalShell:
			t.Shell = string(data)
		case terminalID:
			var about struct{ ID string }
			if err := json.Unmarshal(data, &about); err != nil {
				return fmt.Errorf("%w: %w", api.ErrNotPlatypus, err)
			}
			t.ID = about.ID
		}
		if kind == last {
			return nil
		}
	}
}

func (t *Terminal) message() (byte, []byte, error) {
	_, data, err := t.ws.Read(t.ctx)
	if err != nil {
		return 0, nil, t.end(err)
	}
	if len(data) == 0 {
		return 0, nil, fmt.Errorf("%w: an empty message", api.ErrNotPlatypus)
	}
	return data[0], data[1:], nil
}

// end is io.EOF if the shell exited, and otherwise why the terminal ended.
func (t *Terminal) end(err error) error {
	closed, ok := errors.AsType[websocket.CloseError](err)
	if !ok {
		return err
	}
	if code, exited := strings.CutPrefix(closed.Reason, "exit:"); exited && closed.Code == websocket.StatusNormalClosure {
		if t.ExitCode, err = strconv.Atoi(code); err == nil {
			return io.EOF
		}
	}
	return &TerminalError{Code: int(closed.Code), Reason: closed.Reason}
}

// Read gives the output. It returns io.EOF when the shell has exited.
func (t *Terminal) Read(p []byte) (int, error) {
	for len(t.rest) == 0 {
		kind, data, err := t.message()
		if err != nil {
			return 0, err
		}
		switch kind {
		case terminalData, terminalScreen:
			t.rest = data
		case terminalTransfer:
			if err := t.cancelTransfer(data); err != nil {
				return 0, err
			}
		}
	}
	n := copy(p, t.rest)
	t.rest = t.rest[n:]
	return n, nil
}

// cancelTransfer answers the question of sz or rz, which would wait for ever.
func (t *Terminal) cancelTransfer(data []byte) error {
	var question struct {
		Type string `json:"type"`
		ID   int    `json:"id"`
	}
	if json.Unmarshal(data, &question) != nil || question.Type != "offer" && question.Type != "pick" {
		return nil
	}
	if t.onTransfer != nil {
		t.onTransfer()
	}
	return t.send(terminalTransfer, fmt.Appendf(nil, `{"type":"cancel","id":%d}`, question.ID))
}

// Ping asks the server whether the connection still works. Another goroutine
// has to be in Read.
func (t *Terminal) Ping(ctx context.Context) error { return t.ws.Ping(ctx) }

// Write types p.
func (t *Terminal) Write(p []byte) (int, error) {
	n := 0
	for part := range slices.Chunk(p, terminalChunk) {
		if err := t.send(terminalData, part); err != nil {
			return n, err
		}
		n += len(part)
	}
	return n, nil
}

// Resize tells the size of the terminal, after it changed.
func (t *Terminal) Resize(columns, rows int) error {
	size, err := json.Marshal(map[string]int{"columns": columns, "rows": rows})
	if err != nil {
		return err
	}
	return t.send(terminalSize, size)
}

func (t *Terminal) send(kind byte, data []byte) error {
	return t.ws.Write(t.ctx, websocket.MessageBinary, append([]byte{kind}, data...))
}

// Close ends the shell if it still runs, unless it has Keep.
func (t *Terminal) Close() error {
	_ = t.ws.CloseNow() // it may have ended already
	return nil
}
