//go:build !windows

package plugin

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

// TestStartPTY_Term: a shell gets a TERM when nobody set one, and keeps the
// one of the agent or of the request.
func TestStartPTY_Term(t *testing.T) {
	for name, tc := range map[string]struct {
		agent string
		env   []string
		want  string
	}{
		"none":              {want: "xterm-256color"},
		"from the agent":    {agent: "screen", want: "screen"},
		"empty in the call": {agent: "screen", env: []string{"TERM="}, want: "xterm-256color"},
		"from the call":     {agent: "screen", env: []string{"TERM=vt100"}, want: "vt100"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("TERM", tc.agent)
			if tc.agent == "" {
				if err := os.Unsetenv("TERM"); err != nil {
					t.Fatal(err)
				}
			}
			cmd := exec.Command("/bin/sh", "-c", `echo "term=<$TERM>"`)
			if tc.env != nil {
				cmd.Env = append(os.Environ(), tc.env...)
			}
			s := startTestPTY(t, cmd)
			_, output := drainPTY(t, s)
			if _, err := s.Wait(); err != nil {
				t.Fatal(err)
			}
			if got := output(); !strings.Contains(got, "term=<"+tc.want+">") {
				t.Errorf("shell printed %q, want TERM %q", got, tc.want)
			}
		})
	}
}

// InFront knows a terminal from its start until its end.
func TestInFront(t *testing.T) {
	s := startTestPTY(t, exec.Command("/bin/sh", "-c", "read line"))
	if _, known := InFront(s.Pid()); known {
		t.Error("known before it was noted")
	}
	noteTerminal(s)
	if front, known := InFront(s.Pid()); !known || front != s.Pid() {
		t.Errorf("%d, %v, want %d", front, known, s.Pid())
	}
	forgetTerminal(s)
	if _, known := InFront(s.Pid()); known {
		t.Error("known after its end")
	}
}
