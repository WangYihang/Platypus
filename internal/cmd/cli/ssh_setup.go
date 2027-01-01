package cli

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"iter"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"

	"github.com/WangYihang/Platypus/internal/shellquote"
	"github.com/WangYihang/Platypus/sdk/go/v2/api"
)

type sshSetupCmd struct {
	Prefix sshPrefix `placeholder:"TEXT" help:"Put this before each name, such as shop- for ssh shop-web-01. For names that you have already, or that two projects have."`
	Remove bool      `help:"Take everything that setup wrote out of your SSH configuration."`

	connection
}

func (*sshSetupCmd) Help() string {
	return "Then ssh, scp, rsync, git and editors such as VS Code work with the names of the hosts. Run it again after new hosts. " +
		"It writes the file ~/.ssh/platypus_config, and one line at the top of ~/.ssh/config that includes it."
}

const (
	sshOwnFile = "platypus_config"
	sshInclude = "Include " + sshOwnFile
	// sshSection begins what the file has of one project of one sign-in.
	sshSection = "# Hosts of "

	sshFileHead = `# Written by "platypus-cli ssh setup", which replaces what you change here.
# To take it out: platypus-cli ssh setup --remove
#
# SSH asks nothing about the key of a host here (StrictHostKeyChecking no):
# platypus-cli reaches the host through your Platypus server, over HTTPS, and
# the server knows the host by the certificate of its agent.
`
)

// sshName is a name that neither ssh nor a shell reads as something else. Hosts
// choose their names themselves.
var sshName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

type sshPrefix string

func (p sshPrefix) Validate() error {
	if p != "" && !sshName.MatchString(string(p)) {
		return usagef("the prefix %q: want letters, digits, dots, underscores and hyphens, such as shop-", string(p))
	}
	return nil
}

func (c *sshSetupCmd) Run(rc *runContext) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	dir := filepath.Join(home, ".ssh")
	if c.Remove {
		return removeSSH(rc, dir)
	}
	a, err := c.account()
	if err != nil {
		return err
	}
	if err := checkSSHProfile(a.profile); err != nil {
		return err
	}
	client, project, err := c.inProject(rc)
	if err != nil {
		return err
	}
	if !sshName.MatchString(project) { // it comes from the server, and goes into the file
		return fmt.Errorf("the server gave the project the ID %q, which an SSH configuration cannot have", project)
	}
	hosts, err := listHosts(rc, client, project, sshHosts())
	if err != nil {
		return err
	}
	program, err := ownProgram()
	if err != nil {
		return err
	}

	file := filepath.Join(dir, sshOwnFile)
	_, _ = updateSSHFile(file) // the other sections; what somebody changed there stays
	others, err := sshSections(file, sshSection+project+" at "+a.profile)
	if err != nil {
		return err
	}
	taken, err := namesIn(dir, filepath.Join(dir, "config"), file, 0)
	if err != nil {
		return err
	}
	for _, other := range others {
		for name := range namesAfterHost(strings.NewReader(other)) {
			taken[name] = "another project has it"
		}
	}
	names, left := chooseNames(hosts, string(c.Prefix), taken)
	small := smallNames(hosts, string(c.Prefix), names, taken)
	text := sshFileHead + strings.Join(others, "")
	if len(names) > 0 {
		text += "\n" + sshSectionText(project+" at "+a.profile, append(slices.Clip(names), small...), proxyCommand(program, a.profile, project, string(c.Prefix)))
	}
	if err := writeSSH(dir, text); err != nil {
		return err
	}
	c.tell(rc, names, left, len(taken) > 0)
	return nil
}

// checkSSHProfile refuses a sign-in that a line of the configuration cannot name.
func checkSSHProfile(profile string) error {
	if profile == "" {
		return usagef("ssh needs a sign-in that it finds each time, and not PLATYPUS_TOKEN or --token: use platypus-cli login")
	}
	if strings.ContainsAny(profile, "\"\r\n") {
		return usagef("an SSH configuration cannot have the profile name %q: sign in again with another --profile", profile)
	}
	return nil
}

// tell says which hosts are in the configuration now, and which are not.
func (c *sshSetupCmd) tell(rc *runContext, names, left []string, othersThere bool) {
	if len(names) == 0 {
		rc.say("There is no host to add.")
	} else {
		rc.say("Your SSH configuration has %s of the project now. Try: ssh %s", count(len(names), "host"), names[0])
	}
	if len(left) > 0 {
		rc.say("Left out: %s", strings.Join(left, ", "))
		if c.Prefix == "" && othersThere {
			rc.say("To have names of their own for this project: platypus-cli ssh setup --prefix shop-")
		}
	}
}

// sshRoleUser stands for the user that the role names (operations.SSHAnyUser).
const sshRoleUser = "platypus"

// chooseNames are the names for hosts, and those left out, with the reason.
// taken has names that lead elsewhere already.
func chooseNames(hosts []api.HostResponse, prefix string, taken map[string]string) (names, left []string) {
	owners := map[string]int{} // the server knows a host by either name
	for _, h := range hosts {
		owners[h.Hostname]++
		if h.PrimaryAlias != h.Hostname {
			owners[h.PrimaryAlias]++
		}
	}
	for _, h := range hosts {
		name := hostName(&h)
		why := taken[prefix+name]
		switch {
		case !sshName.MatchString(name):
			name, why = fmt.Sprintf("%q", name), "ssh cannot take this name"
		case owners[name] > 1:
			why = "two hosts have this name"
		}
		if why != "" {
			left = append(left, name+" ("+why+")")
			continue
		}
		names = append(names, prefix+name)
	}
	slices.Sort(names)
	slices.Sort(left)
	return names, slices.Compact(left)
}

// smallNames are the names that have capitals once more in small letters, as
// Windows names its hosts in capitals and people type small ones: ssh knows
// the difference. One that could mean another host is left out.
func smallNames(hosts []api.HostResponse, prefix string, names []string, taken map[string]string) (small []string) {
	for _, h := range hosts {
		name := strings.ToLower(hostName(&h))
		if name != hostName(&h) && slices.Contains(names, prefix+hostName(&h)) && taken[prefix+name] == "" && hostInSmall(hosts, name) != nil {
			small = append(small, prefix+name)
		}
	}
	slices.Sort(small)
	return small
}

// hostInSmall is the only host that name, in small letters, can mean, or nil.
func hostInSmall(hosts []api.HostResponse, name string) (found *api.HostResponse) {
	for i, h := range hosts {
		if strings.ToLower(h.Hostname) != name && strings.ToLower(h.PrimaryAlias) != name {
			continue
		}
		if found != nil || strings.ToLower(hostName(&h)) != name {
			return nil
		}
		found = &hosts[i]
	}
	return found
}

// sshSectionText is a section of the file. Which user was given, ssh itself
// compares. Host is there twice, as Match takes capitals for small letters, and
// would take a host of the person's own.
func sshSectionText(title string, names []string, command string) string {
	host := "Host " + strings.Join(names, " ") + "\n"
	return sshSection + title + "\n" + host +
		"  User " + sshRoleUser + "\n" +
		"  StrictHostKeyChecking no\n  UserKnownHostsFile " + os.DevNull + "\n  LogLevel ERROR\n  ServerAliveInterval 30\n" +
		"Match originalhost " + strings.Join(names, ",") + " user " + sshRoleUser + "\n" +
		"  ProxyCommand " + command + " --user=" + sshRoleUser + " %n\n" +
		host +
		"  ProxyCommand " + command + " --other-user %n\n"
}

// proxyCommand is the line that ssh runs, on Unix with a shell, without the user
// and the host.
func proxyCommand(program, profile, project, prefix string) string {
	words := []string{program, "ssh", "proxy", "--profile=" + profile, "--project=" + project}
	if prefix != "" {
		words = append(words, "--prefix="+prefix)
	}
	line := shellquote.Line(words)
	if runtime.GOOS == "windows" { // where no path and no profile has a quote
		for i, w := range words {
			if strings.ContainsAny(w, " &()^;,") {
				words[i] = `"` + w + `"`
			}
		}
		line = strings.Join(words, " ")
	}
	return strings.ReplaceAll(line, "%", "%%")
}

// ownProgram is the path of this program: the one that the shell finds, if that
// is it. The other may have a version in it.
func ownProgram() (string, error) {
	self, err := os.Executable()
	if err != nil {
		return "", err
	}
	found, err := exec.LookPath("platypus-cli")
	if err != nil || !filepath.IsAbs(found) {
		return self, nil
	}
	a, errA := os.Stat(self)
	b, errB := os.Stat(found)
	if errA == nil && errB == nil && os.SameFile(a, b) {
		return found, nil
	}
	return self, nil
}

// sshSections are the sections of the file, without the one that begins with
// head.
func sshSections(file, head string) (sections []string, err error) {
	text, err := os.ReadFile(file) //nolint:gosec // G304: in the user's own folder
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	for i, s := range strings.Split("\n"+string(text), "\n"+sshSection) {
		s = sshSection + s
		if own, _, _ := strings.Cut(s, "\n"); i > 0 && own != head {
			sections = append(sections, "\n"+strings.TrimRight(s, "\n")+"\n")
		}
	}
	return sections, nil
}

// maxSSHIncludes is how deep OpenSSH follows Include.
const maxSSHIncludes = 16

// namesIn are the names of hosts in the user's own configuration, with what is
// included, but not from the file own.
func namesIn(dir, file, own string, depth int) (map[string]string, error) {
	names := map[string]string{}
	text, err := os.ReadFile(file) //nolint:gosec // G304: in the user's own configuration
	if file == own || errors.Is(err, fs.ErrNotExist) {
		return names, nil
	}
	if err != nil {
		return nil, err
	}
	for name := range namesAfterHost(bytes.NewReader(text)) {
		names[name] = "your SSH configuration has this name already"
	}
	if depth == maxSSHIncludes {
		return names, nil
	}
	for words := range sshLines(bytes.NewReader(text)) {
		if words[0] != "include" {
			continue
		}
		for _, f := range includedFiles(dir, words[1:]) {
			more, err := namesIn(dir, f, own, depth+1)
			if err != nil {
				return nil, err
			}
			maps.Copy(names, more)
		}
	}
	return names, nil
}

// includedFiles are the files that the patterns after Include name.
func includedFiles(dir string, patterns []string) (files []string) {
	for _, pattern := range patterns {
		if rest, ok := strings.CutPrefix(pattern, "~/"); ok {
			pattern = filepath.Join(filepath.Dir(dir), rest)
		} else if !filepath.IsAbs(pattern) {
			pattern = filepath.Join(dir, pattern)
		}
		found, _ := filepath.Glob(pattern) // ssh takes a bad pattern as no file
		files = append(files, found...)
	}
	return files
}

// namesAfterHost yields the names after Host, without patterns.
func namesAfterHost(text io.Reader) iter.Seq[string] {
	return func(yield func(string) bool) {
		for words := range sshLines(text) {
			if words[0] != "host" {
				continue
			}
			for _, name := range words[1:] {
				if !strings.ContainsAny(name, "*?!") && !yield(name) {
					return
				}
			}
		}
	}
}

// sshLines yields the lines of an SSH configuration in words, the first in
// small letters.
func sshLines(text io.Reader) iter.Seq[[]string] {
	return func(yield func([]string) bool) {
		lines := bufio.NewScanner(text)
		lines.Buffer(nil, 1<<20) // we write one line with all names
		for lines.Scan() {
			line := strings.TrimSpace(strings.ReplaceAll(lines.Text(), `"`, " "))
			keyword, rest, _ := strings.Cut(strings.Replace(line, "=", " ", 1), " ")
			words := append([]string{strings.ToLower(strings.TrimSpace(keyword))}, strings.Fields(rest)...)
			if words[0] != "" && !strings.HasPrefix(words[0], "#") && !yield(words) {
				return
			}
		}
	}
}

// writeSSH writes our file, and the line that includes it at the top of the
// user's, as what comes first counts.
func writeSSH(dir, text string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if err := replaceFile(filepath.Join(dir, sshOwnFile), []byte(text)); err != nil {
		return err
	}
	config := filepath.Join(dir, "config")
	old, err := os.ReadFile(config) //nolint:gosec // G304: the user's own configuration
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	for line := range strings.Lines(string(old)) {
		if strings.TrimSpace(line) == sshInclude {
			return nil
		}
	}
	return replaceFile(config, append([]byte(sshInclude+"\n"), old...))
}

func removeSSH(rc *runContext, dir string) error {
	config := filepath.Join(dir, "config")
	old, err := os.ReadFile(config) //nolint:gosec // G304: the user's own configuration
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	var kept strings.Builder
	for line := range strings.Lines(string(old)) {
		if strings.TrimSpace(line) != sshInclude {
			kept.WriteString(line)
		}
	}
	if kept.Len() != len(old) {
		if err := replaceFile(config, []byte(kept.String())); err != nil {
			return err
		}
	}
	if err := os.Remove(filepath.Join(dir, sshOwnFile)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	rc.say("Your SSH configuration has no hosts of Platypus any more.")
	return nil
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
