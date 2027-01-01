package cli

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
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
var oldSSHSection = regexp.MustCompile(`(?m)^` + sshFile.Mark + `([^\n]+)\nHost ([A-Za-z0-9][A-Za-z0-9._-]*(?: [A-Za-z0-9][A-Za-z0-9._-]*)*)\n` +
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
	if !bytes.HasPrefix(old, []byte(sshFile.Head)) {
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

// sshSectionText is a section as sshconfig writes it, with a command that is
// quoted already.
func sshSectionText(title string, names []string, command string) string {
	host := "Host " + strings.Join(names, " ") + "\n"
	return sshFile.Mark + title + "\n" + host +
		"  User " + sshRoleUser + "\n" +
		"  StrictHostKeyChecking no\n  UserKnownHostsFile " + os.DevNull + "\n  LogLevel ERROR\n  ServerAliveInterval 30\n" +
		"Match originalhost " + strings.Join(names, ",") + " user " + sshRoleUser + "\n" +
		"  ProxyCommand " + command + " --user=" + sshRoleUser + " %n\n" +
		host +
		"  ProxyCommand " + command + " --other-user %n\n"
}

// replaceFile writes a file at once, so that nobody finds half of it. A link
// stays one, as people keep their configuration in a repository.
func replaceFile(file string, text []byte) error {
	if target, err := filepath.EvalSymlinks(file); err == nil {
		file = target
	}
	mode := fs.FileMode(0o600)
	if old, err := os.Stat(file); err == nil {
		mode = old.Mode().Perm()
	}
	tmp, err := os.CreateTemp(filepath.Dir(file), filepath.Base(file)+".*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }() // gone if all went well
	_, err = tmp.Write(text)
	if err = errors.Join(err, tmp.Chmod(mode), tmp.Close()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), file)
}
