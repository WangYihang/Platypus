package operations

import (
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
)

// A loop that survives the hangup starts more while the session is ended.
func TestContainerGuardLeavesNothing(t *testing.T) {
	// Handled here, the hangup is not ignored in the shells, even if go test runs with nohup.
	hangup := make(chan os.Signal, 1)
	signal.Notify(hangup, syscall.SIGHUP)
	defer signal.Stop(hangup)
	var all sync.WaitGroup
	for range 3 {
		all.Go(func() {
			shell := exec.Command("sh", "-c", `(trap : HUP; while :; do sleep 300 & sleep 0.01; done) & echo; sleep 301`)
			shell.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
			out, err := shell.StdoutPipe()
			if err == nil {
				err = shell.Start()
			}
			if err != nil {
				t.Error(err)
				return
			}
			_, _ = out.Read(make([]byte, 1))
			_ = exec.Command("sh", "-c", containerGuardScript, "sh", strconv.Itoa(shell.Process.Pid)).Run() //nolint:gosec // the server's own script
			_ = shell.Wait()
			for _, pid := range inSession(shell.Process.Pid) {
				t.Errorf("%d still runs", pid)
				_ = syscall.Kill(pid, syscall.SIGKILL)
			}
		})
	}
	all.Wait()
}

func inSession(sid int) (pids []int) {
	stats, _ := filepath.Glob("/proc/[0-9]*/stat")
	for _, path := range stats {
		b, _ := os.ReadFile(path) //nolint:gosec // of /proc
		_, rest, _ := strings.Cut(string(b), ") ")
		f := strings.Fields(rest)
		if len(f) > 3 && f[0] != "Z" && f[3] == strconv.Itoa(sid) {
			pid, _ := strconv.Atoi(filepath.Base(filepath.Dir(path)))
			pids = append(pids, pid)
		}
	}
	return pids
}
