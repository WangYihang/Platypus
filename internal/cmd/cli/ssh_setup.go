package cli

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/WangYihang/Platypus/pkg/ssh/sshconfig"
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

const sshOwnFile = "platypus_config"

// sshFile is what setup writes, beside the line that includes it.
var sshFile = sshconfig.File{
	Name: sshOwnFile,
	Head: `# Written by "platypus-cli ssh setup", which replaces what you change here.
# To take it out: platypus-cli ssh setup --remove
#
# SSH asks nothing about the key of a host here (StrictHostKeyChecking no):
# platypus-cli reaches the host through your Platypus server, over HTTPS, and
# the server knows the host by the certificate of its agent.
`,
	// It begins what the file has of one project of one sign-in.
	Mark: "# Hosts of ",
}

type sshPrefix string

func (p sshPrefix) Validate() error {
	if p != "" && !sshconfig.ValidName(string(p)) {
		return usagef("the prefix %q: want letters, digits, dots, underscores and hyphens, such as shop-", string(p))
	}
	return nil
}

func (c *sshSetupCmd) Run(rc *runContext) error {
	if c.Remove {
		if err := sshFile.Remove(); err != nil {
			return err
		}
		rc.say("Your SSH configuration has no hosts of Platypus any more.")
		return nil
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
	if !sshconfig.ValidName(project) { // it comes from the server, and goes into the file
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

	if home, err := os.UserHomeDir(); err == nil {
		_, _ = updateSSHFile(filepath.Join(home, ".ssh", sshOwnFile)) // the other sections; what somebody changed there stays
	}
	title := project + " at " + a.profile
	uses, err := sshFile.Taken(title)
	if err != nil {
		return err
	}
	taken := make(map[string]string, len(uses))
	for name, by := range uses {
		taken[name] = "your SSH configuration has this name already"
		if by == sshconfig.BySection {
			taken[name] = "another project has it"
		}
	}
	names, left := chooseNames(hosts, string(c.Prefix), taken)
	err = sshFile.Set(sshconfig.Section{
		Title:   title,
		Hosts:   append(slices.Clip(names), smallNames(hosts, string(c.Prefix), names, taken)...),
		User:    sshRoleUser,
		Program: program,
		Args:    proxyArgs(a.profile, project, string(c.Prefix)),
		Tokens:  []string{"--user=" + sshRoleUser, "%n"},
		// ssh tells the name to the agent.
		OtherUser: []string{"--other-user", "%n"},
	})
	if err != nil {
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
		case !sshconfig.ValidName(name):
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

// proxyArgs are what platypus-cli gets from ssh, before the user and the host.
func proxyArgs(profile, project, prefix string) []string {
	args := []string{"ssh", "proxy", "--profile=" + profile, "--project=" + project}
	if prefix != "" {
		args = append(args, "--prefix="+prefix)
	}
	return args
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
