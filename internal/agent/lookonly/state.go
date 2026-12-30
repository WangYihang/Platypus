// Package lookonly stores, reads and enforces the host's "look only" mark
// (docs/design/look-only.md). Whoever runs the host sets it, on the host. The
// agent then answers what looks and refuses all that runs, writes, connects or
// installs. The server cannot change it, because under it the agent refuses
// every write.
//
// The mark is a file in the agent's data directory that only root (on Windows:
// administrators and SYSTEM) can write. It is read on every start, so a
// restart, an upgrade or a new install command keeps it. There is no
// command-line option for it, on purpose: a flag would have to be repeated
// wherever the agent starts and would be forgotten once.
package lookonly

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"
)

// FileName is the mark's file, in the agent's data (identity) directory.
const FileName = "look-only"

// State is the mark as read from disk.
type State struct {
	// Set is whether the host is look only.
	Set bool
	// Since is when it was set, zero when that is not known (the file is there
	// but could not be read, or holds no valid time).
	Since time.Time
	// Env records that the mark was written from the install-time variable
	// PLATYPUS_LOOK_ONLY, not from `look-only on`. It is re-derived at every
	// start (set when the variable is present, cleared when it is gone), so it
	// tells `look-only off` whether the variable would turn the mode on again
	// at the next start and thus whether lifting the mark would stick. Unknown
	// (false) when the file is there but its body cannot be read.
	Env bool
}

// Path is where the mark lives under identityDir.
func Path(identityDir string) string { return filepath.Join(identityDir, FileName) }

// Read reports the mark under identityDir. It never turns a read failure into
// "off": a file that is there but cannot be read counts as set, so that a
// wrong permission or a transient error cannot silently lift the option.
// Only a file that is plainly absent reads as off.
func Read(identityDir string) State {
	p := Path(identityDir)
	info, err := os.Stat(p)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return State{} // absent → off
	case err != nil:
		return State{Set: true} // there but cannot be told apart → fail closed
	case info.IsDir():
		return State{Set: true} // something odd in its place → fail closed
	}
	body, err := os.ReadFile(p)
	if err != nil {
		return State{Set: true} // there but unreadable → set, since unknown
	}
	s := State{Set: true}
	for _, line := range strings.Split(string(body), "\n") {
		line = strings.TrimSpace(line)
		switch {
		case line == sourceEnvLine:
			s.Env = true
		case line != "" && s.Since.IsZero():
			if t, perr := time.Parse(time.RFC3339, line); perr == nil {
				s.Since = t
			}
		}
	}
	return s
}

// sourceEnvLine marks, in the mark file, that the variable set it.
const sourceEnvLine = "source=env"

// Enable writes the mark under identityDir, recording since as the time it was
// set and byEnv whether the install-time variable set it. The file is created
// root-only (0600); the agent runs as root, so only root can later remove or
// change it. Enabling an already-set mark rewrites it.
func Enable(identityDir string, since time.Time, byEnv bool) error {
	if err := os.MkdirAll(identityDir, 0o700); err != nil {
		return err
	}
	body := since.UTC().Format(time.RFC3339) + "\n"
	if byEnv {
		body += sourceEnvLine + "\n"
	}
	return writeFileAtomic0600(Path(identityDir), []byte(body))
}

// Disable removes the mark under identityDir. A mark that is already absent is
// not an error.
func Disable(identityDir string) error {
	if err := os.Remove(Path(identityDir)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// writeFileAtomic0600 writes body to path through a temporary file in the same
// directory and a rename, so a reader never sees a half-written mark. The file
// is 0600 (root-only, as the agent runs as root).
func writeFileAtomic0600(path string, body []byte) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, "."+FileName+".*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer func() { _ = os.Remove(tmpName) }() // no-op after a successful rename
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(body); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, path)
}

// active is the process-wide mark. The agent sets it once at startup from the
// file and the install-time environment, and every request gate and the
// advertisement read it. It does not change while the agent runs: on and off
// restart the agent, so the new state is read afresh.
var active atomic.Bool

// SetActive records whether this agent is look only. The agent calls it once
// at startup.
func SetActive(on bool) { active.Store(on) }

// Active reports whether this agent is look only.
func Active() bool { return active.Load() }
