//go:build !windows

package cli

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/creack/pty"
	"golang.org/x/term"

	platypus "github.com/WangYihang/Platypus/sdk/go/v2"
)

// inTerminal runs a command in a terminal of its own.
type inTerminal struct {
	*running
	screen *os.File // what the user sees and types on
	user   *os.File // the end of the command
	code   chan int
}

func startInTerminal(t *testing.T, args ...string) *inTerminal {
	t.Helper()
	screen, user, err := pty.Open()
	if err != nil {
		t.Skipf("no terminal here: %v", err)
	}
	if err := pty.Setsize(screen, &pty.Winsize{Cols: 100, Rows: 30}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	it := &inTerminal{running: &running{stop: cancel}, screen: screen, user: user, code: make(chan int, 1)}
	go func() {
		buf := make([]byte, 4096)
		for {
			n, err := screen.Read(buf)
			_, _ = it.out.Write(buf[:n])
			if err != nil {
				return
			}
		}
	}()
	go func() {
		it.code <- run(&runContext{Context: ctx, in: user, out: user, errOut: &it.errOut, terminal: true}, args)
	}()
	t.Cleanup(func() {
		cancel()
		_ = screen.Close()
		_ = user.Close()
	})
	return it
}

func (it *inTerminal) typeLine(t *testing.T, line string) {
	t.Helper()
	if _, err := it.screen.WriteString(line + "\n"); err != nil {
		t.Fatal(err)
	}
}

func (it *inTerminal) exit(t *testing.T) int {
	t.Helper()
	select {
	case code := <-it.code:
		return code
	case <-time.After(20 * time.Second):
		t.Fatalf("still running: %s", it.out.String())
		return 0
	}
}

func TestServerTerminal(t *testing.T) {
	s := useServer(t)
	s.signIn(t)
	it := startInTerminal(t, "terminal", s.host.Name, "--shell", "/bin/bash")
	before, err := term.GetState(int(it.user.Fd()))
	if err != nil {
		t.Fatal(err)
	}
	it.typeLine(t, "stty size; echo shell=$0")
	it.out.find(t, `30 100`)
	it.out.find(t, `shell=\S*bash`)

	if err := pty.Setsize(it.screen, &pty.Winsize{Cols: 90, Rows: 20}); err != nil {
		t.Fatal(err)
	}
	_ = syscall.Kill(os.Getpid(), syscall.SIGWINCH) // this terminal is not that of the test
	it.typeLine(t, "sleep 0.5; stty size")
	it.out.find(t, `20 90`)

	it.typeLine(t, "sleep 60") // Ctrl+C is for the host
	time.Sleep(300 * time.Millisecond)
	_, _ = it.screen.Write([]byte{3})
	hint := ""
	if _, err := exec.LookPath("rz"); err == nil { // the agent runs on this computer
		hint = "platypus-cli cp"
		it.typeLine(t, "rz")
		it.out.find(t, "file transfer canceled")
	}
	it.typeLine(t, "exit 7")
	if code := it.exit(t); code != 7 || !strings.Contains(it.errOut.String(), hint) {
		t.Errorf("exit code %d, %s", code, it.errOut.String())
	}
	after, err := term.GetState(int(it.user.Fd()))
	if err != nil || *after != *before {
		t.Errorf("the terminal is not as it was: %v", err)
	}
}

func TestServerTerminalEnds(t *testing.T) {
	s := useServer(t)
	s.signIn(t)
	it := startInTerminal(t, "terminal", s.host.Name, "--shell", "/no/such/shell")
	if code := it.exit(t); code != exitFailed || !strings.Contains(it.errOut.String(), "the shell could not start") {
		t.Errorf("no shell: exit code %d, %s", code, it.errOut.String())
	}
	if r := cli(t, "", "terminal", "x"); r.code != exitUsage || !strings.Contains(r.errOut, "exec") {
		t.Errorf("without a terminal: %+v", r)
	}
}

func TestTerminalEnd(t *testing.T) {
	alive := t.Context()
	lost, cancel := context.WithCancelCause(alive)
	cancel(errConnectionLost)
	stopped, stop := context.WithCancel(alive)
	stop()
	for name, c := range map[string]struct {
		rc, ctx context.Context
		shell   int
		err     error
		exit    int
	}{
		"exit 0":        {alive, alive, 0, nil, 0},
		"a signal":      {alive, alive, -1, nil, 255},
		"signed out":    {alive, alive, 0, &platypus.TerminalError{Code: 4004, Reason: "access_ended"}, exitRefused},
		"moved":         {alive, alive, 0, &platypus.TerminalError{Code: 1012, Reason: "connection_moved"}, exitUnreachable},
		"the host left": {alive, alive, 0, &platypus.TerminalError{Code: 4003, Reason: "link_lost"}, exitNotAll},
		"broken":        {alive, alive, 0, errors.New("EOF"), exitUnreachable},
		"no answer":     {alive, lost, 0, context.Canceled, exitUnreachable},
		"taken":         {alive, alive, 0, &platypus.TerminalError{Code: 4005, Reason: "taken_elsewhere"}, exitTaken},
		"killed":        {stopped, stopped, 0, context.Canceled, exitInterrupted},
	} {
		var errOut bytes.Buffer
		err := terminalEnd(c.rc, c.ctx, &platypus.Terminal{ExitCode: c.shell}, c.err)
		if exit := (&runContext{errOut: &errOut}).report(err); exit != c.exit {
			t.Errorf("%s: %d, %s", name, exit, errOut.String())
		}
	}
}
