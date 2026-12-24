package agent

import (
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"slices"
	"time"

	"github.com/WangYihang/Platypus/internal/agent"
)

// serviceLogDir, in the data directory, has the logs of the Windows service.
const serviceLogDir = "logs"

// noForwardingFlag is the one option that whatever starts the agent again has
// to repeat: the data directory has what else the agent needs to run.
const noForwardingFlag = "--no-forwarding"

// keepForwardingOff is the command line had of a service, with
// noForwardingFlag if off. The flag of a service that has it stays without
// off too, which kept reports: installing again must not lift it.
func keepForwardingOff(had []string, off bool) (args []string, kept bool) {
	if slices.Contains(had, noForwardingFlag) {
		return had, !off
	}
	if off {
		return append(slices.Clone(had), noForwardingFlag), false
	}
	return had, false
}

// retry calls f until it succeeds, for as long as within, and returns its last
// error.
func retry(within time.Duration, f func() error) error {
	for deadline := time.Now().Add(within); ; time.Sleep(200 * time.Millisecond) {
		if err := f(); err == nil || time.Now().After(deadline) {
			return err
		}
	}
}

// takeOverIdentity makes the agent of the data directory from the one of
// the data directory to, unless to has an identity already. It changes
// nothing in from. The agent of from must not run, and the returned lock
// keeps it from starting; it is nil when there is nothing at from.
func takeOverIdentity(logger *slog.Logger, from, to string) (taken bool, lock *instanceLock, err error) {
	root, err := agent.OpenStateRoot(from)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil, nil
	}
	if err != nil {
		return false, nil, err
	}
	defer func() { _ = root.Close() }()
	// Agents from before the lock file are not noticed.
	if err := agent.CheckRegular(root, instanceLockFile); err == nil {
		f, err := root.OpenFile(instanceLockFile, os.O_RDWR, 0)
		if err != nil {
			return false, nil, fmt.Errorf("lock %s: %w", from, err)
		}
		lock = &instanceLock{logger: logger, dir: from, file: f}
		if err := lock.acquire(instanceLockWait); err != nil {
			return false, nil, err
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return false, nil, err
	}
	if agent.HasPersistedIdentity(to) {
		return false, lock, nil
	}
	taken, err = agent.CopyIdentity(root, to, serverAddrFile)
	if err != nil {
		return false, lock, fmt.Errorf("take over the identity in %s: %w", from, err)
	}
	return taken, lock, nil
}
