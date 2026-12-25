package api

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"os/signal"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/creack/pty"
	"github.com/gin-gonic/gin"
	"google.golang.org/protobuf/proto"

	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/recording"
	"github.com/WangYihang/Platypus/internal/share"
	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// A terminal in a container. The commands run here, by a runtime that goes on
// running what it started when its client is gone, as Docker and Podman do.

const shopWeb = "00000000000000000000000000000000000000000000000000000000000000a1"

type fakeRuntime struct {
	refuse string        // what it prints instead of starting a shell
	silent bool          // it prints nothing, and does not end
	ended  chan struct{} // closed when the shell has ended
	dir    string
}

func (r *fakeRuntime) serve(t *testing.T, stream io.ReadWriteCloser, meta []byte) {
	defer func() { _ = stream.Close() }()
	var req v2pb.ProcessOpenRequest
	if err := proto.Unmarshal(meta, &req); err != nil {
		t.Error(err)
		return
	}
	at := slices.Index(req.Args, shopWeb)
	if req.Command != "/usr/bin/env" || at < 0 || !slices.Contains(req.Args[:at], "docker") {
		t.Errorf("ran %s %q", req.Command, req.Args)
		return
	}
	_ = link.WriteFrame(stream, &v2pb.ProcessOpenResponse{Pid: 1})
	cmd := exec.Command(req.Args[at+1], req.Args[at+2:]...) //nolint:gosec // the server's own script
	cmd.Dir = r.dir                                         // for nohup.out
	if !req.Pty {
		stdin, err := cmd.StdinPipe()
		if err == nil {
			err = cmd.Start()
		}
		if err != nil {
			t.Error(err)
			return
		}
		_, _ = io.Copy(io.Discard, stream)
		_ = stdin.Close()
		_ = cmd.Wait()
		return
	}
	out := func(p []byte) {
		_ = link.WriteFrame(stream, &v2pb.ProcessFrame{Payload: &v2pb.ProcessFrame_Stdout{Stdout: bytes.Clone(p)}})
	}
	if r.silent {
		_, _ = io.Copy(io.Discard, stream)
		close(r.ended)
		return
	}
	if r.refuse != "" {
		out([]byte(r.refuse))
		_ = link.WriteFrame(stream, &v2pb.ProcessFrame{Payload: &v2pb.ProcessFrame_Exit{Exit: &v2pb.ExitInfo{Code: 126}}})
		return
	}
	tty, err := pty.Start(cmd)
	if err != nil {
		t.Error(err)
		return
	}
	go func() {
		for {
			var f v2pb.ProcessFrame
			if link.ReadFrame(stream, &f) != nil {
				return
			}
			_, _ = tty.Write(f.GetStdin())
		}
	}()
	buf := make([]byte, 4096)
	for {
		n, err := tty.Read(buf)
		out(buf[:n])
		if err != nil {
			break
		}
	}
	_ = cmd.Wait()
	close(r.ended)
}

// open opens a terminal in shop-web and returns it with the fixture.
func (r *fakeRuntime) open(t *testing.T) (*websocket.Conn, *agentRouteFixture) {
	t.Helper()
	r.ended, r.dir = make(chan struct{}), t.TempDir()
	f := newAgentRouteFixture(t, "agent-container")
	if err := f.DB.Containers().Save(t.Context(), &storage.HostSnapshot{HostID: f.HostID(t), ProjectID: f.ProjectID, ContentHash: "h", Payload: []byte("{}")},
		[]*storage.Container{{Runtime: "docker", ID: shopWeb, Name: "shop-web", Image: "nginx:1.27", State: "running"}}, nil, nil); err != nil {
		t.Fatal(err)
	}
	links := fakeStreamAgent(t, f.AgentID, func(hdr *v2pb.StreamHeader, stream io.ReadWriteCloser) { r.serve(t, stream, hdr.Metadata) })
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	RegisterV2TerminalRoute(engine, links, f.RBAC, recording.New(f.DB, t.TempDir(), true), share.NewHub())
	srv := httptest.NewServer(engine)
	t.Cleanup(srv.Close)
	ws, _, err := websocket.Dial(t.Context(), strings.Replace(srv.URL, "http", "ws", 1)+f.URL("/terminal/ws?container="+shopWeb),
		&websocket.DialOptions{HTTPHeader: http.Header{"Authorization": {"Bearer " + f.Token}}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ws.CloseNow() })
	typeInto(t, ws, `1{"columns":80,"rows":24}`)
	return ws, f
}

func typeInto(t *testing.T, ws *websocket.Conn, frame string) {
	t.Helper()
	if err := ws.Write(t.Context(), websocket.MessageBinary, []byte(frame)); err != nil {
		t.Fatal(err)
	}
}

// Leaving ends the shell and what it started, also what outlives a hangup, but
// not what nohup started, as on a host.
func TestTerminalContainer_Leaving(t *testing.T) {
	// Handled here, the hangup is not ignored in the shell, even if go test runs with nohup.
	hangup := make(chan os.Signal, 1)
	signal.Notify(hangup, syscall.SIGHUP)
	defer signal.Stop(hangup)
	r := &fakeRuntime{}
	ws, f := r.open(t)
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	if _, first, err := ws.Read(ctx); err != nil || !strings.HasPrefix(string(first), "4/") || !strings.HasSuffix(string(first), "sh") {
		t.Fatalf("first frame %q, %v", first, err)
	}
	// The terminal ends for a reader only when nobody has it open any more.
	// Both jobs write their line themselves, when the hangup cannot end them any more.
	typeInto(t, ws, "0nohup sh -c 'echo kept=$$ >/dev/tty; exec sleep 300' & (trap : HUP; echo rea''dy; while :; do sleep 1; done) & sleep 302\r")
	keptPID := regexp.MustCompile(`kept=(\d+)\r`)
	var out string
	for !strings.Contains(out, "ready") || !keptPID.MatchString(out) {
		_, data, err := ws.Read(ctx)
		if err != nil {
			t.Fatalf("%v after %q", err, out)
		}
		out += string(data[1:])
	}
	if strings.Contains(out, "platypus-shell") {
		t.Errorf("the user sees the line for the server: %q", out)
	}
	_ = ws.CloseNow()
	select {
	case <-r.ended:
	case <-ctx.Done():
		t.Fatal("something still runs in the container")
	}
	if pid, _ := strconv.Atoi(keptPID.FindStringSubmatch(out)[1]); syscall.Kill(pid, syscall.SIGKILL) != nil {
		t.Error("the job with nohup ended too")
	}
	var title string
	if err := f.DB.QueryRowContext(t.Context(), `SELECT title FROM terminal_recordings`).Scan(&title); err != nil || title != "shop-web (nginx:1.27)" {
		t.Errorf("the recording is called %q, %v", title, err)
	}
}

func TestTerminalContainer_NoShell(t *testing.T) {
	r := &fakeRuntime{refuse: "OCI runtime exec failed: exec failed: unable to start container process: exec: \"sh\": executable file not found in $PATH\r\n"}
	ws, _ := r.open(t)
	_, _, err := ws.Read(t.Context())
	if closed, ok := errors.AsType[websocket.CloseError](err); !ok || closed.Code != shellFailedCloseCode || closed.Reason != "shell_failed: the container has no shell" {
		t.Errorf("ended with %v", err)
	}
}

// A name that cannot be stored would leave the terminal without a recording.
func TestTerminalContainer_ShellName(t *testing.T) {
	for _, name := range []string{"/bin/\x00sh", "/bin/\xffsh", "/" + strings.Repeat("x", 300)} {
		r := &fakeRuntime{refuse: "platypus-shell 1 " + name + "\r\n"}
		ws, _ := r.open(t)
		_, first, err := ws.Read(t.Context())
		if closed, ok := errors.AsType[websocket.CloseError](err); !ok || closed.Code != shellFailedCloseCode {
			t.Errorf("%.20q: read %.20q, %v", name, first, err)
		}
	}
}

// A runtime that never answers is not left running.
func TestTerminalContainer_Silent(t *testing.T) {
	defer func(d time.Duration) { containerShellWait = d }(containerShellWait)
	containerShellWait = 50 * time.Millisecond
	r := &fakeRuntime{silent: true}
	ws, _ := r.open(t)
	_, _, err := ws.Read(t.Context())
	if closed, ok := errors.AsType[websocket.CloseError](err); !ok || closed.Reason != "shell_failed: the container did not answer in time" {
		t.Errorf("ended with %v", err)
	}
	select {
	case <-r.ended:
	case <-time.After(5 * time.Second):
		t.Error("it still runs")
	}
}
