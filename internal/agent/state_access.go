package agent

import (
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
)

// Off Windows the modes the agent creates its files with keep others out.
// Windows ignores them: there a file takes the access of its directory,
// so the agent restricts its own to SYSTEM, the administrators and the
// user it runs as.

// ownStateNames are the entries of the state root this package and the
// plugin runtime write; see also IdentitySubdir.
var ownStateNames = []string{activeFile, "plugins", keyFileName, crtFileName, caFileName, serverKeysFileName, tlsCAFileName}

var fingerprintName = regexp.MustCompile(`^[0-9a-f]{16}$`)

// foreignState are the entries of root that are not the agent's. more
// names the agent's entries that others than this package write.
func foreignState(root string, more []string) (own, foreign []string, err error) {
	entries, err := os.ReadDir(root)
	for _, e := range entries {
		name := strings.TrimSuffix(e.Name(), ".tmp")
		if fingerprintName.MatchString(name) || slices.Contains(ownStateNames, name) || slices.Contains(more, name) {
			own = append(own, e.Name())
		} else {
			foreign = append(foreign, e.Name())
		}
	}
	return own, foreign, err
}

// RestrictState lets nobody but SYSTEM, the administrators and the
// agent's user at the state root. A directory that holds other files too
// keeps its access, and only the agent's entries are restricted. What
// cannot be set is logged: the agent runs all the same.
func RestrictState(logger *slog.Logger, root string, more ...string) {
	if runtime.GOOS != "windows" {
		return
	}
	paths := []string{root}
	own, foreign, err := foreignState(root, more)
	if len(foreign) > 0 {
		logger.Warn("the data directory holds other files too: only the agent's own are restricted to its user and the administrators",
			slog.String("dir", root), slog.String("other", foreign[0]))
		paths = paths[:0]
		for _, name := range own {
			paths = append(paths, filepath.Join(root, name))
		}
	}
	for _, p := range paths {
		if err == nil {
			err = restrictTree(p)
		}
	}
	if err != nil {
		logger.Warn("cannot restrict the data directory to the agent's user and the administrators",
			slog.String("dir", root), slog.String("error", err.Error()))
	}
}
