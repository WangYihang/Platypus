package agent

import (
	"fmt"

	"github.com/WangYihang/Platypus/pkg/options"
)

// besideAgentOfSystem refuses the install command of a user without the rights
// to reach the agent that this host has already, of root or as the Windows
// service: it would enroll the host a second time. Who names a data directory
// wants a second agent.
func besideAgentOfSystem(opts *options.Options) error {
	if opts.Token == "" && !givesJoinKey(opts) || opts.DataDir != "" {
		return nil
	}
	who, how := agentOfSystem()
	if who == "" {
		return nil
	}
	return fmt.Errorf("this host already has an agent, %s, and this user may not change it. Nothing was changed. "+
		"%s. For a second agent on purpose, set PLATYPUS_DATA_DIR to a directory of its own", who, how)
}

func agentOfRoot(pid int) (who, how string) {
	return fmt.Sprintf("of root (pid %d)", pid), "Run a new install command as root, for example in a shell started with \"sudo -i\""
}
