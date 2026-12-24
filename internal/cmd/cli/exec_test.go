package cli

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	platypus "github.com/WangYihang/Platypus/sdk/go/v2"
)

func TestConfirm(t *testing.T) {
	for in, want := range map[string]bool{"y\n": true, "Yes\n": true, "\n": false, "n\n": false, "": false} {
		var asked bytes.Buffer
		rc := &runContext{Context: t.Context(), in: strings.NewReader(in), errOut: &asked, terminal: true}
		if err := rc.confirm("Run on 12 hosts: reboot?"); (err == nil) != want || !strings.Contains(asked.String(), "12 hosts") {
			t.Errorf("%q: %v, %s", in, err, asked.String())
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	rc := &runContext{Context: ctx, in: blocked{}, errOut: &bytes.Buffer{}, terminal: true}
	if err := rc.confirm("Go?"); !errors.Is(err, context.Canceled) {
		t.Errorf("Ctrl+C: %v", err)
	}
}

// blocked is a terminal at which nobody types.
type blocked struct{}

func (blocked) Read([]byte) (int, error) { select {} }

func TestExitOf(t *testing.T) {
	for code, want := range map[int]int{0: 0, 7: 7, -1: 255, 256: 255, 257: 1} {
		if got := exitOf(code); got != want {
			t.Errorf("%d = %d, want %d", code, got, want)
		}
	}
}

func TestShowResult(t *testing.T) {
	for _, c := range []struct {
		r           platypus.Result
		out, errOut string
	}{
		{platypus.Result{State: "succeeded", Stdout: "a\nb"}, "h | a\nh | b\n", ""},
		{platypus.Result{State: "failed", ExitCode: 2, Stderr: "no\n"}, "", "h | no\nh | exit code 2\n"},
		{platypus.Result{State: "failed", Error: "no such file"}, "", "h | no such file\n"},
		{platypus.Result{State: "offline"}, "", "h | offline, nothing was sent\n"},
		{platypus.Result{State: "unknown"}, "", "h | unknown: it may have run\n"},
		{platypus.Result{State: "succeeded", Stdout: "x\n", Truncated: true}, "h | x\n", "h | the output was longer\n"},
	} {
		var out, errOut bytes.Buffer
		c.r.Host = "h"
		(&runContext{out: &out, errOut: &errOut}).showResult(&c.r)
		if out.String() != c.out || errOut.String() != c.errOut {
			t.Errorf("%+v: %q, %q", c.r, out.String(), errOut.String())
		}
	}
}

// The server cannot stop a command, so the user has to know that it goes on.
func TestServerExecInterrupted(t *testing.T) {
	s := useServer(t)
	s.signIn(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	time.AfterFunc(time.Second, cancel)
	var errOut bytes.Buffer
	code := run(&runContext{Context: ctx, in: strings.NewReader(""), out: io.Discard, errOut: &errOut}, []string{"exec", s.host.Name, "--", "sleep", "3"})
	if code != exitInterrupted || !strings.Contains(errOut.String(), "may go on") {
		t.Errorf("exit code %d, %s", code, errOut.String())
	}
}
