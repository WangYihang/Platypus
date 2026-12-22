package api

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/coder/websocket"
	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/drain"
	"github.com/WangYihang/Platypus/internal/link"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// v2 terminal handler at /api/v1/projects/:pid/agents/:agent_id/terminal/ws:
//   1. Look up the agent's *link.Session via AgentLinkService.
//   2. Read the first binary WS frame (must be resize opcode '1')
//      to learn cols/rows.
//   3. Open STREAM_TYPE_PROCESS_OPEN on the agent's session.
//   4. Read ProcessOpenResponse; if Error, close the WS.
//   5. Bidirectionally bridge: browser WS frames (opcode '0' input,
//      '1' resize) → ProcessFrame.stdin / .resize; agent
//      ProcessFrame.stdout → browser binary frame '0' + bytes.
//   6. On stream or WS EOF, close the other.

// terminalTestEnv pairs the live test server with the auth fixture so
// each test can build the WS URL + cookie auth (browsers can't set
// Bearer headers on WS Upgrade so the handler itself doesn't gate on
// the WS auth-ticket here — Bearer is allowed and is what real
// non-browser callers use).
type terminalTestEnv struct {
	srv     *httptest.Server
	fixture *agentRouteFixture
}

// setupTerminalV2Test stands up an httptest.Server running the v2
// terminal handler against a fake agent that implements
// HandleProcessStream. Returns the env + a paired-to-registered-
// agent teardown.
func setupTerminalV2Test(t *testing.T, agentID string) *terminalTestEnv {
	t.Helper()
	return setupTerminalV2TestAck(t, agentID, "")
}

// setupTerminalV2TestAck is setupTerminalV2Test with a fake agent that
// refuses every shell with ackErr when it is non-empty.
func setupTerminalV2TestAck(t *testing.T, agentID, ackErr string) *terminalTestEnv {
	t.Helper()
	fixture := newAgentRouteFixture(t, agentID)

	// Build paired Sessions: one acts as the "agent", registered in
	// AgentLinkService under agentID; the other is what the handler
	// sees when it looks up the agent.
	svc := core.NewAgentLinkService()
	clientConn, serverConn := net.Pipe()

	// Register client side as the "agent's session" that the handler
	// will call sess.Open() on.
	serverCh := make(chan *link.Session, 1)
	go func() {
		s, err := link.NewServerSession(serverConn)
		if err != nil {
			t.Errorf("server session: %v", err)
			return
		}
		serverCh <- s
	}()
	agentSess, err := link.NewClientSession(clientConn)
	if err != nil {
		t.Fatalf("client session: %v", err)
	}
	peer := <-serverCh
	svc.Register(agentID, agentSess)
	t.Cleanup(func() {
		agentSess.Close()
		peer.Close()
	})

	// "Agent" side: accept streams, dispatch PROCESS_OPEN to a shell.
	go func() {
		for {
			hdr, stream, err := peer.Accept()
			if err != nil {
				return
			}
			if hdr.Type != v2pb.StreamType_STREAM_TYPE_PROCESS_OPEN {
				_ = stream.Close()
				continue
			}
			// Respond with a canned ProcessOpenResponse, then emit a
			// stdout frame and an exit frame, then close.
			go func(s io.ReadWriteCloser) {
				defer s.Close()
				if ackErr != "" {
					_ = link.WriteFrame(s, &v2pb.ProcessOpenResponse{Error: ackErr})
					return
				}
				_ = link.WriteFrame(s, &v2pb.ProcessOpenResponse{Pid: 1234})
				_ = link.WriteFrame(s, &v2pb.ProcessFrame{
					Payload: &v2pb.ProcessFrame_Stdout{Stdout: []byte("hello from v2\n")},
				})
				_ = link.WriteFrame(s, &v2pb.ProcessFrame{
					Payload: &v2pb.ProcessFrame_Exit{Exit: &v2pb.ExitInfo{Code: 0}},
				})
			}(stream)
		}
	}()

	gin.SetMode(gin.TestMode)
	r := gin.New()
	RegisterV2TerminalRoute(r, svc, fixture.RBAC, nil)
	srv := httptest.NewServer(r)
	t.Cleanup(srv.Close)
	return &terminalTestEnv{srv: srv, fixture: fixture}
}

func TestTerminalV2_StdoutBridge(t *testing.T) {
	env := setupTerminalV2Test(t, "agent-term-1")

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	wsURL := strings.Replace(env.srv.URL, "http://", "ws://", 1) +
		env.fixture.URL("/terminal/ws")
	c, _, err := websocket.Dial(ctx, wsURL, &websocket.DialOptions{
		HTTPHeader: http.Header{"Authorization": []string{"Bearer " + env.fixture.Token}},
	})
	if err != nil {
		t.Fatalf("Dial: %v", err)
	}
	defer c.CloseNow()

	// Send initial resize (opcode '1' + JSON cols/rows) — handler
	// uses this to open PROCESS_OPEN with real dimensions.
	if err := c.Write(ctx, websocket.MessageBinary,
		[]byte(`1{"columns":80,"rows":24}`)); err != nil {
		t.Fatalf("write resize: %v", err)
	}

	// Read frames until we see the "hello from v2" stdout. The
	// handler prefixes stdout with opcode '0'.
	deadline := time.Now().Add(2 * time.Second)
	var got string
	for time.Now().Before(deadline) {
		typ, data, err := c.Read(ctx)
		if err != nil {
			break
		}
		if typ != websocket.MessageBinary {
			continue
		}
		if len(data) > 0 && data[0] == '0' {
			got += string(data[1:])
			if strings.Contains(got, "hello from v2") {
				return
			}
		}
	}
	t.Fatalf("did not see expected stdout; got %q", got)
}

// Browser-close should immediately tear down the agent-side
// PROCESS_OPEN stream. Before the cross-cancel fix the WS-read pump
// closed only the in-handler `done` channel; the main pump remained
// blocked in link.ReadFrame waiting on the agent, leaking a
// goroutine + a yamux stream + (in production) the agent-side PTY
// process for as long as the agent was silent.
//
// Reproduce: a fake agent that holds the stream open without ever
// writing an Exit frame. The browser closes the WS. The agent-side
// stream MUST observe EOF/error within a tight bound; if it doesn't,
// the leak is back.
func TestTerminalV2_BrowserCloseTearsDownAgentStream(t *testing.T) {
	const agentID = "agent-term-leak"
	fixture := newAgentRouteFixture(t, agentID)

	svc := core.NewAgentLinkService()
	clientConn, serverConn := net.Pipe()
	serverCh := make(chan *link.Session, 1)
	go func() {
		s, err := link.NewServerSession(serverConn)
		if err != nil {
			t.Errorf("server session: %v", err)
			return
		}
		serverCh <- s
	}()
	agentSess, err := link.NewClientSession(clientConn)
	if err != nil {
		t.Fatalf("client session: %v", err)
	}
	peer := <-serverCh
	svc.Register(agentID, agentSess)
	t.Cleanup(func() {
		agentSess.Close()
		peer.Close()
	})

	// Agent loop: accept the PROCESS_OPEN, ack it, then go silent and
	// only return when the stream itself observes an error (which is
	// what we want the handler to cause on browser disconnect).
	streamClosed := make(chan error, 1)
	go func() {
		hdr, stream, err := peer.Accept()
		if err != nil {
			streamClosed <- err
			return
		}
		if hdr.Type != v2pb.StreamType_STREAM_TYPE_PROCESS_OPEN {
			_ = stream.Close()
			streamClosed <- nil
			return
		}
		_ = link.WriteFrame(stream, &v2pb.ProcessOpenResponse{Pid: 4321})
		// Block on read. We expect the handler to close the stream
		// (cascade from browser-close) so this returns within a
		// reasonable bound.
		buf := make([]byte, 64)
		_, readErr := stream.Read(buf)
		_ = stream.Close()
		streamClosed <- readErr
	}()

	gin.SetMode(gin.TestMode)
	r := gin.New()
	RegisterV2TerminalRoute(r, svc, fixture.RBAC, nil)
	srv := httptest.NewServer(r)
	t.Cleanup(srv.Close)

	dialCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	wsURL := strings.Replace(srv.URL, "http://", "ws://", 1) +
		fixture.URL("/terminal/ws")
	c, _, err := websocket.Dial(dialCtx, wsURL, &websocket.DialOptions{
		HTTPHeader: http.Header{"Authorization": []string{"Bearer " + fixture.Token}},
	})
	if err != nil {
		t.Fatalf("Dial: %v", err)
	}
	if err := c.Write(dialCtx, websocket.MessageBinary,
		[]byte(`1{"columns":80,"rows":24}`)); err != nil {
		t.Fatalf("write resize: %v", err)
	}

	// Browser close. After this the handler must propagate teardown
	// to the agent-side stream — that's the bug we're guarding.
	_ = c.Close(websocket.StatusNormalClosure, "bye")

	select {
	case err := <-streamClosed:
		if err == nil || err == io.EOF {
			return // expected: handler closed the stream
		}
		// Any error is acceptable evidence the stream was torn down.
		return
	case <-time.After(3 * time.Second):
		t.Fatal("agent-side stream still open 3s after browser close: handler did not propagate WS-close into stream teardown")
	}
}

// Unknown agent id (no live link.Session) → 404 on the HTTP Upgrade.
// The host row + project membership are pre-seeded by the fixture so
// the request makes it past the auth and project-scope gates and
// reaches the link-service lookup.
func TestTerminalV2_UnknownAgent404(t *testing.T) {
	fixture := newAgentRouteFixture(t, "ghost-agent")
	svc := core.NewAgentLinkService()
	gin.SetMode(gin.TestMode)
	r := gin.New()
	RegisterV2TerminalRoute(r, svc, fixture.RBAC, nil)
	srv := httptest.NewServer(r)
	defer srv.Close()

	req, _ := http.NewRequest(http.MethodGet, srv.URL+fixture.URL("/terminal/ws"), nil)
	req.Header.Set("Authorization", "Bearer "+fixture.Token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("status = %d; want 404", resp.StatusCode)
	}
}

// parseResizeFrame must clamp absurdly-small dimensions to a sane
// floor so a buggy or out-of-date browser client can't resize the
// agent's PTY to e.g. 9×7 (xterm-fit's reading from a still-
// animating drawer panel). The frontend already filters this; the
// server clamp is defense in depth.
func TestParseResizeFrame_ClampsTinyDims(t *testing.T) {
	cases := []struct {
		name     string
		body     string
		wantCols uint32
		wantRows uint32
	}{
		// Conventional 80×24 passes through untouched.
		{"normal", `{"columns":80,"rows":24}`, 80, 24},
		// Reasonable terminal dims pass through.
		{"realistic", `{"columns":120,"rows":40}`, 120, 40},
		// 9×7 is the in-the-wild glitch this clamp exists for —
		// xterm-fit reading from a still-animating drawer.
		{"glitch_9x7", `{"columns":9,"rows":7}`, 40, 10},
		// Cols ok, rows too small.
		{"rows_only_glitch", `{"columns":80,"rows":4}`, 80, 10},
		// Cols too small, rows ok.
		{"cols_only_glitch", `{"columns":12,"rows":24}`, 40, 24},
		// Missing fields default to conventional 80×24, NOT the
		// tiny floor — a serializer that omits the field genuinely
		// wants a usable default, not "as small as possible".
		{"missing_fields", `{}`, 80, 24},
		// Right at the floor stays at the floor.
		{"at_floor", `{"columns":40,"rows":10}`, 40, 10},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cols, rows, err := parseResizeFrame([]byte(tc.body))
			if err != nil {
				t.Fatalf("parseResizeFrame: %v", err)
			}
			if cols != tc.wantCols || rows != tc.wantRows {
				t.Fatalf("got %d×%d, want %d×%d", cols, rows, tc.wantCols, tc.wantRows)
			}
		})
	}
}

// fakeShellStream is a no-op io.ReadWriteCloser that records close.
type fakeShellStream struct{ closed bool }

func (f *fakeShellStream) Read([]byte) (int, error)    { return 0, io.EOF }
func (f *fakeShellStream) Write(p []byte) (int, error) { return len(p), nil }
func (f *fakeShellStream) Close() error                { f.closed = true; return nil }

func TestOpenShellWithFallback(t *testing.T) {
	// First candidate the agent rejects (no bash); second starts. The
	// rejected stream is closed, the started one is returned open.
	var opened []string
	var first *fakeShellStream
	stream, shell, err := openShellWithFallback([]string{"/bin/bash", "/bin/sh"}, func(sh string) (io.ReadWriteCloser, string, error) {
		opened = append(opened, sh)
		if sh == "/bin/bash" {
			first = &fakeShellStream{}
			return first, "spawn_pty: exec: \"/bin/bash\": not found", nil
		}
		return &fakeShellStream{}, "", nil
	})
	if err != nil {
		t.Fatalf("fallback: %v", err)
	}
	if shell != "/bin/sh" {
		t.Errorf("started shell = %q, want /bin/sh", shell)
	}
	if !first.closed {
		t.Error("rejected shell's stream was not closed")
	}
	if got := strings.Join(opened, ","); got != "/bin/bash,/bin/sh" {
		t.Errorf("tried %q, want /bin/bash,/bin/sh", got)
	}
	if fs, ok := stream.(*fakeShellStream); !ok || fs.closed {
		t.Error("started stream should be returned open")
	}
}

func TestOpenShellWithFallback_FirstWins(t *testing.T) {
	calls := 0
	_, shell, err := openShellWithFallback([]string{"/bin/bash", "/bin/sh"}, func(sh string) (io.ReadWriteCloser, string, error) {
		calls++
		return &fakeShellStream{}, "", nil
	})
	if err != nil || shell != "/bin/bash" {
		t.Fatalf("got shell=%q err=%v, want /bin/bash nil", shell, err)
	}
	if calls != 1 {
		t.Errorf("opened %d shells, want 1 (no needless fallback)", calls)
	}
}

func TestOpenShellWithFallback_TransportErrorAborts(t *testing.T) {
	calls := 0
	_, _, err := openShellWithFallback([]string{"/bin/bash", "/bin/sh"}, func(sh string) (io.ReadWriteCloser, string, error) {
		calls++
		return nil, "", io.ErrUnexpectedEOF
	})
	if err != io.ErrUnexpectedEOF {
		t.Errorf("err = %v, want ErrUnexpectedEOF", err)
	}
	if calls != 1 {
		t.Errorf("opened %d shells, want 1 (transport error must not fall through)", calls)
	}
}

func TestOpenShellWithFallback_AllRejected(t *testing.T) {
	_, _, err := openShellWithFallback([]string{"/bin/bash", "/bin/sh"}, func(sh string) (io.ReadWriteCloser, string, error) {
		return &fakeShellStream{}, "spawn_pty: not found", nil
	})
	if err == nil || !strings.Contains(err.Error(), "not found") {
		t.Errorf("err = %v, want agent open error mentioning not found", err)
	}
}

// dialTerminalV2 opens the terminal WS (with an optional ?shell=) and
// sends the initial resize frame.
func dialTerminalV2(t *testing.T, ctx context.Context, env *terminalTestEnv, query string) *websocket.Conn {
	t.Helper()
	wsURL := strings.Replace(env.srv.URL, "http://", "ws://", 1) + env.fixture.URL("/terminal/ws") + query
	c, _, err := websocket.Dial(ctx, wsURL, &websocket.DialOptions{
		HTTPHeader: http.Header{"Authorization": []string{"Bearer " + env.fixture.Token}},
	})
	if err != nil {
		t.Fatalf("Dial: %v", err)
	}
	t.Cleanup(func() { _ = c.CloseNow() })
	if err := c.Write(ctx, websocket.MessageBinary, []byte(`1{"columns":80,"rows":24}`)); err != nil {
		t.Fatalf("write resize: %v", err)
	}
	return c
}

// The browser learns which shell started (opcode '4') before any
// output, so the UI can show a fallback (#500).
func TestTerminalV2_AnnouncesStartedShell(t *testing.T) {
	env := setupTerminalV2Test(t, "agent-term-shell")
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	c := dialTerminalV2(t, ctx, env, "?shell=/bin/zsh")

	_, data, err := c.Read(ctx)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if got := string(data); got != "4/bin/zsh" {
		t.Fatalf("first frame = %q, want %q", got, "4/bin/zsh")
	}
}

// A shell the agent cannot start closes the WS with shell_failed and
// the agent's reason instead of dropping the connection (#500).
func TestTerminalV2_ShellFailedCloseReason(t *testing.T) {
	env := setupTerminalV2TestAck(t, "agent-term-noshell", `spawn_pty: fork/exec /bin/fish: no such file or directory`)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	c := dialTerminalV2(t, ctx, env, "?shell=/bin/fish")

	_, _, err := c.Read(ctx)
	if code := websocket.CloseStatus(err); code != shellFailedCloseCode {
		t.Fatalf("close status = %d (err %v), want %d", code, err, shellFailedCloseCode)
	}
	var ce websocket.CloseError
	if !errors.As(err, &ce) || !strings.HasPrefix(ce.Reason, shellFailedReason) || !strings.Contains(ce.Reason, "/bin/fish") {
		t.Fatalf("close reason = %q, want shell_failed with the agent error", ce.Reason)
	}
}

func TestTruncateCloseReason(t *testing.T) {
	if got := truncateCloseReason("short"); got != "short" {
		t.Errorf("short reason changed: %q", got)
	}
	long := strings.Repeat("é", 100) // 200 bytes
	got := truncateCloseReason(long)
	if len(got) > maxCloseReason || !utf8.ValidString(got) {
		t.Errorf("truncated to %d bytes (valid=%v), want <= %d and valid UTF-8", len(got), utf8.ValidString(got), maxCloseReason)
	}
}

// terminalOnLink opens a terminal on a silent shell over a link of its
// own registry, which the test then breaks.
type terminalOnLink struct {
	svc  *core.AgentLinkService
	sess *link.Session
	dr   *drain.State
	ws   *websocket.Conn
	ctx  context.Context
}

func newTerminalOnLink(t *testing.T, agentID string) *terminalOnLink {
	t.Helper()
	fixture := newAgentRouteFixture(t, agentID)
	svc := core.NewAgentLinkService()
	clientConn, serverConn := net.Pipe()
	peerCh := make(chan *link.Session, 1)
	go func() {
		s, _ := link.NewServerSession(serverConn)
		peerCh <- s
	}()
	agentSess, err := link.NewClientSession(clientConn)
	if err != nil {
		t.Fatal(err)
	}
	peer := <-peerCh
	t.Cleanup(func() { _ = agentSess.Close(); _ = peer.Close() })
	svc.Register(agentID, agentSess)
	go func() {
		for {
			_, stream, err := peer.Accept()
			if err != nil {
				return
			}
			_ = link.WriteFrame(stream, &v2pb.ProcessOpenResponse{Pid: 1}) // then a silent shell
		}
	}()
	gin.SetMode(gin.TestMode)
	r := gin.New()
	RegisterV2TerminalRoute(r, svc, fixture.RBAC, nil)
	dr := drain.New()
	srv := httptest.NewServer(dr.Handler(r))
	t.Cleanup(srv.Close)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)
	c := dialTerminalV2(t, ctx, &terminalTestEnv{srv: srv, fixture: fixture}, "")
	if _, _, err := c.Read(ctx); err != nil { // the shell started
		t.Fatal(err)
	}
	return &terminalOnLink{svc: svc, sess: agentSess, dr: dr, ws: c, ctx: ctx}
}

func (l *terminalOnLink) wantClose(t *testing.T, code websocket.StatusCode, reason string) {
	t.Helper()
	_, _, err := l.ws.Read(l.ctx)
	var ce websocket.CloseError
	if !errors.As(err, &ce) || ce.Code != code || ce.Reason != reason {
		t.Fatalf("closed with %v, want %d %s", err, code, reason)
	}
}

// The agent's link is cut while its server drains, before the grace is
// seen to end: the browser still gets connection_moved, not a dropped
// connection (#532).
func TestTerminalV2_LinkCutByDrainSaysMoved(t *testing.T) {
	l := newTerminalOnLink(t, "agent-term-moved")
	l.dr.Begin()
	l.sess.BeginMove()
	_ = l.sess.Close()
	l.wantClose(t, drain.CloseCode, drain.CloseReason)
}

// Another agent with the same identity connects: the terminal says so.
func TestTerminalV2_DisplacedLinkSaysReconnected(t *testing.T) {
	l := newTerminalOnLink(t, "agent-term-twice")
	_, prev := l.svc.Register("agent-term-twice", &link.Session{})
	_ = prev.Close()
	l.wantClose(t, agentReconnectedCloseCode, agentReconnectedReason)
}

// The link just ends: the terminal does not vanish without a word.
func TestTerminalV2_DeadLinkSaysLost(t *testing.T) {
	l := newTerminalOnLink(t, "agent-term-lost")
	_ = l.sess.Close()
	l.wantClose(t, linkLostCloseCode, linkLostReason)
}
