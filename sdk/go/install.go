package platypus

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"

	"github.com/WangYihang/Platypus/sdk/go/v2/api"
)

// InstallOption changes InstallCommand.
type InstallOption func(*installOptions)

type installOptions struct{ skipVerify bool }

// SkipTLSVerify has the new host download the agent without a check of the
// server's certificate. A server with its own certificate authority needs it,
// unless the host trusts that authority. Whoever is in between can then give
// the host another program, so use it only on a network that you trust.
func SkipTLSVerify() InstallOption { return func(o *installOptions) { o.skipVerify = true } }

// InstallCommand is a command that installs the agent on a new host: for sh on
// linux and darwin, for PowerShell on windows. It works once and for a limited
// time, and it is a secret. Someone has to approve the host then.
func (c *Client) InstallCommand(ctx context.Context, system string, opts ...InstallOption) (string, error) {
	var o installOptions
	for _, opt := range opts {
		opt(&o)
	}
	tool, ok := map[string]string{"linux": "curl", "darwin": "curl", "windows": "powershell"}[system]
	if !ok {
		return "", fmt.Errorf("no agent for %q: want linux, darwin or windows", system)
	}
	project, err := c.ProjectID(ctx)
	if err != nil {
		return "", err
	}
	endpoint, err := c.endpoint(ctx)
	if err != nil {
		return "", err
	}
	link, err := c.api.IssueInstallArtifact(ctx, project, &api.IssueInstallRequest{ServerEndpoint: endpoint, TargetOS: &system})
	if err != nil {
		return "", err
	}
	commands := link.InstallCommandsStrict
	if o.skipVerify {
		commands = link.InstallCommands
	}
	if commands[tool] == "" {
		return "", errors.New("the server gave no command for " + tool)
	}
	return commands[tool], nil
}

// endpoint is where agents connect: what the server says, or the address that
// this client uses.
func (c *Client) endpoint(ctx context.Context) (string, error) {
	info, err := c.api.GetServerInfo(ctx)
	if err != nil {
		return "", err
	}
	if info.PublicAddr != "" {
		return info.PublicAddr, nil
	}
	u, err := url.Parse(c.address)
	if err != nil {
		return "", err
	}
	port := map[string]string{"https": "443", "http": "80"}[u.Scheme]
	return net.JoinHostPort(u.Hostname(), cmp.Or(u.Port(), port)), nil
}
