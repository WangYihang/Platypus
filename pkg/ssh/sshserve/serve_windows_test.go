package sshserve

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/sys/windows"
)

// These run on a real Windows with: go test ./sshserve. What needs an ssh.exe or
// an editor is in the README, to try by hand.

func run(t *testing.T, client *ssh.Client, line string) (out string, code int) {
	t.Helper()
	s, err := client.NewSession()
	if err != nil {
		t.Fatal(err)
	}
	both, err := s.CombinedOutput(line)
	if exit, ok := errors.AsType[*ssh.ExitError](err); ok {
		return string(both), exit.ExitStatus()
	}
	if err != nil {
		t.Fatal(err)
	}
	return string(both), 0
}

func TestWindowsShells(t *testing.T) {
	for shell, lines := range map[string][2]string{
		"cmd.exe":        {"echo hello& exit 3", "echo \"a b\" & exit 256"},
		"powershell.exe": {"echo hello; cmd /c exit 3", "echo '\"a b\"'; exit 256"},
	} {
		t.Run(shell, func(t *testing.T) {
			if out, err := exec.Command(shell, "/c", "echo hello").CombinedOutput(); err != nil || len(out) == 0 { //nolint:gosec // G204: no input
				t.Skip("no such shell, or that of Wine, which does nothing: ", err)
			}
			ctx, cancel := context.WithCancel(t.Context())
			client, _, done := direct(t, ctx, Options{Allow: AllowAll, Shell: shell})
			if out, code := run(t, client, lines[0]); strings.TrimSpace(out) != "hello" || code != 3 {
				t.Errorf("%q, %d", out, code)
			}
			if out, code := run(t, client, lines[1]); strings.TrimSpace(out) != `"a b"` || code != 255 {
				t.Errorf("%q, %d", out, code)
			}
			cancel()
			_ = returned(t, done)
		})
	}
}

func alive(t *testing.T, pid uint32) bool {
	t.Helper()
	h, err := windows.OpenProcess(windows.SYNCHRONIZE, false, pid)
	if err != nil {
		return false
	}
	defer func() { _ = windows.CloseHandle(h) }()
	event, err := windows.WaitForSingleObject(h, 0)
	return err == nil && event == uint32(windows.WAIT_TIMEOUT)
}

// childFile in the environment makes this test program start a child, write both
// numbers into the file, and wait or leave.
const childFile, childStays = "TEST_CHILD_FILE", "TEST_CHILD_STAYS"

func TestMain(m *testing.M) {
	file := os.Getenv(childFile)
	switch {
	case file == "":
		os.Exit(m.Run())
	case len(os.Args) > 1 && os.Args[1] == "child":
		time.Sleep(time.Minute)
		os.Exit(0)
	}
	child := exec.Command(os.Args[0], "child")
	if err := child.Start(); err != nil {
		os.Exit(1)
	}
	if err := errors.Join(os.WriteFile(file+".new", fmt.Appendln(nil, os.Getpid(), child.Process.Pid), 0o600), os.Rename(file+".new", file)); err != nil {
		os.Exit(1)
	}
	if os.Getenv(childStays) != "" {
		time.Sleep(time.Minute)
	}
	os.Exit(0)
}

// What a program starts ends with the connection, also if the program is gone.
func TestWindowsNothingIsLeft(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, terminal := range []bool{false, true} {
		for _, stays := range []string{"", "1"} {
			if terminal && stays == "" {
				continue // its children end with the terminal
			}
			t.Run(fmt.Sprintf("terminal %v, program stays %q", terminal, stays), func(t *testing.T) {
				file := filepath.Join(t.TempDir(), "pids")
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				ended := make(chan End, 1)
				client, _, done := direct(t, ctx, Options{
					Allow: func(context.Context, Request) (Watch, error) {
						return Watch{Ended: func(e End) { ended <- e }}, nil
					},
					Shell: "cmd.exe", Env: append(os.Environ(), childFile+"="+file, childStays+"="+stays),
				})
				s, err := client.NewSession()
				if err != nil {
					t.Fatal(err)
				}
				var out bytes.Buffer
				s.Stdout, s.Stderr = &out, &out
				if terminal {
					if err := s.RequestPty("xterm", 24, 80, nil); err != nil {
						t.Fatal(err)
					}
				}
				if err := s.Start(`"` + self + `"`); err != nil {
					t.Fatal(err)
				}
				eventually(t, "the program runs", func() bool { _, err := os.Stat(file); return err == nil })
				text, _ := os.ReadFile(file)
				var pids []uint32
				for f := range strings.FieldsSeq(string(text)) {
					n, err := strconv.ParseUint(f, 10, 32)
					if err != nil {
						t.Fatal(err)
					}
					pids = append(pids, uint32(n))
				}
				if len(pids) != 2 || !alive(t, pids[1]) {
					t.Fatalf("the child does not run: %q", text)
				}
				cancel()
				_ = returned(t, done)
				for _, pid := range pids {
					eventually(t, fmt.Sprint(pid, " ends"), func() bool { return !alive(t, pid) })
				}
				if len(ended) != 1 {
					t.Error("no end")
				}
			})
		}
	}
}
