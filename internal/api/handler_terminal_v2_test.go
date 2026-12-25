package api

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/coder/websocket"
	"github.com/gin-gonic/gin"

	"google.golang.org/protobuf/proto"

	"github.com/WangYihang/Platypus/internal/activity"
	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/drain"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/objstore"
	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/recording"
	"github.com/WangYihang/Platypus/internal/share"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// The terminal at /api/v1/projects/:pid/agents/:agent_id/terminal/ws: the
// first frame must be the size ('1'), input and output are '0' and bytes, and
// the end of either side closes the other.

// terminalTestEnv pairs the live test server with the auth fixture so
// each test can build the WS URL + cookie auth (browsers can't set
// Bearer headers on WS Upgrade so the handler itself doesn't gate on
// the WS auth-ticket here — Bearer is allowed and is what real
// non-browser callers use).
type terminalTestEnv struct {
	srv     *httptest.Server
	fixture *agentRouteFixture
	pings   atomic.Int32 // that the browser of dialTerminalV2 got
	svc     *core.AgentLinkService
}

// setupTerminalV2Test serves the terminal route with a fake agent that answers
// process streams.
func setupTerminalV2Test(t *testing.T, agentID string) *terminalTestEnv {
	t.Helper()
	return setupTerminalV2TestAck(t, agentID, "")
}

// setupTerminalV2TestAck is setupTerminalV2Test with a fake agent that
// refuses every shell with ackErr when it is non-empty.
func setupTerminalV2TestAck(t *testing.T, agentID, ackErr string) *terminalTestEnv {
	t.Helper()
	return setupTerminalV2TestExit(t, agentID, ackErr, 0)
}

// setupTerminalV2TestExit is setupTerminalV2TestAck with shells that exit
// with code.
func setupTerminalV2TestExit(t *testing.T, agentID, ackErr string, code int32) *terminalTestEnv {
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
			typ := hdr.Type
			if typ == v2pb.StreamType_STREAM_TYPE_AS_USER {
				var as v2pb.AsUserRequest
				_ = proto.Unmarshal(hdr.GetMetadata(), &as)
				typ = as.GetType()
			}
			if typ != v2pb.StreamType_STREAM_TYPE_PROCESS_OPEN {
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
					Payload: &v2pb.ProcessFrame_Exit{Exit: &v2pb.ExitInfo{Code: code}},
				})
			}(stream)
		}
	}()

	gin.SetMode(gin.TestMode)
	r := gin.New()
	RegisterV2TerminalRoute(r, svc, fixture.RBAC, nil, share.NewHub())
	srv := httptest.NewServer(r)
	t.Cleanup(srv.Close)
	return &terminalTestEnv{srv: srv, fixture: fixture, svc: svc}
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

// Closing the browser ends the agent's stream at once, also when the agent is
// silent. Otherwise a goroutine, a stream and the shell on the host would
// stay.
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
	RegisterV2TerminalRoute(r, svc, fixture.RBAC, nil, share.NewHub())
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
	RegisterV2TerminalRoute(r, svc, fixture.RBAC, nil, share.NewHub())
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

// The shell gets the size its pane has, also a small one; only a size
// that was left out is replaced.
func TestParseResizeFrame(t *testing.T) {
	cases := []struct {
		name     string
		body     string
		wantCols uint32
		wantRows uint32
	}{
		{"usual", `{"columns":120,"rows":40}`, 120, 40},
		{"low pane", `{"columns":150,"rows":7}`, 150, 7},
		{"narrow pane", `{"columns":36,"rows":24}`, 36, 24},
		{"left out", `{}`, 80, 24},
		{"no rows", `{"columns":36,"rows":0}`, 36, 24},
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
		HTTPHeader:     http.Header{"Authorization": []string{"Bearer " + env.fixture.Token}},
		OnPingReceived: func(context.Context, []byte) bool { env.pings.Add(1); return true },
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
// output, so the UI can show a fallback.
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

// Whoever has a role that names a user of the host sees as whom the shell runs.
func TestTerminalV2_SaysAsWhomItRuns(t *testing.T) {
	env := setupTerminalV2Test(t, "agent-term-user")
	db := env.fixture.DB
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := db.Roles().Create(ctx, &storage.Role{Slug: "deployer", Name: "Deployer", IsProject: true, HostUser: "deploy"}, []string{"projects:read", "hosts:read", "hosts:exec"}); err != nil {
		t.Fatal(err)
	}
	li := seedUserForAPITest(t, db, "li", user.RoleViewer)
	if err := db.Projects().AddMember(ctx, env.fixture.ProjectID, li.ID, "deployer"); err != nil {
		t.Fatal(err)
	}
	env.fixture.Token = mintSessionForTest(t, db, li)
	c := dialTerminalV2(t, ctx, env, "")
	var frames []string
	for range 5 {
		_, data, err := c.Read(ctx)
		if err != nil {
			t.Fatalf("after %q: %v", frames, err)
		}
		frames = append(frames, string(data))
	}
	if frames[2] != "6deploy" || frames[4] != "0hello from v2\n" {
		t.Errorf("frames %q", frames)
	}
}

// The browser is told whether the terminal is recorded, and the activity log has
// it. A recording that cannot begin does not end the terminal.
func TestTerminalV2_SaysWhetherItIsRecorded(t *testing.T) {
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	store, err := objstore.NewLocal(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for want, manager := range map[string]func(*storage.DB) *recording.Manager{
		"5on":  func(db *storage.DB) *recording.Manager { return recording.New(db, t.TempDir(), true) },
		"5off": func(db *storage.DB) *recording.Manager { return recording.New(db, t.TempDir(), false) },
		"5failed": func(db *storage.DB) *recording.Manager {
			return recording.NewWithStore(db, store, "", filepath.Join(file, "spool"), true)
		},
	} {
		// Terminals of other cases may write their last row only now.
		agent := "agent-term-recorded-" + want
		env := setupTerminalV2Test(t, agent)
		db := env.fixture.DB
		r := gin.New()
		RegisterV2TerminalRoute(r, env.svc, env.fixture.RBAC, manager(db), share.NewHub())
		srv := httptest.NewServer(r)
		t.Cleanup(srv.Close)
		env.srv = srv
		rec := activity.New(db)
		activity.SetRecorder(rec)
		t.Cleanup(func() { rec.Close(); activity.SetRecorder(nil) })
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		c := dialTerminalV2(t, ctx, env, "")
		var frames []string
		for {
			_, data, err := c.Read(ctx)
			if err != nil {
				break
			}
			frames = append(frames, string(data))
		}
		if len(frames) < 4 || frames[0][0] != '4' || frames[1] != want || !strings.HasPrefix(frames[2], `7{"id":"`) || frames[3] != "0hello from v2\n" {
			t.Errorf("%s: %q", want, frames)
		}
		var rows []*storage.Activity
		for range 100 { // the handler writes the last one after the close
			rows, _, _ = db.Activities().List(ctx, storage.AllHosts(), storage.ActivityFilter{Actions: []string{"shell.close", "shell.unrecorded"}})
			rows = slices.DeleteFunc(rows, func(a *storage.Activity) bool { return a.TargetID != agent })
			if len(rows) > 0 && rows[0].Action == "shell.close" {
				break
			}
			time.Sleep(20 * time.Millisecond)
		}
		if len(rows) == 0 || !strings.Contains(rows[0].Meta, `"recorded":`+strconv.FormatBool(want == "5on")) || (len(rows) == 2) != (want == "5failed") {
			t.Errorf("%s: %d rows", want, len(rows))
			for _, row := range rows {
				t.Errorf("%s: %+v", want, *row)
			}
		}
	}
}

// The shell's exit code reaches the client, after all output, and is no
// failure in the activity log.
func TestTerminalV2_ExitCode(t *testing.T) {
	for code, want := range map[int32]string{0: "exit:0", 7: "exit:7", -1: "exit:-1"} {
		env := setupTerminalV2TestExit(t, "agent-term-exit", "", code)
		rec := activity.New(env.fixture.DB)
		activity.SetRecorder(rec)
		t.Cleanup(func() { rec.Close(); activity.SetRecorder(nil) })
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		c := dialTerminalV2(t, ctx, env, "")
		var out strings.Builder
		var ce websocket.CloseError
		for {
			_, data, err := c.Read(ctx)
			if err != nil {
				if !errors.As(err, &ce) {
					t.Fatalf("no close frame: %v", err)
				}
				break
			}
			out.Write(data)
		}
		if ce.Code != websocket.StatusNormalClosure || ce.Reason != want {
			t.Errorf("closed with %d %q, want 1000 %q", ce.Code, ce.Reason, want)
		}
		if !strings.Contains(out.String(), "hello from v2") {
			t.Errorf("output = %q", out.String())
		}
		var rows []*storage.Activity
		var err error
		for range 100 { // the handler writes it after the close
			if rows, _, err = env.fixture.DB.Activities().List(ctx, storage.AllHosts(), storage.ActivityFilter{Actions: []string{"shell.close"}}); len(rows) > 0 {
				break
			}
			time.Sleep(20 * time.Millisecond)
		}
		if err != nil || len(rows) != 1 || rows[0].Outcome != storage.OutcomeSuccess || rows[0].Error != "" {
			t.Errorf("rows = %+v, %v", rows, err)
		}
	}
}

// A plain GET gets an error of the API and starts no shell.
func TestTerminalV2_NeedsAWebSocket(t *testing.T) {
	env := setupTerminalV2Test(t, "agent-term-plain")
	req, _ := http.NewRequest(http.MethodGet, env.srv.URL+env.fixture.URL("/terminal/ws"), nil)
	req.Header.Set("Authorization", "Bearer "+env.fixture.Token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusBadRequest || !strings.Contains(string(body), `"code":"invalid_argument"`) {
		t.Errorf("%d %s", resp.StatusCode, body)
	}
}

// A shell the agent cannot start closes the WS with shell_failed and
// the agent's reason instead of dropping the connection.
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
	fix  *agentRouteFixture
	cut  chan struct{} // closed when the shell's stream ends
	dr   *drain.State
	ws   *websocket.Conn
	ctx  context.Context
	env  *terminalTestEnv
}

func newTerminalOnLink(t *testing.T, agentID string, recheck time.Duration) *terminalOnLink {
	t.Helper()
	fixture := newAgentRouteFixture(t, agentID)
	fixture.RBAC.accessRecheck = recheck
	cut := make(chan struct{})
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
			hdr, stream, err := peer.Accept()
			if err != nil {
				return
			}
			if hdr.GetType() == v2pb.StreamType_STREAM_TYPE_LINK_DRAIN {
				_ = stream.Close()
				continue
			}
			_ = link.WriteFrame(stream, &v2pb.ProcessOpenResponse{Pid: 1}) // then a silent shell
			go func() {
				for link.ReadFrame(stream, &v2pb.ProcessFrame{}) == nil {
				}
				close(cut)
			}()
		}
	}()
	gin.SetMode(gin.TestMode)
	r := gin.New()
	RegisterV2TerminalRoute(r, svc, fixture.RBAC, nil, share.NewHub())
	dr := drain.New()
	srv := httptest.NewServer(dr.Handler(r))
	t.Cleanup(srv.Close)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)
	env := &terminalTestEnv{srv: srv, fixture: fixture}
	c := dialTerminalV2(t, ctx, env, "")
	for range 3 { // which shell started, whether it is recorded, and its ID
		if _, _, err := c.Read(ctx); err != nil {
			t.Fatal(err)
		}
	}
	return &terminalOnLink{svc: svc, sess: agentSess, fix: fixture, cut: cut, dr: dr, ws: c, ctx: ctx, env: env}
}

func (l *terminalOnLink) wantClose(t *testing.T, code websocket.StatusCode, reason string) {
	t.Helper()
	_, _, err := l.ws.Read(l.ctx)
	var ce websocket.CloseError
	if !errors.As(err, &ce) || ce.Code != code || ce.Reason != reason {
		t.Fatalf("closed with %v, want %d %s", err, code, reason)
	}
}

// A server that stops does not wait for a terminal, and says why it ends.
func TestTerminalV2_EndsWhenTheServerStops(t *testing.T) {
	l := newTerminalOnLink(t, "agent-term-stop", time.Hour)
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		l.dr.Shutdown(l.ctx, drain.Plan{Grace: time.Hour, Handover: func(ctx context.Context, by time.Time) {
			l.svc.Handover(ctx, core.HandoverOptions{IdleBy: by})
		}})
	}()
	l.wantClose(t, drain.CloseCode, drain.CloseReason)
	<-l.cut
	<-stopped
	if l.ctx.Err() != nil {
		t.Error("the server waited for the terminal")
	}
}

// The replica that holds the agent's link stops, not the one with the browser:
// the browser gets connection_moved, not a dropped connection.
func TestTerminalV2_LinkCutByDrainSaysMoved(t *testing.T) {
	l := newTerminalOnLink(t, "agent-term-moved", 10*time.Millisecond)
	l.sess.BeginMove()
	_ = l.sess.Close()
	l.wantClose(t, drain.CloseCode, drain.CloseReason)
}

// Another agent with the same identity connects: the terminal says so.
func TestTerminalV2_DisplacedLinkSaysReconnected(t *testing.T) {
	l := newTerminalOnLink(t, "agent-term-twice", 10*time.Millisecond)
	_, prev := l.svc.Register("agent-term-twice", &link.Session{})
	_ = prev.Close()
	l.wantClose(t, agentReconnectedCloseCode, agentReconnectedReason)
}

// The link just ends: the terminal does not vanish without a word.
func TestTerminalV2_DeadLinkSaysLost(t *testing.T) {
	l := newTerminalOnLink(t, "agent-term-lost", 10*time.Millisecond)
	_ = l.sess.Close()
	l.wantClose(t, linkLostCloseCode, linkLostReason)
}

// A project is deleted with its hosts, and then their links are cut: whether
// the terminal finds the one or the other, it says that the host is gone.
func TestTerminalV2_DeletedProjectSaysEnded(t *testing.T) {
	for name, recheck := range map[string]time.Duration{"link cut": time.Hour, "checked before": 10 * time.Millisecond} {
		t.Run(name, func(t *testing.T) {
			l := newTerminalOnLink(t, "agent-term-deleted", recheck)
			if _, err := l.fix.DB.Projects().Delete(l.ctx, l.fix.ProjectID); err != nil {
				t.Fatal(err)
			}
			if recheck == time.Hour {
				_ = l.sess.Close()
			}
			l.wantClose(t, accessEndedCloseCode, operations.TunnelEndedByUser)
		})
	}
}
