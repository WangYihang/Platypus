package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"golang.org/x/net/proxy"

	"github.com/WangYihang/Platypus/internal/drain"
	"github.com/WangYihang/Platypus/internal/forward"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/sdk/go/v2/api"
)

func TestForward_Specs(t *testing.T) {
	for _, c := range []struct {
		name string
		cmd  forwardCmd
		want string // bind and target of the first, or a part of the error
	}{
		{"port", forwardCmd{Local: []string{"5432:db.internal:5432"}}, "127.0.0.1:5432 db.internal:5432"},
		{"free port", forwardCmd{Local: []string{"0:10.0.0.1:80"}}, "127.0.0.1:0 10.0.0.1:80"},
		{"localhost", forwardCmd{Local: []string{"localhost:1:db:80"}}, "127.0.0.1:1 db:80"},
		{"another loopback address", forwardCmd{Local: []string{"127.0.0.2:1:db:80"}}, "127.0.0.2:1 db:80"},
		{"IPv6", forwardCmd{Local: []string{"[::1]:1:[fd00::1]:80"}}, "[::1]:1 fd00::1:80"},
		{"SOCKS", forwardCmd{Socks: []string{"1080"}}, "127.0.0.1:1080 :0"},
		{"SOCKS on IPv6", forwardCmd{Socks: []string{"[::1]:1080"}}, "[::1]:1080 :0"},
		{"allowed", forwardCmd{Socks: []string{"0.0.0.0:1080"}, AllowRemote: true}, "0.0.0.0:1080 :0"},
		{"no password on loopback", forwardCmd{Socks: []string{"1080"}, NoAuth: true}, "127.0.0.1:1080 :0"},

		{"nothing", forwardCmd{}, "give -L, -D or --vpn"},
		{"every address", forwardCmd{Local: []string{"0.0.0.0:1:db:80"}}, "--allow-remote"},
		{"every IPv6 address", forwardCmd{Local: []string{"[::]:1:db:80"}}, "--allow-remote"},
		{"another address", forwardCmd{Socks: []string{"192.0.2.1:1080"}}, "--allow-remote"},
		{"mapped", forwardCmd{Socks: []string{"[::ffff:192.0.2.1]:1080"}}, "--allow-remote"},
		{"the second", forwardCmd{Local: []string{"1:db:80", "0.0.0.0:2:db:80"}}, "--allow-remote"},
		{"no password for others", forwardCmd{Socks: []string{"0.0.0.0:1080"}, AllowRemote: true, NoAuth: true}, "--no-auth"},
		{"empty address", forwardCmd{Local: []string{":1:db:80"}}, "want [BIND:]"},
		{"empty address of SOCKS", forwardCmd{Socks: []string{":1080"}}, "want [BIND:]"},
		{"a name to listen on", forwardCmd{Socks: []string{"example.com:1080"}}, "no IP address"},
		{"target without port", forwardCmd{Local: []string{"1:db"}}, "want [BIND:]"},
		{"target port 0", forwardCmd{Local: []string{"1:db:0"}}, "no port"},
		{"port too large", forwardCmd{Local: []string{"65536:db:1"}}, "no port"},
		{"target with a zone", forwardCmd{Local: []string{"1:[fe80::1%eth0]:80"}}, "target"},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, err := c.cmd.specs()
			if err != nil {
				if !strings.Contains(err.Error(), c.want) {
					t.Errorf("%v, want %q", err, c.want)
				}
				return
			}
			if s := fmt.Sprintf("%s %s:%d", got[0].bind, got[0].host, got[0].port); s != c.want {
				t.Errorf("%s, want %s", s, c.want)
			}
		})
	}
}

// A tunnel with --vpn is one of SOCKS for the server.
func TestForward_VPN(t *testing.T) {
	c := forwardCmd{VPN: []string{"10.0.5.7/24", "10.0.6.1"}, connection: connection{Server: "https://localhost", Token: "pat_x"}}
	if specs, err := c.specs(); len(specs) != 0 || err != nil {
		t.Errorf("specs: %v, %v", specs, err)
	}
	if n, err := c.networks(); err != nil || fmt.Sprint(n) != "[10.0.5.0/24 10.0.6.1/32]" {
		t.Errorf("networks: %v, %v", n, err)
	}
	if tunnels, err := c.tunnels(); err != nil || tunnels.mode != operations.TunnelModeSOCKS {
		t.Errorf("tunnels: %+v, %v", tunnels, err)
	}
	c.VPN = []string{"0.0.0.0/0"}
	if _, err := c.networks(); err == nil {
		t.Error("a default route was taken")
	}
}

// Every reason that the server gives has words here.
func TestForward_KnowsEveryEnd(t *testing.T) {
	for _, reason := range []string{
		operations.TunnelAccessEnded, operations.TunnelEndedByUser, operations.TunnelTurnedOff, operations.TunnelOverLimit,
		operations.TunnelIdle, operations.TunnelTimeLimit, operations.TunnelLinkLost, operations.TunnelAgentReconnected, drain.CloseReason,
	} {
		if ends[reason] == "" {
			t.Errorf("no words for %q", reason)
		}
	}
}

// tunnelServer opens tunnels and connects them to the targets themselves.
type tunnelServer struct {
	*httptest.Server
	refuse atomic.Pointer[api.Error] // answer of the next requests
	opened atomic.Int32
	bind   atomic.Value
	links  chan *websocket.Conn // each tunnel, once it is connected
}

func newTunnelServer(t *testing.T) *tunnelServer {
	s := &tunnelServer{links: make(chan *websocket.Conn, 10)}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/projects", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"projects":[{"id":"p","name":"web"}]}`)
	})
	mux.HandleFunc("POST /api/v1/projects/{pid}/tunnels", func(w http.ResponseWriter, r *http.Request) {
		if e := s.refuse.Load(); e != nil {
			w.WriteHeader(e.Status)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": e.Message, "code": e.Code})
			return
		}
		if r.Header.Get("Authorization") != "Bearer pat_x" || r.PathValue("pid") != "p" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.WriteHeader(http.StatusCreated)
		_, _ = fmt.Fprintf(w, `{"id":"t%d","code":"secret"}`, s.opened.Add(1))
	})
	mux.HandleFunc("GET /api/v1/tunnels/{id}/ws", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer secret" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = io.WriteString(w, `{"error":"the code is wrong","code":"unauthenticated"}`)
			return
		}
		s.bind.Store(r.URL.Query().Get("bind"))
		ws, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		sess, err := link.NewServerSession(websocket.NetConn(context.Background(), ws, websocket.MessageBinary))
		if err != nil {
			return
		}
		s.links <- ws
		serveFake(sess)
	})
	s.Server = httptest.NewServer(mux)
	t.Cleanup(s.CloseClientConnections)
	return s
}

func serveFake(sess *link.Session) {
	for {
		hdr, stream, err := sess.Accept()
		if err != nil {
			return
		}
		go func() {
			host, port, err := forward.ReadTarget(hdr.Metadata)
			if err == nil && host == "refused.internal" {
				err = &forward.Refusal{Code: forward.CodeNotAllowed, Message: "not \x1b[31mallowed"}
			}
			var c net.Conn
			if err == nil {
				c, err = net.Dial("tcp", target(host, port))
			}
			if err != nil {
				_ = forward.Reject(stream, err)
				return
			}
			if conn, err := forward.Accept(stream, c.RemoteAddr().String()); err == nil {
				_, _, _ = forward.Relay(context.Background(), conn, forward.TCP{TCPConn: c.(*net.TCPConn)})
			}
		}()
	}
}

// echo is a target that sends back what it gets.
func echo(t *testing.T) string {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				_, _ = io.Copy(c, c)
				_ = c.(*net.TCPConn).CloseWrite()
			}()
		}
	}()
	return l.Addr().String()
}

// output is what a running command wrote.
type output struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (o *output) Write(p []byte) (int, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.buf.Write(p)
}

func (o *output) String() string {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.buf.String()
}

// find waits for a line and returns the first group of re in it.
func (o *output) find(t *testing.T, re string) string {
	t.Helper()
	r := regexp.MustCompile(re)
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		if m := r.FindStringSubmatch(o.String()); m != nil {
			return m[len(m)-1]
		}
	}
	t.Fatalf("no %q in %q", re, o.String())
	return ""
}

type running struct {
	out, errOut output
	stop        context.CancelFunc
	done        chan error
}

// start runs cmd against s with a token, or with code if there is one.
func start(t *testing.T, s *tunnelServer, code string, cmd forwardCmd) *running {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir()) // no profiles
	ctx, cancel := context.WithCancel(t.Context())
	r := &running{stop: cancel, done: make(chan error, 1)}
	cmd.Server = given(s.URL)
	if code == "" {
		cmd.Token, cmd.Host = "pat_x", "h"
	}
	go func() {
		r.done <- cmd.Run(&runContext{Context: ctx, in: strings.NewReader(hostOf(s.URL) + "/" + code + "\n"), out: &r.out, errOut: &r.errOut})
	}()
	t.Cleanup(cancel)
	return r
}

func (r *running) ended(t *testing.T) error {
	t.Helper()
	select {
	case err := <-r.done:
		return err
	case <-time.After(10 * time.Second):
		t.Fatal("still running")
		return nil
	}
}

func roundTrip(t *testing.T, c net.Conn) {
	t.Helper()
	_ = c.SetDeadline(time.Now().Add(10 * time.Second))
	if _, err := c.Write([]byte("hello")); err != nil {
		t.Fatal(err)
	}
	if _, err := io.ReadFull(c, make([]byte, 5)); err != nil {
		t.Fatal(err)
	}
}

func dial(t *testing.T, addr string) net.Conn {
	t.Helper()
	c, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return c
}

func TestForward_Carries(t *testing.T) {
	s, to := newTunnelServer(t), echo(t)
	r := start(t, s, "", forwardCmd{Local: []string{"0:" + to, "0:refused.internal:80"}, Socks: []string{"0"}})
	addr := r.out.find(t, `Forwarding (\S+) to 127`)
	c := dial(t, addr)
	roundTrip(t, c)
	if b := s.bind.Load().(string); !strings.HasPrefix(b, addr+",127.0.0.1:") {
		t.Errorf("bind is %q", b)
	}

	// The end of one direction leaves the other open.
	_, _ = c.Write([]byte("last"))
	_ = c.(*net.TCPConn).CloseWrite()
	if got, err := io.ReadAll(c); string(got) != "last" || err != nil {
		t.Errorf("read %q, %v", got, err)
	}

	// A refusal is seen as an error, and said without control characters.
	// It may come before the connection is known to be made.
	refused, err := net.Dial("tcp", r.out.find(t, `Forwarding (\S+) to refused`))
	if err == nil {
		_, err = io.ReadAll(refused)
		_ = refused.Close()
	}
	if err == nil {
		t.Error("a refused connection ended like a finished one")
	}
	r.errOut.find(t, `refused.internal:80: not \?\[31mallowed`)

	testSOCKS(t, r.out.find(t, `SOCKS proxy at (\S+)`), to)

	// At the end every connection is cut.
	c = dial(t, addr)
	roundTrip(t, c)
	r.stop()
	if err := r.ended(t); err != nil {
		t.Errorf("Ctrl-C: %v", err)
	}
	if _, err := c.Read(make([]byte, 1)); err == nil || errors.Is(err, io.EOF) {
		t.Errorf("the connection: %v, want an error", err)
	}
	if _, err := net.Dial("tcp", addr); err == nil {
		t.Error("it still listens")
	}
}

func testSOCKS(t *testing.T, proxyURL, to string) {
	u, err := url.Parse(proxyURL)
	if err != nil {
		t.Fatal(err)
	}
	password, _ := u.User.Password()
	for name, c := range map[string]struct {
		auth *proxy.Auth
		to   string
		want string // a part of the error
	}{
		"right":          {&proxy.Auth{User: "platypus", Password: password}, to, ""},
		"not allowed":    {&proxy.Auth{User: "platypus", Password: password}, "refused.internal:80", "not allowed"},
		"wrong password": {&proxy.Auth{User: "platypus", Password: "x"}, to, "authentication failed"},
		"wrong user":     {&proxy.Auth{User: "root", Password: password}, to, "authentication failed"},
		"no password":    {nil, to, "no acceptable authentication"},
	} {
		d, err := proxy.SOCKS5("tcp", u.Host, c.auth, nil)
		if err != nil {
			t.Fatal(err)
		}
		conn, err := d.Dial("tcp", c.to)
		if c.want != "" {
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("%s: %v, want %q", name, err, c.want)
			}
			continue
		}
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		roundTrip(t, conn)
		_ = conn.Close()
	}
}

// What a client sends and gets that a library does not show.
func TestForward_SOCKSBytes(t *testing.T) {
	for name, c := range map[string]struct{ in, out, target string }{
		"IPv4, first bytes kept": {"\x05\x01\x00\x05\x01\x00\x01\x0a\x00\x00\x01\x00\x50GET", "\x05\x00", "10.0.0.1:80"},
		"IPv6":                   {"\x05\x01\x00\x05\x01\x00\x04\xfd\x00" + strings.Repeat("\x00", 13) + "\x01\x00\x50", "\x05\x00", "[fd00::1]:80"},
		"name":                   {"\x05\x02\x02\x00\x05\x01\x00\x03\x02db\x00\x50", "\x05\x00", "db:80"},
		"BIND":                   {"\x05\x01\x00\x05\x02\x00\x01\x0a\x00\x00\x01\x00\x50", "\x05\x00\x05\x07\x00\x01\x00\x00\x00\x00\x00\x00", ""},
		"unknown address":        {"\x05\x01\x00\x05\x01\x00\x09", "\x05\x00\x05\x08\x00\x01\x00\x00\x00\x00\x00\x00", ""},
		"a name with an escape":  {"\x05\x01\x00\x05\x01\x00\x03\x02\x1b[\x00\x50", "\x05\x00\x05\x04\x00\x01\x00\x00\x00\x00\x00\x00", ""},
		"HTTP":                   {"GET / HTTP/1.1\r\n", "", ""},
		"cut short":              {"\x05\x01\x00\x05\x01", "\x05\x00", ""},
	} {
		in := strings.NewReader(c.in)
		var out bytes.Buffer
		host, port, err := socksRequest(struct {
			io.Reader
			io.Writer
		}{in, &out}, "")
		if out.String() != c.out {
			t.Errorf("%s: answered %q, want %q", name, out.String(), c.out)
		}
		if (err == nil) != (c.target != "") || (err == nil && target(host, port) != c.target) {
			t.Errorf("%s: %s:%d, %v", name, host, port, err)
		}
		if strings.HasSuffix(c.in, "GET") && in.Len() != 3 {
			t.Errorf("%s: %d bytes left", name, in.Len())
		}
	}
}

// After a broken connection there is a new tunnel behind the same address;
// after an end for good there is none.
func TestForward_ConnectsAgain(t *testing.T) {
	s, to := newTunnelServer(t), echo(t)
	r := start(t, s, "", forwardCmd{Local: []string{"0:" + to}})
	addr := r.out.find(t, `Forwarding (\S+) to`)
	for i, end := range []func(*websocket.Conn){
		func(ws *websocket.Conn) { _ = ws.Close(drain.CloseCode, drain.CloseReason) },
		func(ws *websocket.Conn) { _ = ws.Close(4003, operations.TunnelLinkLost) },
		func(ws *websocket.Conn) { _ = ws.CloseNow() },
	} {
		c := dial(t, addr)
		roundTrip(t, c)
		if i == 1 { // the host stays away for a while
			s.refuse.Store(&api.Error{Status: 404, Code: api.CodeOffline, Message: "agent not connected"})
			time.AfterFunc(2500*time.Millisecond, func() { s.refuse.Store(nil) })
		}
		end(<-s.links)
		if _, err := c.Read(make([]byte, 1)); err == nil || errors.Is(err, io.EOF) {
			t.Errorf("%d: the connection: %v, want an error", i, err)
		}
		r.errOut.find(t, `(?s)`+strings.Repeat(`Connected again.*`, i+1))
	}
	for _, words := range []string{"the server is stopping", "the host is not connected", "agent not connected", "connection to the server broke"} {
		r.errOut.find(t, words)
	}
	_ = (<-s.links).Close(4004, operations.TunnelAccessEnded)
	if err := r.ended(t); err == nil || !strings.Contains(err.Error(), "you may not use it any more") {
		t.Errorf("ended with %v", err)
	}
	if n := s.opened.Load(); n != 4 {
		t.Errorf("%d tunnels", n)
	}
}

func TestForward_Refusals(t *testing.T) {
	s := newTunnelServer(t)
	refused := func(status int, code api.Code) *api.Error {
		return &api.Error{Status: status, Code: code, Message: "no because"}
	}
	for name, c := range map[string]struct {
		refuse *api.Error
		code   string
		want   string
	}{
		"turned off":        {refused(409, api.CodeConflict), "", "no because"},
		"offline":           {refused(404, api.CodeOffline), "", "no because"},
		"wrong token":       {refused(401, api.CodeUnauthenticated), "", "the access token is wrong"},
		"a proxy":           {refused(502, ""), "", "HTTP status 502"},
		"wrong code":        {nil, "t1.wrong", "the code is wrong"},
		"not a code at all": {nil, "x", "not a code"},
		"no code":           {nil, " ", "no code"},
	} {
		s.refuse.Store(c.refuse)
		r := start(t, s, c.code, forwardCmd{Socks: []string{"0"}})
		if err := r.ended(t); err == nil || !strings.Contains(explain(err), c.want) {
			t.Errorf("%s: %v, want %q", name, err, c.want)
		}
		if r.out.String() != "" {
			t.Errorf("%s: it said %q", name, r.out.String())
		}
	}
	taken := dial(t, echo(t)).RemoteAddr().String()
	r := start(t, s, "", forwardCmd{Socks: []string{taken}})
	if err := r.ended(t); err == nil || !strings.Contains(err.Error(), taken) {
		t.Errorf("a port in use: %v", err)
	}
}

// With a code there is one tunnel only.
func TestForward_Code(t *testing.T) {
	s, to := newTunnelServer(t), echo(t)
	r := start(t, s, "t1.secret", forwardCmd{Local: []string{"0:" + to}})
	roundTrip(t, dial(t, r.out.find(t, `Forwarding (\S+) to`)))
	_ = (<-s.links).Close(drain.CloseCode, drain.CloseReason)
	if err := r.ended(t); err == nil || !strings.Contains(err.Error(), "the server is stopping") || !strings.Contains(err.Error(), "new code") {
		t.Errorf("ended with %v", err)
	}
}

func TestForward_WorthRetry(t *testing.T) {
	now := time.Now()
	server := func(status int, code api.Code) error { return &api.Error{Status: status, Code: code} }
	for _, c := range []struct {
		err  error
		lost time.Time
		want bool
	}{
		{errors.New("no route"), time.Time{}, false}, // the first
		{errors.New("no route"), now, true},
		{&tunnelEnded{4002, "agent_reconnected"}, now, true},
		{&tunnelEnded{4004, "ended"}, now, false},
		{server(401, api.CodeUnauthenticated), now, false},
		{server(403, api.CodeForbidden), now, false},
		{server(404, api.CodeNotFound), now, false},
		{server(404, ""), now, true},
		{server(409, api.CodeConflict), now, true},
		{server(409, api.CodeConflict), now.Add(-3 * time.Minute), false},
		{server(500, api.CodeInternal), now, true},
		{server(501, api.CodeUnsupported), now, false},
		{server(503, api.CodeUnavailable), now, true},
		{server(503, api.CodeNotConfigured), now, false},
	} {
		if got := worthRetry(c.err, c.lost); got != c.want {
			t.Errorf("%#v: %v", c.err, got)
		}
	}
}

// endingConn is a link on which a write fails before the reason is read.
type endingConn struct {
	net.Conn
	closed chan struct{}
	once   *sync.Once // the session closes it when a write fails, and the test too
}

func (c endingConn) Write([]byte) (int, error) { return 0, net.ErrClosed }

func (c endingConn) Read([]byte) (int, error) {
	select {
	case <-c.closed:
		return 0, context.Canceled
	case <-time.After(100 * time.Millisecond):
		return 0, websocket.CloseError{Code: 4004, Reason: "ended"}
	}
}

func (c endingConn) Close() error {
	c.once.Do(func() { close(c.closed) })
	return nil
}

// Else the CLI would open a new tunnel after an admin ended one.
func TestForward_AFailedWriteKeepsTheReason(t *testing.T) {
	l := &tunnelLink{Conn: endingConn{closed: make(chan struct{}), once: new(sync.Once)}, failed: make(chan struct{})}
	sess, err := link.NewClientSession(l)
	if err != nil {
		t.Fatal(err)
	}
	go func() { _, _ = sess.OpenRaw(context.Background()) }()
	_, _ = sess.AcceptRaw()
	_ = sess.Close()
	if err := l.end(); worthRetry(err, time.Now()) {
		t.Errorf("%v: it would connect again", err)
	}
}
