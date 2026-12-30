//go:build !windows

package plugin

import (
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strconv"
	"syscall"
)

// brewOwnerAdjust applies the brew-as-owner rule to cmd before it starts. When
// a root agent runs Homebrew's brew and brew (or its directory) belongs to a
// non-root user, cmd is set to run as that user, in the fixed short environment
// with that user's HOME and cwd /; handled is then true and the caller leaves
// the environment and directory alone. refuse is true when brew must not run
// (owner unknown or a system account) and the caller reports it. On every other
// command, and when the agent is not root, both are false and nothing changes.
// Overridable in tests so the owner lookup and the process start can be
// replaced without a Mac or a real brew on disk.
var (
	brewEUID       = os.Geteuid
	brewStatOwner  = statOwnerUID
	brewLookupUser = lookupOwner
)

func (pctx *pluginCtx) brewOwnerAdjust(cmd *exec.Cmd, program string) (handled, refuse bool) {
	run, refuse := brewDrop(program, brewEUID(), brewStatOwner, brewLookupUser)
	if refuse {
		return false, true
	}
	if run == nil {
		return false, false
	}
	cmd.Dir = "/"
	cmd.Env = brewEnv(run.home)
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.Credential = &syscall.Credential{Uid: run.uid, Gid: run.gid, Groups: run.groups}
	return true, false
}

// statOwnerUID reads the owning uid of a path with symlinks resolved, so the
// owner is read from the real brew and not from a link an attacker could aim.
func statOwnerUID(p string) (uint32, bool) {
	real := p
	if r, err := filepath.EvalSymlinks(p); err == nil {
		real = r
	}
	fi, err := os.Stat(real)
	if err != nil {
		return 0, false
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, false
	}
	return st.Uid, true
}

// lookupOwner resolves an owner uid to its primary gid, its groups and its home.
func lookupOwner(uid uint32) (ownerRun, bool) {
	u, err := user.LookupId(strconv.FormatUint(uint64(uid), 10))
	if err != nil {
		return ownerRun{}, false
	}
	gid, err := strconv.ParseUint(u.Gid, 10, 32)
	if err != nil {
		return ownerRun{}, false
	}
	gids, err := u.GroupIds()
	if err != nil {
		return ownerRun{}, false
	}
	run := ownerRun{uid: uid, gid: uint32(gid), home: u.HomeDir}
	for _, g := range gids {
		if id, err := strconv.ParseUint(g, 10, 32); err == nil {
			run.groups = append(run.groups, uint32(id))
		}
	}
	return run, true
}
