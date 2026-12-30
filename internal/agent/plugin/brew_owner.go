package plugin

import (
	"path"
	"strings"
)

// Homebrew's brew refuses to run as root. So when a root agent runs it, brew is
// run as the user that owns it — which is how the macOS package readers work at
// all on a host whose agent runs as root (brew would otherwise exit, and the
// package list was empty). This is the portable decision; the per-platform file
// (host_exec_owner_*.go) reads the owner and sets the process credential.

// brewPrograms are the two absolute paths Homebrew installs brew at: Apple
// Silicon first, then Intel.
var brewPrograms = map[string]bool{
	"/opt/homebrew/bin/brew": true,
	"/usr/local/bin/brew":    true,
}

func isBrewProgram(p string) bool { return brewPrograms[p] }

// minOwnerUID is the lowest uid brew may be dropped to. Below it are macOS
// system accounts, never a person's Homebrew install; dropping to one of those
// is refused rather than guessed at.
const minOwnerUID = 500

// ownerRun is the identity a dropped command runs as: the owner's uid, primary
// gid, that user's groups and that user's home.
type ownerRun struct {
	uid, gid uint32
	groups   []uint32
	home     string
}

// brewDrop decides how a root agent should run brew. euid is the agent's
// effective uid. ownerUID reads the owning uid of a path, symlinks resolved
// (ok is false when it cannot be read); lookup resolves an owner uid to its
// gid, groups and home (ok is false when there is no such user). It returns:
//
//   - run != nil: run brew as that user (brew, or its directory, is theirs).
//   - refuse == true: do not run brew at all — the owner is a system account
//     under uid 500, or cannot be looked up — and the reader reports "unknown".
//   - both zero: run brew as the agent — it and its directory are root's, the
//     agent is not root, or the program is not brew.
func brewDrop(program string, euid int,
	ownerUID func(string) (uint32, bool),
	lookup func(uint32) (ownerRun, bool),
) (run *ownerRun, refuse bool) {
	if euid != 0 || !isBrewProgram(program) {
		return nil, false
	}
	owner, ok := nonRootOwner(program, ownerUID)
	if !ok {
		return nil, false // brew and its directory are root's: run as the agent
	}
	if owner < minOwnerUID {
		return nil, true // a system account: do not run, report unknown
	}
	r, ok := lookup(owner)
	if !ok {
		return nil, true // owner cannot be looked up: report unknown
	}
	return &r, false
}

// nonRootOwner returns the first non-root owner of brew itself or, failing that,
// of its directory. ok is false when both are root's or neither can be read.
func nonRootOwner(program string, ownerUID func(string) (uint32, bool)) (uint32, bool) {
	for _, p := range []string{program, path.Dir(program)} {
		if uid, ok := ownerUID(p); ok && uid != 0 {
			return uid, true
		}
	}
	return 0, false
}

// brewEnv is the fixed short environment for brew: the agent's command
// environment with the owner's HOME, which brew needs for its caches and
// configuration (a root agent's HOME would be unwritable by the dropped user).
func brewEnv(home string) []string {
	env := make([]string, 0, len(commandEnv))
	for _, e := range commandEnv {
		if !strings.HasPrefix(e, "HOME=") {
			env = append(env, e)
		}
	}
	return append(env, "HOME="+home)
}
