package cli

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/coder/websocket"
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
	host, err := client.Host(rc, strings.TrimPrefix(c.Host, c.Prefix))
	if err != nil {
		return err
	}
	u := a.server + "/api/v1/projects/" + url.PathEscape(project) + "/agents/" + url.PathEscape(host.AgentID) + "/ssh/ws?" + url.Values{"user": {c.User}}.Encode()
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
