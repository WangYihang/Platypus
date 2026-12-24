package platypus

import (
	"context"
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
	terminalData  = '0' // both ways
	terminalSize  = '1'
	terminalShell = '4'
)

const (
	terminalReadLimit = 1 << 20   // more than the server sends in one message
	terminalChunk     = 128 << 10 // less than it takes in one
)

// ErrTerminal is in the error of a terminal that ended before its shell did.
var ErrTerminal = errors.New("the terminal ended")

// Terminal is a shell on a host with a terminal. One goroutine may read while
// another writes and resizes.
type Terminal struct {
	// Shell is the program that started, such as /bin/bash.
	Shell string
	// ExitCode is that of the shell, once Read returned io.EOF; -1 if a signal
	// ended it.
	ExitCode int

	ctx  context.Context // of Terminal: Read and Write have none
	ws   *websocket.Conn
	rest []byte // read from ws, not yet by the caller
}

// Terminal starts a shell on the host in a terminal of this size. It ends with
// ctx or Close.
func (h *Host) Terminal(ctx context.Context, columns, rows int) (*Terminal, error) {
	project, err := h.client.ProjectID(ctx)
	if err != nil {
		return nil, err
	}
	ws, err := h.client.api.OpenTerminal(ctx, project, h.AgentID, "")
	if err != nil {
		return nil, err
	}
	ws.SetReadLimit(terminalReadLimit)
	t := &Terminal{ctx: ctx, ws: ws}
	err = t.Resize(columns, rows) // the server waits for it
	if err == nil {
		err = t.awaitShell()
	}
	if err != nil {
		_ = ws.CloseNow()
		return nil, err
	}
	return t, nil
}

func (t *Terminal) awaitShell() error {
	for {
		kind, data, err := t.message()
		if err != nil {
			return err
		}
		if kind == terminalShell {
			t.Shell = string(data)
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
	return fmt.Errorf("%w: %s (%d)", ErrTerminal, closed.Reason, closed.Code)
}

// Read gives the output. It returns io.EOF when the shell has exited.
func (t *Terminal) Read(p []byte) (int, error) {
	for len(t.rest) == 0 {
		kind, data, err := t.message()
		if err != nil {
			return 0, err
		}
		if kind == terminalData {
			t.rest = data
		}
	}
	n := copy(p, t.rest)
	t.rest = t.rest[n:]
	return n, nil
}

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

// Close ends the shell if it still runs.
func (t *Terminal) Close() error {
	_ = t.ws.CloseNow() // it may have ended already
	return nil
}
