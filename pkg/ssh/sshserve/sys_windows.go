package sshserve

import (
	"cmp"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/WangYihang/Platypus/pkg/ssh/internal/job"
)

const otherShell = "cmd.exe"

// surroundings are the home, the shell and the environment for what the client
// starts. The shell is PowerShell, or cmd.exe on a system without it.
func surroundings(o Options) (home, shell string, env []string) {
	if env = o.Env; env == nil {
		env = os.Environ()
	}
	if home = o.Home; home == "" {
		home = os.Getenv("USERPROFILE")
		if me, err := user.Current(); err == nil {
			home = cmp.Or(home, me.HomeDir)
		}
		if info, err := os.Stat(home); err != nil || !info.IsDir() { //nolint:gosec // G703: only whether it is there
			home = `C:\`
		}
	}
	if shell = o.Shell; shell == "" {
		shell = otherShell
		if ps, err := exec.LookPath("powershell.exe"); err == nil {
			shell = ps
		}
	}
	return home, shell, env
}

// afterCommand makes PowerShell exit with the code of the program that the
// command ran. By itself it knows only 0 and 1.
const afterCommand = "\n$ssh_ok = $?\nif ($LASTEXITCODE) { exit $LASTEXITCODE }\nif (-not $ssh_ok) { exit 1 }"

// shellCommand is the shell, with a command or without.
func shellCommand(shell string, r Request) (*exec.Cmd, error) {
	cmd := exec.Command(shell) //nolint:gosec // G204: the shell of the caller
	if r.Kind != Command {
		return cmd, cmd.Err
	}
	switch strings.TrimSuffix(strings.ToLower(filepath.Base(shell)), ".exe") {
	case "powershell", "pwsh":
		cmd.Args = append(cmd.Args, "-NoLogo", "-NoProfile", "-ExecutionPolicy", "Bypass", "-Command", r.Text+afterCommand)
	case "cmd":
		cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: `cmd.exe /s /c "` + r.Text + `"`}
	default:
		cmd.Args = append(cmd.Args, "-c", r.Text)
	}
	return cmd, cmd.Err
}

// tree is a job object with all that the programs of a connection start, as
// Windows has no process groups. Those on a terminal have one of their own.
type tree struct{ job windows.Handle }

func newTree() (tree, error) {
	j, err := job.New()
	if err != nil {
		return tree{}, fmt.Errorf("no job object for what ssh starts: %w", err)
	}
	return tree{j}, nil
}

// end ends what is in the job, also what a program left behind.
func (t tree) end() { _ = windows.TerminateJobObject(t.job, 1) }

func (t tree) close() {
	t.end()
	_ = windows.CloseHandle(t.job)
}

// start starts cmd in the job and without a window; a service has no console. It
// does not run before it is in the job, or what it starts at once could
// stay out.
func (t tree) start(cmd *exec.Cmd) error {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.CreationFlags |= windows.CREATE_NO_WINDOW | windows.CREATE_SUSPENDED
	if err := cmd.Start(); err != nil {
		return err
	}
	var err error
	held := cmd.Process.WithHandle(func(h uintptr) { err = windows.AssignProcessToJobObject(t.job, windows.Handle(h)) })
	if err = errors.Join(held, err); err == nil {
		err = resume(uint32(cmd.Process.Pid))
	}
	if err != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return fmt.Errorf("start in a job object: %w", err)
	}
	return nil
}

// resume lets a process that was started suspended run. os/exec does not hand out
// its thread, so this looks for it.
func resume(pid uint32) error {
	all, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPTHREAD, 0)
	if err != nil {
		return err
	}
	defer func() { _ = windows.CloseHandle(all) }()
	found := false
	t := windows.ThreadEntry32{Size: uint32(unsafe.Sizeof(windows.ThreadEntry32{}))}
	for err = windows.Thread32First(all, &t); err == nil; err = windows.Thread32Next(all, &t) {
		if t.OwnerProcessID != pid {
			continue
		}
		h, err := windows.OpenThread(windows.THREAD_SUSPEND_RESUME, false, t.ThreadID)
		if err != nil {
			return err
		}
		_, err = windows.ResumeThread(h)
		_ = windows.CloseHandle(h)
		if err != nil {
			return err
		}
		found = true
	}
	if !found {
		return errors.New("the new process has no thread")
	}
	return nil
}

func hangUp(p *program) { kill(p) }

func kill(p *program) {
	if p.term != nil {
		_ = p.term.Kill()
		return
	}
	_ = p.cmd.Process.Kill()
}

func sendSignal(p *program, name string) bool {
	switch name {
	case "INT", "TERM", "KILL", "QUIT", "HUP":
		return p.cmd.Process != nil && p.cmd.Process.Kill() == nil
	}
	return false
}

// howEnded gives a code of which ssh passes on the last byte: 256 is no
// success.
func howEnded(_ *exec.Cmd, code int) End {
	if code != 0 && code&0xff == 0 {
		code = 255
	}
	return End{Code: code}
}
