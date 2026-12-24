//go:build linux

package operations

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The script of the hosts with an apt-get that waits for a file: one run at a
// time, a repeated start changes nothing, and a killed run is told from one
// that goes on. The apt-get also ends when the test removes its folder, however
// the test itself ends.
func TestPackageUpdatesScript(t *testing.T) {
	for _, tool := range []string{"sh", "flock", "setsid", "awk"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip(err)
		}
	}
	dir, bin := t.TempDir(), t.TempDir()
	goOn, pid := filepath.Join(bin, "go-on"), filepath.Join(bin, "pid")
	for name, text := range map[string]string{
		"id":          "echo 0",
		"apt-get":     `case "$*" in *upgrade*) echo $PPID >"` + pid + `"; while [ -d "` + bin + `" ] && [ ! -e "` + goOn + `" ]; do sleep 0.01; done; echo "Inst bash [1] (2 x [amd64])";; esac`,
		"apt-mark":    "echo tar",
		"dpkg-query":  "echo installed bash 1",
		"systemd-run": `shift 2; exec setsid "$@" </dev/null >/dev/null 2>&1 &`,
	} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"+text+"\n"), 0o700); err != nil { //nolint:gosec // G306: a program
			t.Fatal(err)
		}
	}
	run := func(want int, args ...string) string {
		t.Helper()
		cmd := exec.Command("sh", append([]string{"-c", packageUpdatesScript, "platypus-update"}, args...)...)
		cmd.Env = []string{"PATH=" + bin + ":" + os.Getenv("PATH"), "PLATYPUS_UPDATE_DIR=" + dir}
		out, _ := cmd.CombinedOutput()
		if got := cmd.ProcessState.ExitCode(); got != want {
			t.Fatalf("%v: exit %d, want %d: %s", args[:2], got, want, out)
		}
		return string(out)
	}
	until := func(id, want string) string {
		t.Helper()
		for end := time.Now().Add(20 * time.Second); ; time.Sleep(10 * time.Millisecond) {
			out := run(0, "poll", id)
			if strings.HasPrefix(out, want) {
				return out
			}
			if time.Now().After(end) {
				t.Fatalf("poll %s: %q, want %q", id, out, want)
			}
		}
	}

	if out := run(0, "poll", "one"); out != "state gone\n" {
		t.Fatalf("poll before any run: %q", out)
	}
	run(0, "start", "one", "check", "all", packageUpdatesScript)
	until("one", "state running\nphase checking\n")
	run(0, "start", "one", "check", "all", packageUpdatesScript)
	run(75, "start", "two", "check", "all", packageUpdatesScript)
	if err := os.WriteFile(goOn, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	r := parseUpdateReport(until("one", "state ended"))
	if r.code != 0 || r.Updated != 1 || len(r.Held) != 1 || r.Manager != "apt" {
		t.Fatalf("report %+v", r)
	}

	if err := os.Remove(goOn); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(pid); err != nil {
		t.Fatal(err)
	}
	run(0, "start", "two", "install", "all", packageUpdatesScript)
	until("two", "state running\nphase installing\n")
	for end := time.Now().Add(20 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		if raw, err := os.ReadFile(pid); err == nil && len(raw) > 0 {
			run2 := exec.Command("kill", "-9", strings.TrimSpace(string(raw)))
			if out, err := run2.CombinedOutput(); err != nil {
				t.Fatalf("kill: %v: %s", err, out)
			}
			break
		}
		if time.Now().After(end) {
			t.Fatal("the install did not begin")
		}
	}
	until("two", "state gone")
}
