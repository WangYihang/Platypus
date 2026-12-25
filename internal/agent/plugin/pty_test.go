package plugin

import (
	"bytes"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

// ptyExitCommand prints "hello" and exits with code 3.
func ptyExitCommand() *exec.Cmd {
	if runtime.GOOS == "windows" {
		return exec.Command("cmd.exe", "/c", "echo hello& exit 3")
	}
	return exec.Command("/bin/sh", "-c", "echo hello; exit 3")
}

// ptyLongCommand runs for about 30 seconds unless killed.
func ptyLongCommand() *exec.Cmd {
	if runtime.GOOS == "windows" {
		return exec.Command("ping", "-n", "30", "127.0.0.1")
	}
	return exec.Command("sleep", "30")
}

// startTestPTY starts cmd on an 80x24 terminal and closes it at cleanup.
func startTestPTY(t *testing.T, cmd *exec.Cmd) ptySession {
	t.Helper()
	s, err := startPTY(cmd, nil, 80, 24)
	if err != nil {
		t.Fatalf("startPTY: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

// drainPTY reads s in a goroutine until Read fails, like relayPTY.
// The returned channel is closed when the reader returns; the func
// waits for the reader and returns what it read.
func drainPTY(t *testing.T, s ptySession) (<-chan struct{}, func() string) {
	t.Helper()
	var (
		mu  sync.Mutex
		out bytes.Buffer
	)
	done := make(chan struct{})
	go func() {
		defer close(done)
		buf := make([]byte, 4096)
		for {
			n, err := s.Read(buf)
			if n > 0 {
				mu.Lock()
				out.Write(buf[:n])
				mu.Unlock()
			}
			if err != nil {
				return
			}
		}
	}()
	return done, func() string {
		select {
		case <-done:
		case <-time.After(10 * time.Second):
			t.Fatal("reader did not finish within 10s after Close")
		}
		mu.Lock()
		defer mu.Unlock()
		return out.String()
	}
}

// waitPTY calls Wait with a timeout.
func waitPTY(t *testing.T, s ptySession, timeout time.Duration) int32 {
	t.Helper()
	type result struct {
		code int32
		err  error
	}
	ch := make(chan result, 1)
	go func() {
		code, err := s.Wait()
		ch <- result{code, err}
	}()
	select {
	case r := <-ch:
		return r.code
	case <-time.After(timeout):
		t.Fatalf("Wait did not return within %v", timeout)
		return 0
	}
}

func TestPTY_OutputAndExitCode(t *testing.T) {
	s := startTestPTY(t, ptyExitCommand())
	readerDone, output := drainPTY(t, s)

	// Same order as relayPTY: Wait, let the reader drain, Close, then
	// wait for the reader.
	code := waitPTY(t, s, 10*time.Second)
	if err := closePTYAfterDrain(s, readerDone); err != nil {
		t.Errorf("Close: %v", err)
	}
	out := output()

	if code != 3 {
		t.Errorf("exit code = %d, want 3", code)
	}
	if !strings.Contains(out, "hello") {
		t.Errorf("output = %q, want it to contain %q", out, "hello")
	}
}

func TestPTY_Resize(t *testing.T) {
	s := startTestPTY(t, ptyLongCommand())
	t.Cleanup(func() { _ = s.Kill() })

	if err := s.Resize(120, 40); err != nil {
		t.Errorf("Resize(120, 40): %v", err)
	}
}

func TestPTY_KillEndsWait(t *testing.T) {
	s := startTestPTY(t, ptyLongCommand())
	_, output := drainPTY(t, s)

	if err := s.Kill(); err != nil {
		t.Fatalf("Kill: %v", err)
	}
	code := waitPTY(t, s, 10*time.Second)
	_ = s.Close()
	output()

	if code == 0 {
		t.Errorf("exit code after Kill = 0, want non-zero")
	}
}

func TestPTY_Pid(t *testing.T) {
	s := startTestPTY(t, ptyLongCommand())
	t.Cleanup(func() { _ = s.Kill() })

	if pid := s.Pid(); pid <= 0 {
		t.Errorf("Pid() = %d, want > 0", pid)
	}
}

func TestPTY_CommandNotFound(t *testing.T) {
	cmd := exec.Command("platypus-no-such-command-for-pty-test")
	s, err := startPTY(cmd, nil, 80, 24)
	if err == nil {
		_ = s.Kill()
		_ = s.Close()
		t.Fatal("startPTY succeeded for a missing command, want an error")
	}
}

// A session that is never read must still close promptly. On Windows,
// ClosePseudoConsole can block until the unread output is drained.
func TestPTY_CloseWithoutReading(t *testing.T) {
	s := startTestPTY(t, ptyExitCommand())
	waitPTY(t, s, 10*time.Second)

	done := make(chan error, 1)
	go func() { done <- s.Close() }()
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("Close: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Close did not return within 10s")
	}
}

// closeSpy is a ptySession that signals when Close is called.
type closeSpy struct {
	ptySession
	closed chan struct{}
}

func (c *closeSpy) Close() error {
	close(c.closed)
	return c.ptySession.Close()
}

// reapProcessHandles must Close a terminal that was never relayed, not
// only kill its child, and claim it so a late relay is refused.
func TestPTY_ReapClosesUnrelayed(t *testing.T) {
	spy := &closeSpy{ptySession: startTestPTY(t, ptyLongCommand()), closed: make(chan struct{})}
	h := &processHandle{id: 1, pty: spy}
	pctx := &pluginCtx{processHandles: map[uint32]*processHandle{1: h}}

	pctx.reapProcessHandles()

	if !h.relayed.Load() {
		t.Error("reaped handle not marked relayed")
	}
	// The reaper kills, waits and closes in the background.
	select {
	case <-spy.closed:
	case <-time.After(10 * time.Second):
		t.Fatal("terminal not closed 10s after reapProcessHandles")
	}
}
