package main

import (
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"

	"github.com/WangYihang/Platypus/internal/agent"
)

// serviceLogDir, in the data directory, has the logs of the Windows service.
const serviceLogDir = "logs"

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
