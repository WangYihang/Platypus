package plugin

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/WangYihang/Platypus/internal/pluginbundle"
)

func sh(script string, change func(*pluginbundle.FixedCommand)) pluginbundle.FixedCommand {
	c := pluginbundle.FixedCommand{Program: []string{"/usr/bin/there-is-none", "/bin/sh"}, Args: []string{"-c", script}, TimeoutSeconds: 10, MaxOutputKB: 1}
	if change != nil {
		change(&c)
	}
	return c
}

func TestRunCommand_Surroundings(t *testing.T) {
	t.Setenv("PLATYPUS_SECRET", "hunter2")
	out, err := runCommand(context.Background(), sh(`echo "$0 $PWD"; cat; env | sort | tr '\n' ' '; ls /proc/$$/fd | tr '\n' ' '; exit 3`, nil))
	if err != nil {
		t.Fatal(err)
	}
	if out.ExitCode != 3 || !strings.HasPrefix(out.Stdout, "/bin/sh /\n") || strings.Contains(out.Stdout, "PLATYPUS") ||
		!strings.Contains(out.Stdout, "HOME=/dev/null LC_ALL=C PATH=/usr/sbin:/usr/bin:/sbin:/bin ") {
		t.Fatalf("out = %+v", out)
	}
}

func TestRunCommand_Limits(t *testing.T) {
	out, err := runCommand(context.Background(), sh("head -c 5000 /dev/zero | tr '\\0' x; echo end", nil))
	if err != nil || !out.StdoutTruncated || len(out.Stdout) != 1024 || !strings.HasSuffix(out.Stdout, "xend\n") {
		t.Fatalf("out = %+v, err = %v", out, err)
	}
	began := time.Now()
	out, err = runCommand(context.Background(), sh("sleep 30 & sleep 30", func(c *pluginbundle.FixedCommand) { c.TimeoutSeconds = 1 }))
	if err != nil || out.ExitCode == 0 || !strings.Contains(out.Stderr, "timed out") || time.Since(began) > 4*time.Second {
		t.Fatalf("out = %+v, err = %v, after %s", out, err, time.Since(began))
	}
}

func TestRunCommand_User(t *testing.T) {
	nobody := sh("id -un; id -G", func(c *pluginbundle.FixedCommand) { c.User = "nobody" })
	out, err := runCommand(context.Background(), nobody)
	if os.Geteuid() == 0 {
		if err != nil || !strings.HasPrefix(out.Stdout, "nobody\n") || strings.Contains(" "+out.Stdout[len("nobody\n"):], " 0") {
			t.Fatalf("out = %+v, err = %v", out, err)
		}
	} else if !errors.Is(err, errCannotSwitchUser) {
		t.Fatalf("err = %v", err)
	}
	if _, err := runCommand(context.Background(), sh("", func(c *pluginbundle.FixedCommand) { c.User = "no-such-user" })); !errors.Is(err, errCannotSwitchUser) {
		t.Fatalf("err = %v", err)
	}
}

func TestOpenRootOnly(t *testing.T) {
	// The folder of the test belongs to somebody else, or lies in one where
	// everybody may write.
	program := filepath.Join(t.TempDir(), "sh")
	if err := os.WriteFile(program, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]error{
		"/bin/sh": nil, "/usr/bin/../../bin/sh": nil,
		program: errUnsafeProgram, "/usr/bin": errUnsafeProgram, "/dev/null": errUnsafeProgram, "/bin/sh/x": errUnsafeProgram,
		"/usr/bin/there-is-none": unix.ENOENT,
	} {
		f, err := openRootOnly(name)
		if !errors.Is(err, want) || (err == nil) != (f != nil) {
			t.Errorf("%s: %v, want %v", name, err, want)
		}
		_ = f.Close()
	}
}

func TestOnlyRootWrites(t *testing.T) {
	for _, tc := range []struct {
		uid, mode uint32
		safe      bool
	}{
		{0, unix.S_IFREG | 0o755, true},
		{0, unix.S_IFLNK | 0o777, true},
		{0, unix.S_IFDIR | 0o755, true},
		{1, unix.S_IFREG | 0o755, false},
		{1, unix.S_IFLNK | 0o777, false},
		{0, unix.S_IFREG | 0o775, false},
		{0, unix.S_IFDIR | 0o2775, false}, // /usr/local on Debian
		{0, unix.S_IFDIR | unix.S_ISVTX | 0o777, false},
		{0, unix.S_IFREG | unix.S_ISUID | 0o755, false},
		{0, unix.S_IFREG | unix.S_ISGID | 0o755, false},
	} {
		if err := onlyRootWrites(&unix.Stat_t{Uid: tc.uid, Mode: tc.mode}); (err == nil) != tc.safe {
			t.Errorf("uid %d mode %o: %v", tc.uid, tc.mode, err)
		}
	}
}

func TestScriptInterpreter(t *testing.T) {
	for head, want := range map[string]string{
		"\x7fELF\x02":                 "",
		"#!/usr/bin/perl\nuse x;":     "/usr/bin/perl",
		"#! /usr/bin/perl \t-w -T \n": "/usr/bin/perl|-w -T",
	} {
		interpreter, arg, err := scriptInterpreter([]byte(head))
		if got := strings.Join(append([]string{interpreter}, arg...), "|"); err != nil || got != want {
			t.Errorf("%q: %q, %v", head, got, err)
		}
	}
	for _, head := range []string{"", "echo\n", "#!/usr/bin/env perl\n", "#!perl\n", "#!\n", "#!/usr/bin/perl"} {
		if _, _, err := scriptInterpreter([]byte(head)); !errors.Is(err, errUnsafeProgram) {
			t.Errorf("%q: %v", head, err)
		}
	}
}

// ldd is a script of root on every system with glibc.
func TestRunCommand_Script(t *testing.T) {
	const script = "/usr/bin/ldd"
	head, err := os.ReadFile(script)
	if err != nil || !strings.HasPrefix(string(head), "#!") {
		t.Skip("no script to start here")
	}
	out, err := runCommand(context.Background(), pluginbundle.FixedCommand{Program: []string{script}, Args: []string{"--version"}, TimeoutSeconds: 10, MaxOutputKB: 4})
	if err != nil || out.ExitCode != 0 || !strings.HasPrefix(out.Stdout, "ldd ") {
		t.Fatalf("out = %+v, err = %v", out, err)
	}
}

func TestCommand_NeedsTheGrantAndTheName(t *testing.T) {
	hello := sh("echo hello", nil)
	hello.Name = "hello"
	pctx := &pluginCtx{manifest: &pluginbundle.Manifest{Capabilities: pluginbundle.ManifestCapabilities{Commands: pluginbundle.CapCommandsSpec{hello}}},
		granted: map[pluginbundle.CapabilityID]bool{pluginbundle.CapExec: true}}
	if e := pctx.command(context.Background(), "hello"); e.Ok || !strings.HasPrefix(e.Error, "capability_denied") {
		t.Fatalf("with exec only: %+v", e)
	}
	pctx.granted[pluginbundle.CapCommands] = true
	if e := pctx.command(context.Background(), "/bin/sh"); e.Ok || !strings.HasPrefix(e.Error, "capability_denied") {
		t.Fatalf("another name: %+v", e)
	}
	var out execResponse
	if e := pctx.command(context.Background(), "hello"); !e.Ok || json.Unmarshal(e.Data, &out) != nil || out.Stdout != "hello\n" {
		t.Fatalf("answer = %+v", e)
	}
}
