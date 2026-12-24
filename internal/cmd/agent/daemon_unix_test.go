//go:build unix

package agent

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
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
