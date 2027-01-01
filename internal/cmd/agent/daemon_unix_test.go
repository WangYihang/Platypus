//go:build unix

package agent

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"reflect"
	"syscall"
	"testing"

	"github.com/WangYihang/Platypus/pkg/options"
)

func TestReexecArgsDropsSelfDelete(t *testing.T) {
	got := reexecArgs("/home/a/.platypus/agent/bin/platypus-agent", []string{"--detach", "--self-delete", "--data-dir", "/x", "--self-delete=true"})
	want := []string{"/home/a/.platypus/agent/bin/platypus-agent", "--detach", "--data-dir", "/x"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("reexecArgs = %q, want %q", got, want)
	}
}

// The process that asked for the restart goes on as the new binary, in
// the background and in a terminal alike.
func TestRestartFnStartsTheNewBinaryInPlace(t *testing.T) {
	if bin := os.Getenv("TEST_RESTART_BIN"); bin != "" {
		opts := &options.Options{Detach: os.Getenv("TEST_RESTART_DETACH") == "1"}
		t.Fatalf("still the old process: %v", restartFn(opts, bin)())
	}
	bin := filepath.Join(t.TempDir(), "platypus-agent")
	script := "#!/bin/sh\necho \"new pid=$$ child=$PLATYPUS_DAEMON_CHILD\"\n"
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil { //nolint:gosec // G306: a script to run
		t.Fatal(err)
	}
	for _, detach := range []string{"", "1"} {
		cmd := exec.Command(os.Args[0], "-test.run=^TestRestartFnStartsTheNewBinaryInPlace$") //nolint:gosec // G204: this test
		cmd.Env = append(os.Environ(), "TEST_RESTART_BIN="+bin, "TEST_RESTART_DETACH="+detach, daemonChildEnv+"=")
		out, err := cmd.Output()
		want := fmt.Sprintf("new pid=%d child=%s\n", cmd.Process.Pid, detach)
		if err != nil || string(out) != want {
			t.Errorf("detach %q: got %q, %v; want %q", detach, out, err, want)
		}
	}
}

// An agent that is stopped while it starts itself again ends, and the signal is
// never lost: one that came before keeps the new program from starting, and one
// that comes after ends the process.
func TestRestartFnIsStoppedMeanwhile(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing")
	use := func() *stopSignals {
		s := newStopSignals(t.Context())
		stopping = s
		t.Cleanup(func() { s.cancel(); signal.Stop(s.ch); stopping = nil })
		return s
	}
	t.Run("before", func(t *testing.T) {
		// A signal to oneself may come after kill returned. This sees when it has.
		came := make(chan os.Signal, 1)
		signal.Notify(came, syscall.SIGTERM)
		defer signal.Stop(came)
		for range 200 {
			s := use()
			_ = syscall.Kill(os.Getpid(), syscall.SIGTERM)
			<-came
			if err := restartFn(&options.Options{}, missing)(); !errors.Is(err, errStopping) {
				t.Fatalf("the signal is lost: %v", err)
			}
			<-s.ctx.Done()
		}
	})
	t.Run("the new program does not start", func(t *testing.T) {
		s := use()
		if err := restartFn(&options.Options{}, missing)(); err == nil || errors.Is(err, errStopping) {
			t.Fatalf("error = %v, want that of the missing program", err)
		}
		_ = syscall.Kill(os.Getpid(), syscall.SIGTERM)
		<-s.ctx.Done()
	})
	t.Run("after", func(t *testing.T) {
		if os.Getenv("TEST_RESTART_STOP") != "" {
			s := use()
			if err := s.release(); err != nil {
				t.Fatal(err)
			}
			_ = syscall.Kill(os.Getpid(), syscall.SIGTERM)
			<-s.ctx.Done()
			t.Fatal("the old program took the signal")
		}
		cmd := exec.Command(os.Args[0], "-test.run=^TestRestartFnIsStoppedMeanwhile$/^after$") //nolint:gosec // G204: this test
		cmd.Env = append(os.Environ(), "TEST_RESTART_STOP=1")
		out, _ := cmd.CombinedOutput()
		if ws, ok := cmd.ProcessState.Sys().(syscall.WaitStatus); !ok || ws.Signal() != syscall.SIGTERM {
			t.Errorf("%v: %s", cmd.ProcessState, out)
		}
	})
}
