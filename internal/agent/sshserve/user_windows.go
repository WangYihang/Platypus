package sshserve

import (
	"cmp"
	"errors"
	"os"
	"os/exec"
	"os/signal"
	"os/user"
	"regexp"
	"syscall"

	"golang.org/x/sys/windows"

	"github.com/WangYihang/Platypus/internal/agent/ptyproc"
)

// become puts this process into a job that ends with it, and so all that the
// client starts: Windows has no process groups. The agent becomes nobody else
// here (#618).
func become(ids []string) error {
	if len(ids) != 0 {
		return errors.New("the agent cannot become another user on Windows")
	}
	// Its handle stays open for as long as the process lives.
	if ptyproc.NewJob(windows.CurrentProcess(), windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE) == 0 {
		return errors.New("no job object for what ssh starts")
	}
	return nil
}

func surroundings() (name, home string, env []string) {
	home = os.Getenv("USERPROFILE")
	if me, err := user.Current(); err == nil {
		name, home = me.Username, cmp.Or(home, me.HomeDir)
	}
	return cmp.Or(name, os.Getenv("USERNAME")), cmp.Or(home, `C:\`), os.Environ()
}

const otherShell = "cmd.exe"

// shell is PowerShell, or cmd.exe on a system without it.
func shell() string {
	if ps, err := exec.LookPath("powershell.exe"); err == nil {
		return ps
	}
	return otherShell
}

// afterCommand makes PowerShell exit with the code of the program that the
// command ran. By itself it knows only 0 and 1.
const afterCommand = "\n$platypus_ok = $?\nif ($LASTEXITCODE) { exit $LASTEXITCODE }\nif (-not $platypus_ok) { exit 1 }"

// beforeCommand has Windows PowerShell talk to programs in a pipe in UTF-8.
// Without it they get ASCII, and with the code page of UTF-8 a byte-order mark
// first, so that findstr "^x" finds nothing.
const beforeCommand = "try { $OutputEncoding = [Console]::InputEncoding = New-Object Text.UTF8Encoding $false } catch {}; "

// needsBegin is a command that PowerShell takes only at the begin of the text.
var needsBegin = regexp.MustCompile(`(?i)^\s*(#|<#|(using|param|begin|process|end|dynamicparam)\b|\[\s*(System\.Management\.Automation\.)?CmdletBinding)`)

// readsCommands is a shell that reads its commands, as the script of VS Code:
// one with no command, file or option that is not known here.
var readsCommands = regexp.MustCompile(`(?i)^\s*((powershell|pwsh|cmd)(\.exe)?` +
	`(\s+-(nologo|nol|noprofile|nop|noninteractive|noni|(executionpolicy|ep|ex)\s+\w+|(command|c|file|f)\s+-))*\s*)?$`)

// shellCommand is the shell that a terminal of Platypus opens on Windows,
// PowerShell or else cmd.exe, with a command or without.
func shellCommand(command string) (*exec.Cmd, error) {
	cmd, err := shellFor(command)
	if err == nil && readsCommands.MatchString(command) {
		// It keeps the old code page: it answers in the bytes that it got, and
		// nothing could stop the byte-order marks in its pipes.
		hide(cmd)
	}
	return cmd, err
}

func shellFor(command string) (*exec.Cmd, error) {
	if ps := shell(); ps != otherShell {
		if command == "" {
			return exec.Command(ps), nil //nolint:gosec // G204: PowerShell of the system
		}
		if !needsBegin.MatchString(command) && !readsCommands.MatchString(command) {
			command = beforeCommand + command
		}
		return exec.Command(ps, "-NoLogo", "-NoProfile", "-ExecutionPolicy", "Bypass", "-Command", command+afterCommand), nil //nolint:gosec // G204: what the person may do is asked before
	}
	cmd := exec.Command(otherShell)
	if command != "" {
		cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: `cmd.exe /s /c "` + command + `"`}
	}
	return cmd, cmd.Err
}

// utf8 is the number of the code page.
const utf8 = 65001

// detach starts cmd on the console of this process, which hide gave it, with
// UTF-8 for what it reads and writes. Windows PowerShell and cmd.exe take the
// code page of their console for that, else an old one such as 437. It is set
// each time, as any program can change it. No byte is converted here. One that
// is hidden already keeps to itself.
func detach(cmd *exec.Cmd) {
	if cmd.SysProcAttr != nil && cmd.SysProcAttr.CreationFlags&windows.CREATE_NO_WINDOW != 0 {
		return
	}
	if errors.Join(windows.SetConsoleOutputCP(utf8), windows.SetConsoleCP(utf8)) != nil {
		hide(cmd) // there is no console: cmd gets one of its own, without a window
	}
}

// ignoreInterrupt: a program can send Ctrl+C to all on its console, and this
// process is on it.
func ignoreInterrupt() { signal.Notify(make(chan os.Signal, 1), os.Interrupt) }

// stopSignals are those that end the connection: here none, as the end of its
// input does.
var stopSignals []os.Signal

// hide starts cmd with a console of its own that has no window.
func hide(cmd *exec.Cmd) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.CreationFlags |= windows.CREATE_NO_WINDOW
}

func hangUp(p *program) { kill(p) }

func kill(p *program) {
	if p.pty != nil {
		_ = p.pty.Kill()
		return
	}
	_ = p.cmd.Process.Kill()
}

func sendSignal(cmd *exec.Cmd, name string) bool {
	switch name {
	case "INT", "TERM", "KILL", "QUIT", "HUP":
		return cmd.Process != nil && cmd.Process.Kill() == nil
	}
	return false
}

// howEnded gives a code of which ssh passes on the last byte: 256 is no
// success.
func howEnded(_ *exec.Cmd, code int) (exit int, signal string) {
	if code != 0 && code&0xff == 0 {
		return 255, ""
	}
	return code, ""
}
