package agent

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/agent"
	"github.com/WangYihang/Platypus/internal/agent/ending"
	"github.com/WangYihang/Platypus/internal/agent/sshserve"
	"github.com/WangYihang/Platypus/pkg/options"
)

const (
	// instanceLockFile, in the identity dir, is locked by the agent
	// running with that dir and holds its pid. It is never removed: a
	// lock on a deleted file would not exclude anyone.
	instanceLockFile = ending.LockFile
	// instanceLockWait covers a supervised restart whose old process is
	// still exiting.
	instanceLockWait = 5 * time.Second
	instanceLockPoll = 100 * time.Millisecond
)

// errLockHeld is lockFile's answer when another process has the lock;
// any other error means that the lock could not be tried at all.
var errLockHeld = errors.New("locked by another process")

// instanceLock keeps a second agent from running with the same identity
// dir: two agents with one identity displace each other's link for ever.
// The kernel frees the lock when the process ends, however it ends, and
// on the re-exec after a self-upgrade, which takes it again.
type instanceLock struct {
	logger *slog.Logger
	dir    string
	// file stays open while the lock is not held: legacyAgentPID tells
	// an agent that knows the lock by it.
	file *os.File
	held bool
}

func newInstanceLock(logger *slog.Logger, identityDir string) *instanceLock {
	return &instanceLock{logger: logger, dir: identityDir}
}

// duplicateAgentError refuses to start beside a running agent.
type duplicateAgentError struct {
	dir string
	pid int // 0 when unknown
}

func (e *duplicateAgentError) Error() string {
	who, stop := "another agent", "stop it"
	if e.pid > 0 {
		who = fmt.Sprintf("another agent (pid %d)", e.pid)
		kill := fmt.Sprintf("kill %d", e.pid)
		if runtime.GOOS == "windows" {
			kill = fmt.Sprintf("taskkill /F /PID %d", e.pid)
		}
		stop = fmt.Sprintf("stop pid %d (%s, or stop its service)", e.pid, kill)
	}
	return fmt.Sprintf("%s already runs with the data directory %s, so this one did not start and changed nothing. "+
		"To replace the running agent, %s and start this one again. To upgrade it, use the web UI. "+
		"To run a second agent on purpose, for another server say, give it its own --data-dir.", who, e.dir, stop)
}

// acquire takes the lock, trying for up to wait. It fails only with a
// *duplicateAgentError. A file system that cannot lock is logged and
// the agent goes on without the lock.
func (l *instanceLock) acquire(wait time.Duration) error {
	if l.held {
		return nil
	}
	for deadline := time.Now().Add(wait); ; time.Sleep(instanceLockPoll) {
		pid, busy := l.try()
		if !busy {
			return nil
		}
		if !time.Now().Before(deadline) {
			l.release()
			return &duplicateAgentError{dir: l.dir, pid: pid}
		}
	}
}

// try takes the lock unless another agent runs with the directory, whose
// pid it returns (0 when unknown).
func (l *instanceLock) try() (pid int, busy bool) {
	if !l.held {
		err := l.open()
		if err == nil {
			err = lockFile(l.file)
		}
		switch {
		case errors.Is(err, errLockHeld):
			return readPID(l.file), true
		case err != nil:
			l.logger.Warn("cannot lock the data directory; a second agent started with it may go unnoticed",
				slog.String("dir", l.dir), slog.String("error", err.Error()))
		default:
			// The pid is for the message of a refused agent only.
			if err := l.file.Truncate(0); err == nil {
				_, _ = l.file.WriteAt([]byte(strconv.Itoa(os.Getpid())+"\n"), 0)
			}
		}
		l.held = true // or as good as it gets
	}
	// An agent whose certificate has expired holds no link and is there
	// to be replaced (see expiryGuard).
	if _, expired := agent.IdentityExpired(l.dir, time.Now()); expired {
		return 0, false
	}
	pid = legacyAgentPID(l.dir)
	return pid, pid != 0
}

func (l *instanceLock) open() error {
	if l.file != nil {
		return nil
	}
	if err := os.MkdirAll(l.dir, 0o700); err != nil { //nolint:gosec // G703: the operator's own data dir
		return err
	}
	f, err := os.OpenFile(filepath.Join(l.dir, instanceLockFile), os.O_CREATE|os.O_RDWR, 0o600) //nolint:gosec // G703: the operator's own data dir
	if err != nil {
		return err
	}
	l.file = f
	return nil
}

// release frees the lock (closing the file does) and keeps the file open.
// A nil lock has none.
func (l *instanceLock) release() {
	if l == nil {
		return
	}
	if l.file != nil {
		_ = l.file.Close()
		l.file = nil
		_ = l.open()
	}
	l.held = false
}

// close frees the lock for good, and the file with it.
func (l *instanceLock) close() {
	if l.file != nil {
		_ = l.file.Close()
		l.file = nil
	}
}

// info is the lock file, nil without one.
func (l *instanceLock) info() os.FileInfo {
	if l.file == nil {
		return nil
	}
	fi, _ := l.file.Stat()
	return fi
}

func readPID(f io.ReaderAt) int {
	buf := make([]byte, 20)
	n, _ := f.ReadAt(buf, 0)
	pid, _ := strconv.Atoi(strings.TrimSpace(string(buf[:n])))
	return pid
}

// lockInstance takes the lock for this process, or says why not and ends
// it, before it used its install token or changed anything but its own
// temporary binary.
func lockInstance(logger *slog.Logger, opts *options.Options) *instanceLock {
	l := newInstanceLock(logger, agent.ResolveIdentityDir(opts.DataDir))
	if err := l.acquire(instanceLockWait); err != nil {
		fmt.Fprintln(os.Stderr, "platypus-agent: "+err.Error())
		maybeSelfDelete(slog.New(slog.DiscardHandler), opts.SelfDelete)
		os.Exit(1)
	}
	agent.RestrictState(logger, l.dir, instanceLockFile, serverAddrFile, rebootCommandFile, legacyRebootCAFile, installedBinDir, sshserve.Dir, serviceLogDir, ending.StoppedFile)
	return l
}
