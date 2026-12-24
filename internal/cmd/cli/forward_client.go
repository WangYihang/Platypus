package main

import (
	"bytes"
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

	"github.com/WangYihang/Platypus/internal/apierror"
)

// tunnelRequestTimeout bounds each of the two requests that open a tunnel.
const tunnelRequestTimeout = 30 * time.Second

// tunnelReasonWait bounds the wait for the reason once a write failed. It is
// there already, or the connection is gone and the read fails as well.
const tunnelReasonWait = 5 * time.Second

// tunnelAPI opens tunnels: with an access token as often as needed, or once
// with a code.
type tunnelAPI struct {
	http                 *http.Client
	server               string
	token, project, host string
	mode                 string
	bind                 []string // where this machine listens, for the activity log
	code                 string   // <tunnel id>.<code>
}

// serverError is a refusal of the server, or of something before it: then it
// has no Code.
type serverError struct {
	Status  int
	Code    apierror.Code
	Message string
}

func (e *serverError) Error() string {
	if e.Code == "" {
		return fmt.Sprintf("the server answered with HTTP status %d", e.Status)
	}
	return e.Message
}

func readServerError(status int, body io.Reader) error {
	var b apierror.Body
	data, _ := io.ReadAll(io.LimitReader(body, 64<<10))
	_ = json.Unmarshal(data, &b)
	return &serverError{Status: status, Code: b.Code, Message: b.Error}
}

// open opens a tunnel and connects it.
func (a *tunnelAPI) open(ctx context.Context) (*tunnelLink, error) {
	id, code, ok := strings.Cut(a.code, ".")
	if a.token != "" && a.host != "" {
		var err error
		if id, code, err = a.request(ctx); err != nil {
			var se *serverError
			if errors.As(err, &se) && se.Code == apierror.CodeUnauthenticated {
				se.Message = "the access token is wrong, was revoked or has expired"
			}
			return nil, err
		}
	} else if !ok {
		return nil, errors.New("this is not a code of the web UI")
	}
	return a.connect(ctx, id, code)
}

// request asks for a tunnel.
func (a *tunnelAPI) request(ctx context.Context) (id, code string, err error) {
	ctx, cancel := context.WithTimeout(ctx, tunnelRequestTimeout)
	defer cancel()
	body, err := json.Marshal(map[string]string{"host": a.host, "mode": a.mode})
	if err != nil {
		return "", "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, a.server+"/api/v1/projects/"+url.PathEscape(a.project)+"/tunnels", bytes.NewReader(body))
	if err != nil {
		return "", "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+a.token)
	resp, err := a.http.Do(req)
	if err != nil {
		return "", "", err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusCreated {
		return "", "", readServerError(resp.StatusCode, resp.Body)
	}
	var out struct{ ID, Code string }
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&out); err != nil {
		return "", "", fmt.Errorf("the server's answer cannot be read: %w", err)
	}
	return out.ID, out.Code, nil
}

// connect opens the WebSocket of a tunnel.
func (a *tunnelAPI) connect(ctx context.Context, id, code string) (*tunnelLink, error) {
	ctx, cancel := context.WithTimeout(ctx, tunnelRequestTimeout)
	defer cancel()
	u := a.server + "/api/v1/tunnels/" + url.PathEscape(id) + "/ws?" + url.Values{"bind": {strings.Join(a.bind, ",")}}.Encode()
	ws, resp, err := websocket.Dial(ctx, u, &websocket.DialOptions{
		HTTPClient: a.http, HTTPHeader: http.Header{"Authorization": {"Bearer " + code}},
	})
	if err != nil {
		if resp != nil && resp.StatusCode != http.StatusSwitchingProtocols {
			return nil, readServerError(resp.StatusCode, resp.Body)
		}
		return nil, err
	}
	return newTunnelLink(ws), nil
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
