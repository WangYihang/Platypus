//go:build windows

package ptyproc

import (
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/WangYihang/Platypus/internal/agent/runas"
)

// errNoConPTY is returned on Windows builds older than 10 1809 /
// Server 2019, which lack the pseudo-console API.
var errNoConPTY = errors.New("ConPTY unavailable: interactive terminals need Windows 10 1809 / Windows Server 2019 or later")

// conPTY is a child process attached to a Windows pseudo console.
//
// The child is placed in a job object that kills its process tree when
// the job is terminated or closed, so a shell's descendants do not
// outlive the session.
type conPTY struct {
	in  *os.File // our end of the console's input pipe
	out *os.File // our end of the console's output pipe
	pid int

	mu      sync.Mutex // guards the handles below; zero once released
	console windows.Handle
	process windows.Handle
	job     windows.Handle
}

// Start starts cmd attached to a new pseudo console of the given
// size, always as the agent: no call has a user on Windows. It uses cmd's resolved Path, Args, Dir and Env; cmd itself is
// never started.
func Start(cmd *exec.Cmd, _ *runas.User, cols, rows uint16) (Session, error) {
	if cmd.Err != nil {
		return nil, cmd.Err
	}
	if windows.NewLazySystemDLL("kernel32.dll").NewProc("CreatePseudoConsole").Find() != nil {
		return nil, errNoConPTY
	}

	// Two anonymous pipes: the console reads input from inR and writes
	// output to outW. We keep inW and outR.
	var inR, inW, outR, outW windows.Handle
	if err := windows.CreatePipe(&inR, &inW, nil, 0); err != nil {
		return nil, fmt.Errorf("create input pipe: %w", err)
	}
	if err := windows.CreatePipe(&outR, &outW, nil, 0); err != nil {
		closeHandles(inR, inW)
		return nil, fmt.Errorf("create output pipe: %w", err)
	}
	// The console holds its own references to inR and outW, so ours are
	// released whatever happens below.
	defer closeHandles(inR, outW)

	var console windows.Handle
	if err := windows.CreatePseudoConsole(conSize(cols, rows), inR, outW, 0, &console); err != nil {
		closeHandles(inW, outR)
		return nil, fmt.Errorf("create pseudo console: %w", err)
	}

	pi, job, err := createConsoleProcess(cmd, console)
	if err != nil {
		// Close outR first: nothing reads the output here, and
		// ClosePseudoConsole can block until that pipe is drained.
		closeHandles(outR)
		windows.ClosePseudoConsole(console)
		closeHandles(inW)
		return nil, err
	}
	return &conPTY{
		in:      os.NewFile(uintptr(inW), "conpty-in"),
		out:     os.NewFile(uintptr(outR), "conpty-out"),
		pid:     int(pi.ProcessId),
		console: console,
		process: pi.Process,
		job:     job,
	}, nil
}

// createConsoleProcess starts cmd suspended with the pseudo console
// attached, puts it in a kill-on-close job object, then resumes it.
// The job is zero when it could not be set up; Kill then falls back to
// terminating the process alone.
func createConsoleProcess(cmd *exec.Cmd, console windows.Handle) (*windows.ProcessInformation, windows.Handle, error) {
	attrs, err := windows.NewProcThreadAttributeList(1)
	if err != nil {
		return nil, 0, fmt.Errorf("attribute list: %w", err)
	}
	defer attrs.Delete()
	// The attribute value is the console handle itself, not a pointer to
	// it. Reinterpreting its bits (rather than converting the integer
	// with unsafe.Pointer(console)) keeps go vet's unsafeptr check happy.
	if err := attrs.Update(windows.PROC_THREAD_ATTRIBUTE_PSEUDOCONSOLE, *(*unsafe.Pointer)(unsafe.Pointer(&console)), unsafe.Sizeof(console)); err != nil {
		return nil, 0, fmt.Errorf("attach pseudo console: %w", err)
	}

	si := &windows.StartupInfoEx{ProcThreadAttributeList: attrs.List()}
	si.Cb = uint32(unsafe.Sizeof(*si))
	// Without STARTF_USESTDHANDLES the child inherits the agent's own
	// standard handles (redirected when it runs as a service) instead of
	// the pseudo console.
	si.Flags = windows.STARTF_USESTDHANDLES

	app, err := windows.UTF16PtrFromString(cmd.Path)
	if err != nil {
		return nil, 0, err
	}
	line := windows.ComposeCommandLine(cmd.Args)
	if cmd.SysProcAttr != nil && cmd.SysProcAttr.CmdLine != "" {
		line = cmd.SysProcAttr.CmdLine
	}
	cmdLine, err := windows.UTF16PtrFromString(line)
	if err != nil {
		return nil, 0, err
	}
	var dir *uint16
	if cmd.Dir != "" {
		if dir, err = windows.UTF16PtrFromString(cmd.Dir); err != nil {
			return nil, 0, err
		}
	}
	// cmd.Environ, not cmd.Env: Env is os.Environ() plus overrides, and
	// Windows takes the first of duplicate names, so the overrides would
	// lose. Environ drops duplicates (case-insensitively on Windows) the
	// way os/exec does, keeping the last. A nil Env inherits the agent's.
	var env *uint16
	if cmd.Env != nil {
		if env, err = envBlock(cmd.Environ()); err != nil {
			return nil, 0, err
		}
	}

	flags := uint32(windows.EXTENDED_STARTUPINFO_PRESENT | windows.CREATE_UNICODE_ENVIRONMENT | windows.CREATE_SUSPENDED)
	pi := new(windows.ProcessInformation)
	if err := windows.CreateProcess(app, cmdLine, nil, nil, false, flags, env, dir, &si.StartupInfo, pi); err != nil {
		return nil, 0, fmt.Errorf("create process: %w", err)
	}
	defer closeHandles(pi.Thread)

	job := NewJob(pi.Process, windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE)
	if _, err := windows.ResumeThread(pi.Thread); err != nil {
		if job != 0 {
			_ = windows.TerminateJobObject(job, 1)
		} else {
			_ = windows.TerminateProcess(pi.Process, 1)
		}
		closeHandles(job, pi.Process)
		return nil, 0, fmt.Errorf("resume process: %w", err)
	}
	return pi, job, nil
}

// NewJob returns a job object with these limits that holds process and
// what it starts, or zero if one cannot be set up.
func NewJob(process windows.Handle, limits uint32) windows.Handle {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return 0
	}
	info := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
	info.BasicLimitInformation.LimitFlags = limits
	if _, err := windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info))); err != nil {
		closeHandles(job)
		return 0
	}
	if err := windows.AssignProcessToJobObject(job, process); err != nil {
		closeHandles(job)
		return 0
	}
	return job
}

// envBlock encodes env as a UTF-16 environment block: each NAME=value
// NUL-terminated, then a final NUL. An empty env still needs two NULs.
func envBlock(env []string) (*uint16, error) {
	if len(env) == 0 {
		return &[]uint16{0, 0}[0], nil
	}
	var block []uint16
	for _, kv := range env {
		u, err := windows.UTF16FromString(kv) // NUL-terminated
		if err != nil {
			return nil, err
		}
		block = append(block, u...)
	}
	block = append(block, 0)
	return &block[0], nil
}

// conSize converts a terminal size to a console COORD. ConPTY rejects a
// zero dimension, so a missing one gets the usual 80x24 default.
func conSize(cols, rows uint16) windows.Coord {
	dim := func(v uint16, def int16) int16 {
		switch {
		case v == 0:
			return def
		case v > math.MaxInt16:
			return math.MaxInt16
		}
		return int16(v)
	}
	return windows.Coord{X: dim(cols, 80), Y: dim(rows, 24)}
}

func (c *conPTY) Read(b []byte) (int, error)  { return c.out.Read(b) }
func (c *conPTY) Write(b []byte) (int, error) { return c.in.Write(b) }
func (c *conPTY) Pid() int                    { return c.pid }

func (c *conPTY) Resize(cols, rows uint16) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.console == 0 {
		return os.ErrClosed
	}
	return windows.ResizePseudoConsole(c.console, conSize(cols, rows))
}

func (c *conPTY) Kill() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	switch {
	case c.job != 0:
		return windows.TerminateJobObject(c.job, 1)
	case c.process != 0:
		return windows.TerminateProcess(c.process, 1)
	}
	return os.ErrProcessDone
}

func (c *conPTY) Wait() (int32, error) {
	c.mu.Lock()
	process := c.process
	c.mu.Unlock()
	if process == 0 {
		return -1, os.ErrProcessDone
	}
	// Close never runs before Wait returns (the relay waits first), so
	// the handle stays valid for the duration of this call.
	if _, err := windows.WaitForSingleObject(process, windows.INFINITE); err != nil {
		return -1, err
	}
	var code uint32
	if err := windows.GetExitCodeProcess(process, &code); err != nil {
		return -1, err
	}
	return int32(code), nil
}

// Close closes the pseudo console, which ends the output stream so a
// pending Read returns, then releases every handle. Closing the job
// kills any process still in it.
func (c *conPTY) Close() error {
	c.mu.Lock()
	console, process, job := c.console, c.process, c.job
	c.console, c.process, c.job = 0, 0, 0
	c.mu.Unlock()
	if console == 0 {
		return nil
	}
	// ClosePseudoConsole can block until the output pipe is drained
	// (Windows 10, Server 2019/2022). Normally the reader keeps draining,
	// and out must stay open meanwhile or the shell's last output is
	// lost. If nobody reads, closing out after a timeout unblocks it.
	closed := make(chan struct{})
	go func() {
		windows.ClosePseudoConsole(console)
		close(closed)
	}()
	var outErr error
	select {
	case <-closed:
		outErr = c.out.Close()
	case <-time.After(conPTYCloseTimeout):
		outErr = c.out.Close()
		<-closed
	}
	closeHandles(process, job)
	return errors.Join(c.in.Close(), outErr)
}

// conPTYCloseTimeout bounds how long Close waits for ClosePseudoConsole
// before closing the output pipe to unblock it.
const conPTYCloseTimeout = 2 * time.Second

// closeHandles closes each non-zero handle, ignoring errors.
func closeHandles(hs ...windows.Handle) {
	for _, h := range hs {
		if h != 0 {
			_ = windows.CloseHandle(h)
		}
	}
}
