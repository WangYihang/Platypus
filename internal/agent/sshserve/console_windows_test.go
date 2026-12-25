package sshserve

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"testing"
)

const consoleTest = "PLATYPUS_TEST_CONSOLE"

// What is not ASCII is UTF-8 in and out of a command without a terminal, bytes
// stay as they are, and so does the exit code.
func TestUTF8(t *testing.T) {
	if os.Getenv(consoleTest) == "bytes" { // a program that says what it gets
		in, _ := io.ReadAll(os.Stdin)
		_, _ = fmt.Printf("%x", in)
		os.Exit(3)
	}
	if os.Getenv(consoleTest) == "" {
		// Once more with a hidden console, as the agent starts a session.
		cmd := exec.Command(os.Args[0], "-test.v", "-test.run", "^TestUTF8$")
		cmd.Env = append(os.Environ(), consoleTest+"=1")
		hide(cmd)
		out, err := cmd.CombinedOutput()
		t.Logf("%s", out)
		if err != nil {
			t.Fatal(err)
		}
		return
	}
	run := func(cmd *exec.Cmd, in io.Reader) (string, int) {
		t.Helper()
		detach(cmd)
		var out bytes.Buffer
		cmd.Stdin, cmd.Stdout, cmd.Stderr = in, &out, &out
		_ = cmd.Run()
		if cmd.ProcessState == nil {
			t.Fatal("it did not start")
		}
		return out.String(), cmd.ProcessState.ExitCode()
	}
	const text = "你好 世界 äöü"
	raw := string([]byte{0, 0xff, 0xfe, 0x80, '\r', '\n', 0xe4, 0x1a, 'x'})
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	file := t.TempDir() + `\raw`
	if err := os.WriteFile(file, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		command, in, out string
		code             int
		begins           bool // more follows out
	}{
		"output":     {command: `Write-Output "` + text + `"; exit 7`, out: text + "\r\n", code: 7},
		"error":      {command: `[Console]::Error.Write("` + text + `")`, out: text},
		"input":      {command: `$input | % { "<$_>" }`, in: text + "\n", out: "<" + text + ">\r\n"},
		"a program":  {command: `cmd /c "echo ` + text + `& exit 5"`, out: text + "\r\n", code: 5},
		"bytes":      {command: `cmd /c "type ` + file + `"`, out: raw},
		"a pipe":     {command: `"x" | findstr /r "^x"`, out: "x\r\n"},
		"pipe bytes": {command: `$env:` + consoleTest + `="bytes"; "你ä" | & "` + self + `" "-test.run" "^TestUTF8$"`, out: "e4bda0c3a40d0a", code: 3},
		"param":      {command: `param($x) "<$x>"`, out: "<>\r\n"},
		"no value":   {command: `$LASTEXITCODE; $Error.Count; 1 / 0`, out: "0\r\n", code: 1, begins: true},
	} {
		cmd, err := shellCommand(c.command)
		if err != nil {
			t.Fatal(err)
		}
		if out, code := run(cmd, strings.NewReader(c.in)); (out != c.out && (!c.begins || !strings.HasPrefix(out, c.out))) || code != c.code {
			t.Errorf("%s: %q, exit code %d, want %q, %d", name, out, code, c.out, c.code)
		}
	}
	cmd := exec.Command(otherShell, "/c", "echo "+text)
	if out, _ := run(cmd, nil); !strings.Contains(out, text) {
		t.Errorf("cmd: %q", out)
	}
	for _, shell := range []string{"", "powershell", "powershell -NoProfile -Command -", "powershell.exe -NoLogo"} {
		cmd, err := shellCommand(shell)
		if err != nil {
			t.Fatal(err)
		}
		in := "Write-Output \"" + text + "\"\n\"x\" | findstr /r \"^x\"\n\"findstr $LASTEXITCODE\"\nexit 6\n"
		// A shell can echo its commands: there a quote follows the text.
		if out, code := run(cmd, strings.NewReader(in)); !strings.Contains(out, text+"\r\n") || !strings.Contains(out, "findstr 0") || code != 6 {
			t.Errorf("%q reads its commands: %q, exit code %d", shell, out, code)
		}
	}
}
