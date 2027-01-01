package plugin

import (
	"os/exec"
	"runtime"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/pkg/ssh/ptyproc"
)

// closeSpy is a terminal that signals when Close is called.
type closeSpy struct {
	terminal
	closed chan struct{}
}

func (c *closeSpy) Close() error {
	close(c.closed)
	return c.terminal.Close()
}

// reapProcessHandles must Close a terminal that was never relayed, not
// only kill its child, and claim it so a late relay is refused.
func TestPTY_ReapClosesUnrelayed(t *testing.T) {
	name, args := "sleep", []string{"30"}
	if runtime.GOOS == "windows" {
		name, args = "ping", []string{"-n", "30", "127.0.0.1"}
	}
	long, err := ptyproc.Start(exec.Command(name, args...), ptyproc.Options{Cols: 80, Rows: 24})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = long.Close() })
	spy := &closeSpy{terminal: long, closed: make(chan struct{})}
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
