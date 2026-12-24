package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"

	platypus "github.com/WangYihang/Platypus/sdk/go/v2"
	"github.com/WangYihang/Platypus/sdk/go/v2/api"
)

// tunnelRequestTimeout bounds each of the two requests that open a tunnel.
const tunnelRequestTimeout = 30 * time.Second

// tunnelReasonWait bounds the wait for the reason once a write failed. It is
// there already, or the connection is gone and the read fails as well.
const tunnelReasonWait = 5 * time.Second

// tunnelAPI opens tunnels: with an access token as often as needed, or once
// with a code.
type tunnelAPI struct {
	account *account
	client  *platypus.Client
	host    string
	mode    string
	bind    []string // where this machine listens, for the activity log
	code    string   // <tunnel id>.<code>
}

// open opens a tunnel and connects it.
func (a *tunnelAPI) open(ctx context.Context) (*tunnelLink, error) {
	id, code, ok := strings.Cut(a.code, ".")
	switch {
	case a.host != "":
		t, err := a.request(ctx)
		if err != nil {
			return nil, err
		}
		id, code = t.ID, t.Code
	case !ok:
		return nil, usagef("this is not a code of the web UI")
	}
	return a.connect(ctx, id, code)
}

// request asks for a tunnel.
func (a *tunnelAPI) request(ctx context.Context) (*api.OpenTunnelResponse, error) {
	ctx, cancel := context.WithTimeout(ctx, tunnelRequestTimeout)
	defer cancel()
	project, err := a.client.ProjectID(ctx)
	if err != nil {
		return nil, err
	}
	return a.client.API().OpenTunnel(ctx, project, &api.OpenTunnelRequest{Host: a.host, Mode: a.mode})
}

// connect opens the WebSocket of a tunnel.
func (a *tunnelAPI) connect(ctx context.Context, id, code string) (*tunnelLink, error) {
	ctx, cancel := context.WithTimeout(ctx, tunnelRequestTimeout)
	defer cancel()
	u := a.account.server + "/api/v1/tunnels/" + url.PathEscape(id) + "/ws?" + url.Values{"bind": {strings.Join(a.bind, ",")}}.Encode()
	ws, resp, err := websocket.Dial(ctx, u, &websocket.DialOptions{
		HTTPClient: &http.Client{
			Transport: a.account.transport,
			// As in the client of the API: the code must not follow a redirect.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
		HTTPHeader: http.Header{"Authorization": {"Bearer " + code}, "User-Agent": {userAgent}},
	})
	if err != nil {
		if resp != nil && resp.StatusCode != http.StatusSwitchingProtocols {
			return nil, tunnelRefused(resp)
		}
		return nil, err
	}
	return newTunnelLink(ws), nil
}

// tunnelRefused is the error of an answer that opens no WebSocket. It keeps the
// words of the server: they are about the code, not about an access token.
func tunnelRefused(resp *http.Response) error {
	e := &api.Error{Status: resp.StatusCode}
	e.Body, _ = io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	var body struct {
		Error string
		Code  api.Code
	}
	if json.Unmarshal(e.Body, &body) != nil || body.Code == "" {
		return e
	}
	e.Message, e.Code = body.Error, body.Code
	return &explained{e.Message, e}
}

// tunnelLink is the WebSocket of a tunnel. It keeps why the server closed it.
type tunnelLink struct {
	net.Conn
	once   sync.Once
	failed chan struct{} // closed once nothing more is read
	err    error         // why, set before
}

func newTunnelLink(ws *websocket.Conn) *tunnelLink {
	return &tunnelLink{
		Conn:   websocket.NetConn(context.Background(), ws, websocket.MessageBinary),
		failed: make(chan struct{}),
	}
}

func (l *tunnelLink) Read(p []byte) (int, error) {
	n, err := l.Conn.Read(p)
	if err != nil {
		l.once.Do(func() {
			l.err = err
			close(l.failed)
		})
	}
	return n, err
}

// Write that fails returns only once the read has failed too: the session
// closes the link then, and the reason of the server would be lost.
func (l *tunnelLink) Write(p []byte) (int, error) {
	n, err := l.Conn.Write(p)
	if err != nil {
		select {
		case <-l.failed:
		case <-time.After(tunnelReasonWait):
		}
	}
	return n, err
}

// end is why nothing more is read: a *tunnelEnded if the server said so.
func (l *tunnelLink) end() error {
	select {
	case <-l.failed:
		if ce := (websocket.CloseError{}); errors.As(l.err, &ce) {
			return &tunnelEnded{int(ce.Code), ce.Reason}
		}
	default:
	}
	return errors.New("the connection to the server broke")
}

// tunnelEnded is a tunnel that the server closed.
type tunnelEnded struct {
	code   int
	reason string
}

// tunnelFinal is the close code of an end that a new tunnel would not
// change (accessEndedCloseCode in internal/api).
const tunnelFinal = 4004

// tunnelEnds says what the reasons of the server mean (operations.Tunnel…,
// drain.CloseReason).
var tunnelEnds = map[string]string{
	"access_ended":      "you may not use it any more: you signed out, the access token was revoked or has expired, or your role changed",
	"ended":             "it was ended in Platypus, or your account, the project or the host was deleted",
	"turned_off":        "port forwarding was turned off, on the server or in the project",
	"too_many_tunnels":  "fewer tunnels are allowed now than were open",
	"idle":              "it had no connection for too long",
	"time_limit":        "it reached the longest time that the server allows",
	"streams_left_open": "too many of its connections were not closed",
	"link_lost":         "the host is not connected to the server any more",
	"agent_reconnected": "the host connected to the server again",
	"connection_moved":  "the server is stopping or starting again",
}

func (e *tunnelEnded) Error() string {
	why, ok := tunnelEnds[e.reason]
	if !ok {
		why = fmt.Sprintf("%s (close code %d)", e.reason, e.code)
	}
	return "the tunnel ended: " + why
}
