package agent

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/WangYihang/Platypus/internal/agent"
)

// lookOnlyDir is the data directory whose mark is meant: the named one, that of
// this user if it has an agent, or else that of the agent of the system. The
// Windows service has its own, and sudo may keep the HOME of who calls it.
func lookOnlyDir(dataDir string, ofSystem func() []systemAgent) (string, error) {
	own := agent.ResolveIdentityDir(dataDir)
	if dataDir != "" || agent.HasPersistedIdentity(own) {
		return own, nil
	}
	all := ofSystem()
	if len(all) == 0 {
		return own, nil
	}
	if a := all[0]; a.dir == "" {
		return "", fmt.Errorf("the agent of this host is %s, and this user may not change it. Run the same command %s", a.who, a.how)
	}
	if len(all) > 1 {
		return "", errors.New("this host has more than one agent. Name the data directory of the one you mean with --data-dir")
	}
	return all[0].dir, nil
}

// restartRunningAgent makes a running agent with this data directory re-read
// the mark, by signalling it to restart in place. If none is running, or it
// cannot be restarted (another platform, or no permission), nothing is
// restarted, and this says so.
func restartRunningAgent(identityDir string) {
	pid, err := runningAgent(identityDir)
	switch {
	case err == nil && pid == 0:
		fmt.Println("No agent runs with the data directory " + identityDir + ", so nothing was restarted. The change takes effect when the agent starts.")
		return
	case err == nil:
		err = signalAgentRestart(pid)
	}
	if err != nil {
		fmt.Printf("The running agent was not restarted: %v. Restart it yourself: the change takes effect then.\n", err)
		return
	}
	fmt.Printf("Restarting the running agent (pid %d); open terminals, commands and forwarded ports end.\n", pid)
}

// runningAgent is the pid of the agent that runs with identityDir, 0 if none
// does. It is the one that holds the lock, or one in the process list if it is
// older than the lock. It fails if one holds it that is not known for sure: a
// signal to another process could end that.
func runningAgent(identityDir string) (int, error) {
	f, err := os.OpenFile(filepath.Join(identityDir, instanceLockFile), os.O_RDWR, 0) //nolint:gosec // G304: the operator's own data dir
	if errors.Is(err, os.ErrPermission) {
		return 0, err
	}
	if err == nil {
		defer func() { _ = f.Close() }() // frees the lock, if it was taken
		if errors.Is(lockFile(f), errLockHeld) {
			pid := readPID(f)
			if pid <= 0 || !sameDir(dirOfAgent(pid), identityDir) {
				return 0, errors.New("it is not known which process it is")
			}
			return pid, nil
		}
	}
	return legacyAgentPID(identityDir), nil
}
