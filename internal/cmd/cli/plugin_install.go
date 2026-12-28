package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/pluginbundle"
)

// pluginInstallCmd installs a plugin by its name on hosts, or one that the
// operator built and signed on one agent, through the server's inline install
// route. Both need plugins:manage in the project, in the role and in the token.
type pluginInstallCmd struct {
	Paths []string `arg:"" name:"plugin" help:"Name or ID of the plugin. For one that you built: its directory (plugin.yaml, the wasm and .minisig it names), or the files themselves: plugin.yaml, <name>.wasm, <name>.wasm.minisig and optionally the .pub."`

	Host    []string `complete:"host" placeholder:"HOST" help:"Name or ID of a host. Repeatable."`
	Tag     tags     `placeholder:"KEY=VALUE" help:"Every host with this tag; KEY alone for any value. Repeatable: a host must have all."`
	All     bool     `help:"Every host of the project."`
	Version string   `placeholder:"VERSION" help:"This version. Default: the newest that the hosts can run."`
	Yes     bool     `short:"y" help:"Do not ask: approve what the plugin asks for, also what an update asks for in addition."`
	Detach  bool     `help:"Do not wait for the hosts: print the ID of the task."`

	Agent   string        `group:"For the files of a plugin" help:"Agent ID (as shown on the host page), in place of --host."`
	Grant   string        `group:"For the files of a plugin" help:"Capabilities to grant: 'all' (everything the manifest requests) or a comma list such as log,fs.read. Default: none."`
	Pubkey  string        `group:"For the files of a plugin" type:"existingfile" help:"Publisher public key (.pub written by 'plugin keygen'). Default: the single *.pub in the plugin directory."`
	Timeout time.Duration `group:"For the files of a plugin" default:"5m" help:"How long to wait for the install."`

	jsonFlag
	connection
}

func (*pluginInstallCmd) Help() string {
	return `A name is that of a plugin of the marketplace of the server, or of one that comes with the server but is not on every host: its ID, or the last part of it. See platypus-cli plugin search.

  platypus-cli plugin install fail2ban --host web-1
  platypus-cli plugin install fail2ban --tag role=web

It lists every command, path and address that the plugin asks for, and installs it only after y. With --yes it does not ask. The exit code is 5 if the plugin is not on every host then.

A file or directory of that name comes first: it is a plugin that you built.

  platypus-cli plugin install ./my-plugin --host web-1 --grant all`
}

func (c *pluginInstallCmd) Run(rc *runContext) error {
	files, err := areFiles(c.Paths)
	if err != nil {
		return err
	}
	if !files {
		return c.byName(rc, c.Paths[0])
	}
	if err := c.checkFiles(); err != nil {
		return err
	}
	b, err := resolveBundle(c.Paths, c.Pubkey)
	if errors.Is(err, fs.ErrNotExist) && idPart.MatchString(c.Paths[0]) {
		return fmt.Errorf("%s is a file or directory here, but no plugin; for the plugin of the marketplace write its full ID: %w", c.Paths[0], err)
	}
	if err != nil {
		return err
	}
	if err := b.verifyLocally(); err != nil {
		return err
	}
	granted, err := parseGrant(c.Grant, b.Info.Capabilities)
	if err != nil {
		return usageError{err}
	}
	describeInstall(rc.out, b, granted)
	return c.send(rc, b, granted)
}

// idPart is a name as it may be in the ID of a plugin.
var idPart = regexp.MustCompile(`^[a-z0-9-]+$`)

// areFiles tells files from the name of a plugin. What is there is a file.
func areFiles(args []string) (bool, error) {
	if len(args) != 1 {
		return true, nil
	}
	_, err := os.Stat(args[0])
	if !errors.Is(err, fs.ErrNotExist) {
		return true, nil // resolveBundle has the other errors too
	}
	_, notPlugin := (&pluginBundle{}).slot(args[0])
	if notPlugin == nil || strings.ContainsAny(args[0], `/\`) {
		return true, err
	}
	return false, nil
}

func (c *pluginInstallCmd) checkFiles() error {
	switch {
	case len(c.Tag) > 0 || c.All || len(c.Host) > 1 || c.Version != "" || c.Detach || c.JSON:
		return usagef("files go to one host: use --host or --agent, without --tag, --all, --version, --detach and --json")
	case (c.Agent == "") == (len(c.Host) == 0):
		return usagef("use --host or --agent to say where to install")
	}
	return nil
}

// send posts the bundle and reports the agent's progression.
func (c *pluginInstallCmd) send(rc *runContext, b *pluginBundle, granted []string) error {
	a, err := c.account()
	if err != nil {
		return err
	}
	a.transport.ResponseHeaderTimeout = 0 // --timeout bounds it
	client, err := a.client()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(rc, c.Timeout)
	defer cancel()
	project, err := client.ProjectID(ctx)
	if err != nil {
		return err
	}
	if len(c.Host) == 1 {
		host, err := client.Host(ctx, c.Host[0])
		if err != nil {
			return err
		}
		c.Agent = host.AgentID
	}
	_, _ = fmt.Fprintf(rc.out, "Installing on agent %s (project %s)...\n", c.Agent, project)
	answer, err := client.API().InstallPlugin(ctx, project, c.Agent, newInstallRequest(b, granted))
	if err != nil {
		return installRefused(err)
	}
	reply := answer.InstallResponse
	for _, p := range reply.Progress {
		_, _ = fmt.Fprintf(rc.out, "  %s\n", strings.TrimPrefix(p.Phase, "PHASE_"))
	}
	if reply.Status != "installed" {
		return failureError(reply)
	}
	_, _ = fmt.Fprintf(rc.out, "Installed %s v%s.\n", reply.PluginID, reply.Version)
	return nil
}

// describeInstall prints what is about to be installed and granted.
func describeInstall(w io.Writer, b *pluginBundle, granted []string) {
	i := b.Info
	_, _ = fmt.Fprintf(w, "Plugin     %s v%s (%s)\n", i.ID, i.Version, printable(i.Name))
	_, _ = fmt.Fprintf(w, "Publisher  key %s (signature verified locally)\n", i.PublisherKeyID)
	requested := make([]string, 0, len(i.Capabilities))
	for _, c := range i.Capabilities {
		requested = append(requested, c.Family)
	}
	_, _ = fmt.Fprintf(w, "Requests   %s\n", strings.Join(requested, ", "))
	for _, c := range i.Capabilities {
		// A grant of commands approves these lines, so they have to be seen.
		if c.Family == string(pluginbundle.CapCommands) {
			_, _ = fmt.Fprintf(w, "Commands   %s\n", strings.Join(c.Commands, "\n           "))
		}
	}
	if len(granted) == 0 {
		_, _ = fmt.Fprintln(w, "Granting   none: every host call except log will be denied; pass --grant all or --grant <cap,...> to grant some.")
		return
	}
	_, _ = fmt.Fprintf(w, "Granting   %s\n", strings.Join(granted, ", "))
}
