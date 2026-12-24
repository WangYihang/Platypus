package main

import (
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/pluginbundle"
)

// pluginInstallCmd installs a plugin the operator built and signed
// onto one agent through the server's inline install route.
// It authenticates with a personal access token (Account → Tokens in
// the web UI); the token's owner needs plugins:manage in the project.
type pluginInstallCmd struct {
	Server  string        `required:"" env:"PLATYPUS_SERVER" help:"Server URL, e.g. https://platypus.example.com."`
	Token   string        `required:"" env:"PLATYPUS_TOKEN" help:"Personal access token (pat_...); prefer the environment variable to the flag, which other users can see in the process list."`
	CA      string        `name:"ca" type:"existingfile" help:"PEM file of a CA to trust for the server's certificate, in addition to the system roots."`
	Project string        `required:"" help:"Project ID the agent belongs to."`
	Agent   string        `required:"" help:"Agent ID (as shown on the host page) to install on."`
	Grant   string        `help:"Capabilities to grant: 'all' (everything the manifest requests) or a comma list such as log,fs.read. Default: none."`
	Pubkey  string        `type:"existingfile" help:"Publisher public key (.pub written by 'plugin keygen'). Default: the single *.pub in the plugin directory."`
	Timeout time.Duration `default:"5m" help:"How long to wait for the install."`
	Paths   []string      `arg:"" name:"dir-or-files" help:"A plugin directory (plugin.yaml, the wasm and .minisig it names), or the files themselves: plugin.yaml, <name>.wasm, <name>.wasm.minisig and optionally the .pub."`

	out io.Writer // stdout; tests capture it
}

func (c *pluginInstallCmd) Run(rc *runContext) error {
	w := c.out
	if w == nil {
		w = os.Stdout
	}
	b, err := resolveBundle(c.Paths, c.Pubkey)
	if err != nil {
		return err
	}
	if err := b.verifyLocally(); err != nil {
		return err
	}
	granted, err := parseGrant(c.Grant, b.Info.Capabilities)
	if err != nil {
		return err
	}
	describeInstall(w, b, granted)
	return c.send(rc, w, b, granted)
}

// send posts the bundle and reports the agent's progression.
func (c *pluginInstallCmd) send(rc *runContext, w io.Writer, b *pluginBundle, granted []string) error {
	endpoint, err := installURL(c.Server, c.Project, c.Agent)
	if err != nil {
		return err
	}
	client, err := httpClient(c.CA)
	if err != nil {
		return err
	}
	client.Timeout = c.Timeout
	_, _ = fmt.Fprintf(w, "Installing on agent %s (project %s)...\n", c.Agent, c.Project)
	reply, err := postInstall(rc, client, endpoint, c.Token, newInstallBody(b, granted))
	if err != nil {
		return err
	}
	for _, p := range reply.Progress {
		_, _ = fmt.Fprintf(w, "  %s\n", strings.TrimPrefix(p.Phase, "PHASE_"))
	}
	if reply.Status != "installed" {
		return failureError(reply)
	}
	_, _ = fmt.Fprintf(w, "Installed %s v%s.\n", reply.PluginID, reply.Version)
	return nil
}

// describeInstall prints what is about to be installed and granted.
func describeInstall(w io.Writer, b *pluginBundle, granted []string) {
	i := b.Info
	_, _ = fmt.Fprintf(w, "Plugin     %s v%s (%s)\n", i.ID, i.Version, i.Name)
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
