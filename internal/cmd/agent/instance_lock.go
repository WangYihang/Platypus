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
	"syscall"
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
	// replaceWait is how long an agent has to end.
	replaceWait = 15 * time.Second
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
	// to is the address it should be given, "" if it is not an agent of the
	// server that the new one is for.
	to string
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
	if e.to != "" {
		return fmt.Sprintf("%s of this server already runs with the data directory %s. It is too old to take the new address %s by itself, and "+
			"something other than the install command starts it, so nothing was changed. If its service or container sets PLATYPUS_SERVER, set it to the new address there. "+
			"If not, write the address into %s. Then restart it.", who, e.dir, e.to, filepath.Join(e.dir, serverAddrFile))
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
	handedOver, err := goToAgentOfSystem(opts)
	l := newInstanceLock(logger, agent.ResolveIdentityDir(opts.DataDir))
	if err == nil && !handedOver {
		if handedOver = handKey(opts, l.dir); !handedOver {
			handedOver, err = l.acquireOrHandOver(opts)
		}
		if err == nil {
			err = lookOnlyFromInstall(opts, l.dir)
		}
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "platypus-agent: "+err.Error())
	}
	if err != nil || handedOver {
		maybeSelfDelete(slog.New(slog.DiscardHandler), opts.SelfDelete)
	}
	if err != nil {
		os.Exit(1)
	}
	if handedOver {
		os.Exit(0)
	}
	agent.RestrictState(logger, l.dir, instanceLockFile, serverAddrFile, serversFile, newServerFile, joinKeyFile, rebootCommandFile, legacyRebootCAFile, installedBinDir, sshserve.Dir, serviceLogDir, ending.StoppedFile)
	return l
}

// acquireOrHandOver takes the lock, unless an agent of the server of opts has
// it. That one is given the address, if there is one, or if it is too old for
// that, replaced.
func (l *instanceLock) acquireOrHandOver(opts *options.Options) (handedOver bool, err error) {
	o, same := forSameServer(opts, l.dir)
	if !same {
		return false, l.acquire(instanceLockWait)
	}
	err = l.acquire(0)
	dup, ok := errors.AsType[*duplicateAgentError](err)
	if !ok {
		return false, err
	}
	if serverOf(&o) == "" {
		fmt.Fprintf(os.Stderr, "platypus-agent: this host already has an agent of this server (pid %d). Nothing was changed.\n", dup.pid)
		return true, nil
	}
	taken, err := handOver(newServer{Address: serverOf(&o), TLSCAPEM: o.TLSCAPEM}, l.dir)
	if err != nil {
		return false, fmt.Errorf("give the running agent the new address: %w", err)
	}
	if taken {
		sayHandedOver(dup.pid, l.dir, serverOf(&o), given(&o))
		return true, nil
	}
	wait := time.Duration(0) // it had time to end while the address waited for it
	if replaceable(dup.pid) {
		wait = replaceWait
		fmt.Fprintf(os.Stderr, "platypus-agent: replacing the older agent (pid %d) of this server; the host keeps its record\n", dup.pid)
		if p, err := os.FindProcess(dup.pid); err == nil {
			_ = p.Signal(syscall.SIGTERM)
		}
	}
	if err = l.acquire(wait); errors.As(err, &dup) {
		dup.to = serverOf(&o)
	}
	return false, err
}
