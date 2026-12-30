package agent

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/agent"
	"github.com/WangYihang/Platypus/internal/agent/sshserve"
	"github.com/WangYihang/Platypus/pkg/options"
)

// systemAgent is an agent that this host has already: of root, or the Windows
// service.
type systemAgent struct {
	who string
	// dir is its data directory, "" if this user may not change it.
	dir string
	// how is what such a user has to do instead.
	how string
	// down is a service that does not run.
	down bool
}

// goToAgentOfSystem keeps an install command or a join key from enrolling a
// host a second time that has an agent already, in a data directory other than
// the default of this user. Who has the rights goes on in that directory: as if
// it had been named, the agent there is given the address or the key. Others are refused, and so is another server. Who
// names a data directory wants a second agent. done is true if the service was
// installed again, which is all there was to do.
func goToAgentOfSystem(opts *options.Options) (done bool, err error) {
	if opts.Token == "" && !givesJoinKey(opts) || opts.DataDir != "" {
		return false, nil
	}
	a, err := chooseAgent(opts, agentsOfSystem())
	if err != nil || a == nil {
		return false, err
	}
	if a.down {
		return true, installAgain(opts)
	}
	opts.DataDir = a.dir
	fmt.Fprintf(os.Stderr, "platypus-agent: this host already has an agent, %s, with the data directory %s\n", a.who, a.dir)
	return false, nil
}

// chooseAgent returns the one of all that opts is for, nil if there is none.
func chooseAgent(opts *options.Options, all []systemAgent) (*systemAgent, error) {
	own := agent.ResolveIdentityDir("")
	var other *systemAgent
	for i := range all {
		a := &all[i]
		if a.dir == "" {
			again := "Run a new install command"
			if givesJoinKey(opts) {
				again = "Run the same command"
			}
			return nil, fmt.Errorf("this host already has an agent, %s, and this user may not change it. Nothing was changed. "+
				"%s %s. %s", a.who, again, a.how, secondAgent)
		}
		if filepath.Clean(a.dir) == filepath.Clean(own) || sameDir(a.dir, own) || !activeKeyIs(own, activeKey(a.dir)) {
			return nil, nil // it is found there, or this user has an agent that is another host
		}
		if _, err := readJoinKey(opts, a.dir); err != nil {
			return nil, err
		}
		if mayBeFor(opts, a.dir) {
			return a, nil
		}
		other = a
	}
	if other == nil {
		return nil, nil
	}
	return nil, fmt.Errorf("this host already has an agent of another server, %s, with the data directory %s. Nothing was changed. "+
		"To move the host, remove that agent first. %s", other.who, other.dir, secondAgent)
}

const secondAgent = "For a second agent on purpose, set PLATYPUS_DATA_DIR to a directory of its own"

// mayBeFor reports whether the agent of dir belongs to the server of opts, or
// to none yet.
func mayBeFor(opts *options.Options, dir string) bool {
	id, err := agent.LoadActiveIdentity(dir)
	if err != nil {
		return true
	}
	o, _ := forSameServer(opts, dir)
	return o.ServerKey != "" && id.PinsServerKey(o.ServerKey)
}

// runsIn reports whether an agent of the system runs with the directory dir.
func runsIn(dir string) bool {
	return slices.ContainsFunc(agentsOfSystem(), func(a systemAgent) bool { return !a.down && a.dir != "" && sameDir(a.dir, dir) })
}

func hasGoodIdentity(dir string) bool {
	_, expired := agent.IdentityExpired(dir, time.Now())
	return agent.HasPersistedIdentity(dir) && !expired
}

// sameDir reports whether a and b are one existing file or directory.
func sameDir(a, b string) bool {
	x, errA := os.Stat(a)
	y, errB := os.Stat(b) //nolint:gosec // G703: the operator's own directories
	return errA == nil && errB == nil && os.SameFile(x, y)
}

// dataDirOf is the data directory of an agent with args and environ, as
// agent.ResolveIdentityDir has it, "" for the program that an agent starts for SSH.
func dataDirOf(args, environ []string) string {
	if len(args) > 1 && args[1] == sshserve.Command {
		return ""
	}
	for i, a := range args {
		if v, ok := strings.CutPrefix(a, "--data-dir="); ok {
			return v
		}
		if a == "--data-dir" && i+1 < len(args) {
			return args[i+1]
		}
	}
	value := func(name string) string {
		i := slices.IndexFunc(environ, func(kv string) bool { return strings.HasPrefix(kv, name+"=") })
		if i < 0 {
			return ""
		}
		return environ[i][len(name)+1:]
	}
	if v := value(options.EnvDataDir); v != "" {
		return v
	}
	if home := value("HOME"); home != "" {
		return filepath.Join(home, ".platypus", "agent")
	}
	return ".platypus-agent"
}
