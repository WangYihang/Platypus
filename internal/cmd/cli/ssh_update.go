package cli

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/user"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// updateSSH brings what setup wrote in an older version into the form of this
// one. It is part of every command, and never stops one.
func updateSSH(errOut io.Writer, args []string) {
	if len(args) > 0 && args[0] == completeCommand || len(args) > 1 && args[0] == "ssh" && args[1] == "setup" {
		return
	}
	dir := loginHome()
	if dir == "" {
		return
	}
	changed, err := updateSSHFile(filepath.Join(dir, ".ssh", sshOwnFile))
	switch {
	case err != nil && (len(args) < 2 || args[0] != "ssh" || args[1] != "proxy"): // not in each connection
		_, _ = fmt.Fprintln(errOut, "platypus-cli: ~/.ssh/"+sshOwnFile+" has hosts from an older version: run platypus-cli ssh setup again, for each of its projects")
	case err == nil && changed:
		_, _ = fmt.Fprintln(errOut, "platypus-cli: brought ~/.ssh/"+sshOwnFile+" into the form of this version")
	}
}

// loginHome is the home of the user of this process, or "" if the environment
// names another one, as sudo can: the files there are not ours to change.
func loginHome() string {
	me, err := user.Current()
	if err != nil {
		return ""
	}
	named, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	a, errA := os.Stat(me.HomeDir)
	b, errB := os.Stat(named)
	if errA != nil || errB != nil || !os.SameFile(a, b) {
		return ""
	}
	return named
}

// oldSSHUser ends the command of older versions.
const oldSSHUser = " --user=%r %n\n"

// oldSSHSection is a section exactly as they wrote it.
var oldSSHSection = regexp.MustCompile(`(?m)^` + sshSection + `([^\n]+)\nHost ([A-Za-z0-9][A-Za-z0-9._-]*(?: [A-Za-z0-9][A-Za-z0-9._-]*)*)\n` +
	`  User ` + sshRoleUser + `\n  ProxyCommand ([^\n]+ ssh proxy [^\n]+)` + oldSSHUser +
	`  StrictHostKeyChecking no\n  UserKnownHostsFile ` + regexp.QuoteMeta(os.DevNull) + `\n  LogLevel ERROR\n  ServerAliveInterval 30\n`)

var errSSHByHand = errors.New("it was changed by hand")

// updateSSHFile says whether it changed the file. What somebody changed by hand
// stays, and is an error if it has the old command.
func updateSSHFile(file string) (bool, error) {
	old, err := os.ReadFile(file) //nolint:gosec // G304: in the user's own folder
	if err != nil || !bytes.Contains(old, []byte(oldSSHUser)) {
		return false, nil // no file, or nothing to do
	}
	if !bytes.HasPrefix(old, []byte(sshFileHead)) {
		return false, errSSHByHand
	}
	text := oldSSHSection.ReplaceAllFunc(old, func(section []byte) []byte {
		part := oldSSHSection.FindSubmatch(section)
		return []byte(sshSectionText(string(part[1]), strings.Fields(string(part[2])), string(part[3])))
	})
	changed := !bytes.Equal(text, old)
	if changed {
		// Another command may have been faster, or setup have written it anew.
		if now, err := os.ReadFile(file); err != nil || !slices.Equal(now, old) { //nolint:gosec // G304: in the user's own folder
			return false, nil
		}
		if err := replaceFile(file, text); err != nil {
			return false, err
		}
	}
	if bytes.Contains(text, []byte(oldSSHUser)) {
		return changed, errSSHByHand
	}
	return changed, nil
}
