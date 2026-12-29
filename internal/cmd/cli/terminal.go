package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"runtime"
	"sync/atomic"
	"time"

	"golang.org/x/term"

	platypus "github.com/WangYihang/Platypus/sdk/go/v2"
)

const (
	// pingEvery and pingWait find a connection that is gone without an end, as
	// after a sleep of the computer: in raw mode Ctrl+C does not help.
	pingEvery = 20 * time.Second
	pingWait  = 20 * time.Second
)

var errConnectionLost = errors.New("the connection to the server broke, and the shell ended with it")

type terminalCmd struct {
	Open   terminalOpenCmd   `cmd:"" default:"withargs" help:"Open a terminal on a host."`
	List   terminalListCmd   `cmd:"" help:"List your open terminals, also those of the web UI."`
	Attach terminalAttachCmd `cmd:"" help:"Come back to one of them."`
	End    terminalEndCmd    `cmd:"" help:"End one of them."`
}

type terminalOpenCmd struct {
	Host      string `arg:"" complete:"host" help:"Name or ID of the host."`
	Shell     string `placeholder:"PATH" help:"The shell to start, such as /usr/bin/fish. Default: the usual one of the host."`
	Container string `placeholder:"NAME" help:"Open it in this container of the host, by its name or full ID. The shell is then bash, or else sh."`
	Keep      bool   `help:"Let the shell go on when you leave it or the connection breaks. terminal attach comes back to it."`
	connection
}

func (*terminalOpenCmd) Help() string {
	return "It ends with the exit code of the shell. To copy files use cp: sz and rz do not work here."
}

func (c *terminalOpenCmd) Run(rc *runContext) error {
	w, err := openWindow(rc)
	if err != nil {
		return err
	}
	a, err := c.account()
	if err != nil {
		return err
	}
	if a.token == "" {
		return fmt.Errorf("%s: %w", a.server, errNotSignedIn)
	}
	client, err := a.client()
	if err != nil {
		return err
	}
	host, err := client.Host(rc, c.Host)
	if err != nil {
		return err
	}
	opts := []platypus.TerminalOption{platypus.WithShell(c.Shell), platypus.InContainer(c.Container)}
	if c.Keep {
		m, _, err := a.terminals(rc)
		if err != nil {
			return err
		}
		opts = append(opts, platypus.Keep(m.client))
	}
	return w.show(rc, func(ctx context.Context, columns, rows int, onTransfer platypus.TerminalOption) (*platypus.Terminal, error) {
		t, err := host.Terminal(ctx, columns, rows, append(opts, onTransfer)...)
		if err == nil && c.Keep {
			w.kept = shortID(t.ID)
			rc.say("Terminal %s on %s. It goes on without you. To leave it, press Ctrl+] three times.", w.kept, host.Name)
		}
		return t, err
	})
}

// window is the terminal of the user.
type window struct {
	in, out *os.File
	kept    string // the ID of the terminal in it, if that goes on without us
	shown   windowOutput
}

func openWindow(rc *runContext) (*window, error) {
	in, inOK := rc.in.(*os.File)
	out, outOK := rc.out.(*os.File)
	if !inOK || !outOK || !isTerminal(in) || !isTerminal(out) {
		return nil, usagef("this is no terminal: use platypus-cli exec to run a command")
	}
	return &window{in: in, out: out, shown: windowOutput{to: out}}, nil
}

// show has the terminal that open gives in the window until one of the two ends.
func (w *window) show(rc *runContext, open func(ctx context.Context, columns, rows int, onTransfer platypus.TerminalOption) (*platypus.Terminal, error)) error {
	ctx, cancel := context.WithCancelCause(rc)
	defer cancel(nil)
	var transfer atomic.Bool
	columns, rows := size(w.out)
	t, err := open(ctx, columns, rows, platypus.OnTransfer(func() { transfer.Store(true) }))
	if err != nil {
		return err
	}
	err = w.attach(ctx, cancel, t)
	_ = t.Close()
	if transfer.Load() {
		rc.say("sz and rz do not work here. To copy files: platypus-cli cp")
	}
	err = terminalEnd(rc, ctx, t, err)
	if w.kept != "" {
		return w.goesOn(rc, err)
	}
	return err
}

func terminalEnd(rc, ctx context.Context, t *platypus.Terminal, err error) error {
	switch _, known := errors.AsType[*platypus.TerminalError](err); {
	case err == nil && t.ExitCode == 0:
		return nil
	case err == nil:
		return &exitError{code: exitOf(t.ExitCode)}
	case known:
		return err
	case rc.Err() != nil:
		return rc.Err()
	case ctx.Err() != nil:
		return context.Cause(ctx)
	}
	return fmt.Errorf("%w (%w)", errConnectionLost, err)
}

// attach connects the terminal of the host to the window until the first ends.
// The window is then as it was before.
func (w *window) attach(ctx context.Context, cancel context.CancelCauseFunc, t *platypus.Terminal) error {
	before, err := term.MakeRaw(int(w.in.Fd()))
	if err != nil {
		return err
	}
	defer func() { _ = term.Restore(int(w.in.Fd()), before) }()
	restore, err := rawOutput(w.out)
	if err != nil {
		return err
	}
	defer restore()
	var in io.Reader = w.in
	if w.kept != "" {
		in = &leaving{in: w.in, leave: func() { cancel(errLeft) }}
	}
	go typed(t, in)
	go resize(ctx, t, w.out)
	go keepAlive(ctx, cancel, t)
	if _, err = io.Copy(&w.shown, t); err != nil {
		w.shown.reset() // the shell did not
	}
	return err
}

// typed sends what the user types. It ends with the program: a read from a
// terminal cannot be stopped.
func typed(t *platypus.Terminal, in io.Reader) {
	buf := make([]byte, 32<<10)
	for {
		n, err := in.Read(buf)
		if errors.Is(err, io.EOF) && runtime.GOOS == "windows" {
			buf[0], n, err = 0x1a, 1, nil // Go takes Ctrl+Z at a console for the end
		}
		if n > 0 {
			if _, sendErr := t.Write(buf[:n]); sendErr != nil {
				return // Read of the terminal says why
			}
		}
		if err != nil {
			return
		}
	}
}

func resize(ctx context.Context, t *platypus.Terminal, out *os.File) {
	columns, rows := size(out)
	for range resized(ctx) {
		if c, r := size(out); c != columns || r != rows {
			columns, rows = c, r
			_ = t.Resize(columns, rows)
		}
	}
}

func keepAlive(ctx context.Context, cancel context.CancelCauseFunc, t *platypus.Terminal) {
	tick := time.NewTicker(pingEvery)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		wait, stop := context.WithTimeout(ctx, pingWait)
		err := t.Ping(wait)
		stop()
		if err != nil {
			if errors.Is(err, context.DeadlineExceeded) {
				cancel(errConnectionLost)
			}
			return // Read of the terminal says why
		}
	}
}

func isTerminal(f *os.File) bool { return term.IsTerminal(int(f.Fd())) }

func size(f *os.File) (columns, rows int) {
	columns, rows, err := term.GetSize(int(f.Fd()))
	if err != nil || columns <= 0 || rows <= 0 {
		return 80, 24
	}
	return columns, rows
}
