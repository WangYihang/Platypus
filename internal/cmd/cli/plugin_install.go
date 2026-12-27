package cli

import (
	"context"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/pluginbundle"
)

// pluginInstallCmd installs a plugin the operator built and signed
// onto one agent through the server's inline install route.
// It needs plugins:manage in the project, in the role and in the token.
type pluginInstallCmd struct {
	Agent   string        `required:"" help:"Agent ID (as shown on the host page) to install on."`
	Grant   string        `help:"Capabilities to grant: 'all' (everything the manifest requests) or a comma list such as log,fs.read. Default: none."`
	Pubkey  string        `type:"existingfile" help:"Publisher public key (.pub written by 'plugin keygen'). Default: the single *.pub in the plugin directory."`
	Timeout time.Duration `default:"5m" help:"How long to wait for the install."`
	Paths   []string      `arg:"" name:"dir-or-files" help:"A plugin directory (plugin.yaml, the wasm and .minisig it names), or the files themselves: plugin.yaml, <name>.wasm, <name>.wasm.minisig and optionally the .pub."`

	connection
}

func (c *pluginInstallCmd) Run(rc *runContext) error {
	b, err := resolveBundle(c.Paths, c.Pubkey)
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
