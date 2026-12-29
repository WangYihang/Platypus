package api

import (
	"context"
	"net/http"
	"net/url"
	"slices"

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
	return c.openTerminal(ctx, pid, agentID, filled("container", container, "shell", shell))
}

// OpenKeptTerminal is OpenContainerTerminal, or OpenTerminal without a
// container, for a shell that goes on without the connection: AttachTerminal
// comes back to it. page is a random name for this one. It takes the token of
// ExchangeTerminalCode: an access token keeps no terminal.
func (c *Client) OpenKeptTerminal(ctx context.Context, pid, agentID, container, shell, page string) (*websocket.Conn, error) {
	return c.openTerminal(ctx, pid, agentID, filled("container", container, "shell", shell, "keep", "true", "page", page))
}

// AttachTerminal comes back to a terminal of ListTerminals: attach_terminal in
// the API says what goes through the WebSocket. With take it does so while
// another page has it.
func (c *Client) AttachTerminal(ctx context.Context, pid, id, page string, take bool) (*websocket.Conn, error) {
	q := filled("page", page)
	if take {
		q.Set("take", "true")
	}
	return c.dial(ctx, "/api/v1/projects/"+url.PathEscape(pid)+"/terminals/"+url.PathEscape(id)+"/ws", q)
}

func (c *Client) openTerminal(ctx context.Context, pid, agentID string, q url.Values) (*websocket.Conn, error) {
	return c.dial(ctx, "/api/v1/projects/"+url.PathEscape(pid)+"/agents/"+url.PathEscape(agentID)+"/terminal/ws", q)
}

// filled has the pairs of a name and a value that is not empty.
func filled(pairs ...string) url.Values {
	q := url.Values{}
	for pair := range slices.Chunk(pairs, 2) {
		if pair[1] != "" {
			q.Set(pair[0], pair[1])
		}
	}
	return q
}

func (c *Client) dial(ctx context.Context, path string, q url.Values) (*websocket.Conn, error) {
	req, err := c.newRequest(ctx, request{method: http.MethodGet, path: path, query: q})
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
