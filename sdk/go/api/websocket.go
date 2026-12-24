package api

import (
	"context"
	"net/http"
	"net/url"

	"github.com/coder/websocket"
)

// OpenTerminal opens a terminal on a host: open_terminal in the API says what
// goes through the WebSocket. Without a shell the host's usual one starts.
func (c *Client) OpenTerminal(ctx context.Context, pid, agentID, shell string) (*websocket.Conn, error) {
	return c.OpenContainerTerminal(ctx, pid, agentID, "", shell)
}

// OpenContainerTerminal is OpenTerminal in a container of the host, by its
// full ID or its name. Without a shell, bash or else sh starts.
func (c *Client) OpenContainerTerminal(ctx context.Context, pid, agentID, container, shell string) (*websocket.Conn, error) {
	q := url.Values{}
	if container != "" {
		q.Set("container", container)
	}
	if shell != "" {
		q.Set("shell", shell)
	}
	req, err := c.newRequest(ctx, request{
		method: http.MethodGet, path: "/api/v1/projects/" + url.PathEscape(pid) + "/agents/" + url.PathEscape(agentID) + "/terminal/ws", query: q,
	})
	if err != nil {
		return nil, err
	}
	ws, res, err := websocket.Dial(ctx, req.URL.String(), &websocket.DialOptions{ //nolint:bodyclose // newError reads all of it
		HTTPClient: c.http, HTTPHeader: req.Header, Subprotocols: []string{"tty"},
	})
	if err != nil && res != nil && res.StatusCode != http.StatusSwitchingProtocols {
		return nil, newError(res)
	}
	return ws, err
}
