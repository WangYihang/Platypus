package agent

import (
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/agent"
	"github.com/WangYihang/Platypus/pkg/options"
)

// serviceLogDir, in the data directory, has the logs of the Windows service.
const serviceLogDir = "logs"

// refusals are the options that whatever starts the agent again has to repeat:
// the data directory has what else the agent needs to run.
func refusals(opts *options.Options) (flags []string) {
	if opts.NoForwarding {
		flags = append(flags, "--no-forwarding")
	}
	if opts.NoRelay {
		flags = append(flags, "--no-relay")
	}
	if opts.NoDirect {
		flags = append(flags, "--no-direct")
	}
	return flags
}

// keepRefusals is the command line had of a service, with the refusals now.
// Those it had stay without now too, which kept reports: installing again must
// not lift them.
func keepRefusals(had, now []string) (args, kept []string) {
	args = slices.Clone(had)
	for _, flag := range refusals(&options.Options{NoForwarding: true, NoRelay: true, NoDirect: true}) {
		switch has, asked := slices.Contains(had, flag), slices.Contains(now, flag); {
		case has && !asked:
			kept = append(kept, flag)
		case asked && !has:
			args = append(args, flag)
		}
	}
	return args, kept
}

// withOldService adds to err that the service from before was started again,
// and the first of its servers, the one it uses.
func withOldService(err error, servers []string) error {
	end := ". "
	if strings.HasSuffix(err.Error(), ".") { // as in what Windows says
		end = " "
	}
	if len(servers) == 0 {
		return fmt.Errorf("%w%sThe service that was there was started again", err, end)
	}
	return fmt.Errorf("%w%sThe service that was there was started again and uses the address %s", err, end, servers[0])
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
