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
	Host      string `arg:"" complete:"host" help:"Name or ID of the host."`
	Shell     string `placeholder:"PATH" help:"The shell to start, such as /usr/bin/fish. Default: the usual one of the host."`
	Container string `placeholder:"NAME" help:"Open it in this container of the host, by its name or full ID. The shell is then bash, or else sh."`
	connection
}

func (*terminalCmd) Help() string {
	return "It ends with the exit code of the shell. To copy files use cp: sz and rz do not work here."
}

func (c *terminalCmd) Run(rc *runContext) error {
	in, inOK := rc.in.(*os.File)
	out, outOK := rc.out.(*os.File)
	if !inOK || !outOK || !isTerminal(in) || !isTerminal(out) {
		return usagef("this is no terminal: use platypus-cli exec to run a command")
	}
	client, err := c.client()
	if err != nil {
		return err
	}
	host, err := client.Host(rc, c.Host)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancelCause(rc)
	defer cancel(nil)
	var transfer atomic.Bool
	columns, rows := size(out)
	t, err := host.Terminal(ctx, columns, rows, platypus.WithShell(c.Shell), platypus.InContainer(c.Container), platypus.OnTransfer(func() { transfer.Store(true) }))
	if err != nil {
		return err
	}
	err = attach(ctx, cancel, t, in, out)
	_ = t.Close()
	if transfer.Load() {
		rc.say("sz and rz do not work here. To copy files: platypus-cli cp")
	}
	return terminalEnd(rc, ctx, t, err)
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

// attach connects the terminal of the host to that of the user until the first
// ends. That of the user is then as it was before.
func attach(ctx context.Context, cancel context.CancelCauseFunc, t *platypus.Terminal, in, out *os.File) error {
	before, err := term.MakeRaw(int(in.Fd()))
	if err != nil {
		return err
	}
	defer func() { _ = term.Restore(int(in.Fd()), before) }()
	restore, err := rawOutput(out)
	if err != nil {
		return err
	}
	defer restore()
	go typed(t, in)
	go resize(ctx, t, out)
	go keepAlive(ctx, cancel, t)
	_, err = io.Copy(out, t)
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
