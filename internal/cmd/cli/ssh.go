package cli

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/coder/websocket"

	platypus "github.com/WangYihang/Platypus/sdk/go/v2"
	"github.com/WangYihang/Platypus/sdk/go/v2/api"
)

// sshCmd makes a person's own ssh, scp, rsync and editors work with hosts
// (#669, docs/design/ssh-tools.md).
type sshCmd struct {
	Setup sshSetupCmd `cmd:"" help:"Add the hosts of the project to your SSH configuration."`
	Proxy sshProxyCmd `cmd:"" hidden:"" help:"What the SSH configuration runs for each connection."`
}

type sshProxyCmd struct {
	Host   string `arg:"" help:"Name of the host, after the prefix."`
	Prefix string `help:"What setup put before the names."`
	User   string `help:"The user that was given to ssh."`
	// What platypus_config says for any other than that of its own: ssh tells the
	// name to the agent.
	OtherUser bool `help:"Another user was given to ssh."`

	connection
}

// Run carries SSH between its input and output, where ssh is, and the server.
func (c *sshProxyCmd) Run(rc *runContext) error {
	client, project, err := c.inProject(rc)
	if err != nil {
		return err
	}
	a, err := c.account()
	if err != nil {
		return err
	}
	agent, err := c.agent(rc, client, project)
	if err != nil {
		return err
	}
	if c.OtherUser {
		c.User = "another user" // operations.SSHOtherUser
	}
	u := a.server + "/api/v1/projects/" + url.PathEscape(project) + "/agents/" + url.PathEscape(agent) + "/ssh/ws?" + url.Values{"user": {c.User}}.Encode()
	ws, resp, err := websocket.Dial(rc, u, &websocket.DialOptions{
		HTTPClient: &http.Client{
			Transport: a.transport,
			// As in the client of the API: the token must not follow a redirect.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
		HTTPHeader: http.Header{"Authorization": {"Bearer " + a.token}, "User-Agent": {userAgent}},
	})
	if err != nil {
		if resp != nil && resp.StatusCode != http.StatusSwitchingProtocols {
			return tunnelRefused(resp)
		}
		return err
	}
	conn := websocket.NetConn(context.Background(), ws, websocket.MessageBinary)
	go func() {
		_, _ = io.Copy(conn, rc.in)
		_ = conn.Close() // ssh has ended
	}()
	_, err = io.Copy(rc.out, conn)
	return sshEnd(err)
}

// agent is the ID of the agent of the host, of which setup may have written the
// name in small letters too.
func (c *sshProxyCmd) agent(ctx context.Context, client *platypus.Client, project string) (string, error) {
	name := strings.TrimPrefix(c.Host, c.Prefix)
	host, err := client.Host(ctx, name)
	if err == nil {
		return host.AgentID, nil
	}
	if errors.Is(err, platypus.ErrNotFound) {
		hosts, listErr := listHosts(ctx, client, project, sshHosts())
		if listErr != nil {
			return "", listErr
		}
		if h := hostInSmall(hosts, name); h != nil {
			return h.AgentID, nil
		}
	}
	return "", err
}

// sshHosts are the hosts that setup writes.
func sshHosts() *api.ListHostsQuery {
	return &api.ListHostsQuery{Status: []string{"online", "offline"}}
}

// sshEnd says why the server ended the connection, for ssh knows only that it
// did.
func sshEnd(err error) error {
	end, ok := errors.AsType[websocket.CloseError](err)
	if !ok {
		return nil // ssh ended it
	}
	exit, _ := terminalExit(int(end.Code))
	why := endText(int(end.Code), end.Reason)
	if end.Reason == "turned_off" {
		why = "a project admin turned ssh off"
	}
	return &exitError{exit, errors.New("the connection ended: " + why)}
}
