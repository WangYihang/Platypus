package api

import (
	"context"
	"errors"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"

	"github.com/WangYihang/Platypus/internal/drain"
	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/screen"
)

const (
	// keptGone is how long the browser of a kept shell may be silent. It costs
	// nothing: it attaches again.
	keptGone = time.Minute
	// sizeWait is how long a browser has to say its size.
	sizeWait = 30 * time.Second
	// replacedAfter is how long the page that lost the shell may take to hear it.
	replacedAfter = time.Second
	// takenElsewhereCode closes the page that lost the shell to another one.
	takenElsewhereCode   = 4005
	takenElsewhereReason = "taken_elsewhere"
)

// browserTakes is how long the browser of a kept shell may leave output unread
// before the shell goes on without it. A variable so that tests need not wait.
var browserTakes = 10 * time.Second

// termBrowser is one connection of a user to a shell.
type termBrowser struct {
	ws     *websocket.Conn
	ctx    context.Context
	cancel context.CancelFunc
	caller *operations.Caller
	// page tells the pages of the user apart.
	page string
	// takes and gone are browserTakes and keptGone. Without takes the output
	// waits, as for a program that is paused.
	takes, gone time.Duration
	reading     atomic.Bool
}

// newTermBrowser is the connection ws, for a shell that is kept or not.
func newTermBrowser(ctx context.Context, ws *websocket.Conn, caller *operations.Caller, page string, keep bool) *termBrowser {
	b := &termBrowser{ws: ws, caller: caller, page: page, gone: socketGone}
	if keep {
		b.takes, b.gone = browserTakes, keptGone
	}
	if b.page == "" {
		b.page = "-"
	}
	b.ctx, b.cancel = context.WithCancel(ctx)
	return b
}

func (b *termBrowser) write(op byte, payload []byte) error {
	ctx := b.ctx
	if b.takes > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, b.takes+time.Duration(len(payload)/slowestGuest)*time.Second)
		defer cancel()
	}
	// Ending a write drops the connection.
	return b.ws.Write(ctx, websocket.MessageBinary, append([]byte{op}, payload...))
}

// read returns the next message that is one.
func (b *termBrowser) read() (op byte, data []byte, err error) {
	for {
		b.reading.Store(true)
		typ, data, err := b.ws.Read(b.ctx)
		b.reading.Store(false)
		if err != nil {
			return 0, nil, err
		}
		if typ == websocket.MessageBinary && len(data) > 0 {
			return data[0], data[1:], nil
		}
	}
}

// size reads the first message, which has to be the size of the window: vim or
// tmux break in a terminal that starts with 0×0.
func (b *termBrowser) size() (cols, rows uint32, err error) {
	waiting, cancel := context.WithTimeout(b.ctx, sizeWait)
	defer cancel()
	go closeOnDrain(waiting, b.ws, drain.FromContext(b.ctx))
	typ, data, err := b.ws.Read(waiting)
	if err != nil {
		return 0, 0, err
	}
	if typ != websocket.MessageBinary || len(data) == 0 {
		return 0, 0, errors.New("first frame must be binary resize opcode")
	}
	if cols, rows, err = parseResizeFrame(data); err != nil {
		return 0, 0, err
	}
	cols, rows = b.fit(cols, rows)
	return cols, rows, nil
}

// fit bounds the size of a kept shell, of which the server keeps the screen.
func (b *termBrowser) fit(cols, rows uint32) (uint32, uint32) {
	if b.takes == 0 {
		return cols, rows
	}
	return min(cols, screen.MaxCols), min(rows, screen.MaxRows)
}

// close says how the shell ended.
func (b *termBrowser) close(how terminalEnd) {
	_ = b.ws.Close(how.code, truncateCloseReason(how.reason))
	b.cancel()
}

// replacedBy makes room for another browser: what waits for this one goes on.
func (b *termBrowser) replacedBy(next *termBrowser) {
	if next.page == b.page {
		b.cancel() // it knows
		return
	}
	time.AfterFunc(replacedAfter, b.cancel)
	go b.close(terminalEnd{takenElsewhereCode, takenElsewhereReason})
}
