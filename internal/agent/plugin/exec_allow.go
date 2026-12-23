package plugin

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// errCommandNotAllowed is wrapped by allowedProgram's refusals.
var errCommandNotAllowed = errors.New("command_not_in_allowlist")

// allowedProgram checks command against the entries of exec.commands or
// process.commands and returns the program to run:
//
//   - "*" allows anything and an entry equal to command allows it; both
//     return command as it is.
//   - A glob entry (`/usr/bin/*`, `/opt/tool/**`) describes a place, so
//     command must be a clean absolute path that matches, and what it
//     resolves to must be in the allowlist too. The resolved path is
//     returned, so that is what runs.
//
// The caller keeps command as argv[0]: programs such as busybox pick
// their function by it.
func allowedProgram(allowlist []string, command string) (string, error) {
	for _, entry := range allowlist {
		if entry == "*" || entry == command {
			return command, nil
		}
	}
	refused := fmt.Errorf("%w: %s", errCommandNotAllowed, command)
	if !plainAbsPath(command) || !matchAny(allowlist, command, '/') {
		return "", refused
	}
	// LookPath also adds the extension on Windows.
	found, err := exec.LookPath(command)
	if err != nil {
		return "", err
	}
	program, err := realPath(found)
	if err != nil {
		return "", err
	}
	if matchAny(allowlist, program, '/') {
		return program, nil
	}
	// The entry's own directory may be a link (/bin on most Linux
	// distributions), so compare with where that leads as well.
	for _, entry := range allowlist {
		if resolved, ok := resolveGlobDir(entry); ok && matchGlob(resolved, program, '/') {
			return program, nil
		}
	}
	return "", refused
}

// plainAbsPath reports whether p is absolute and names each component
// literally.
func plainAbsPath(p string) bool {
	if !filepath.IsAbs(p) || filepath.Clean(p) != p {
		return false
	}
	if runtime.GOOS == "windows" {
		// Windows ignores dots and spaces at the end of a component.
		for part := range strings.SplitSeq(p, `\`) {
			if part != strings.TrimRight(part, ". ") {
				return false
			}
		}
	}
	return true
}

// realPath follows every link in p, and on Windows every junction.
func realPath(p string) (string, error) {
	resolved, err := filepath.EvalSymlinks(p)
	if err != nil {
		return "", err
	}
	if final, ok := finalForm(resolved); ok {
		return final, nil
	}
	return resolved, nil
}

// resolveGlobDir resolves the directory before the first component of a
// glob that has a metacharacter.
func resolveGlobDir(glob string) (string, bool) {
	meta := strings.IndexAny(glob, "*?")
	if meta < 0 {
		return "", false
	}
	sep := meta - 1
	for sep >= 0 && !os.IsPathSeparator(glob[sep]) {
		sep--
	}
	if sep < 0 {
		return "", false
	}
	dir, err := realPath(glob[:sep+1])
	if err != nil || hasGlobMeta(dir) {
		return "", false
	}
	return strings.TrimRight(dir, string(filepath.Separator)) + glob[sep:], true
}
