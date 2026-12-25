//go:build !windows

package plugin_test

import (
	"bytes"
	"cmp"
	"net"
	"os"
	"os/user"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/WangYihang/Platypus/internal/agent"
	"github.com/WangYihang/Platypus/internal/agent/plugin/bridge"
	"github.com/WangYihang/Platypus/internal/agent/runas"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/pluginbundle"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// testUser is whom the calls are done as: as root another user, by default
// nobody. PLATYPUS_TEST_USER names one of the host, for trials.
func testUser(t *testing.T) (name string, switches bool) {
	t.Helper()
	if os.Geteuid() == 0 {
		return cmp.Or(os.Getenv("PLATYPUS_TEST_USER"), "nobody"), true
	}
	u, err := user.Current()
	if err != nil {
		t.Skip(err)
	}
	return u.Username, false
}

// asUserAgent is an agent with the real sys-process, at the end of a link.
func asUserAgent(t *testing.T) *link.Session {
	t.Helper()
	reg := installSysProcess(t, []pluginbundle.CapabilityID{"exec", "process"})
	near, far := net.Pipe()
	server, err := link.NewClientSession(near)
	if err != nil {
		t.Fatal(err)
	}
	agentSess, err := link.NewServerSession(far)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = server.Close(); _ = agentSess.Close() })
	go func() {
		_ = agent.ServeLink(t.Context(), agentSess, agent.AgentHandlerDeps{
			RPC:          agent.AgentRPCHandlers{Exec: bridge.Exec(reg)},
			PluginStream: reg.DispatchStream,
		})
	}()
	return server
}

func openAs(t *testing.T, s *link.Session, user string, typ v2pb.StreamType, req proto.Message) interface {
	Read([]byte) (int, error)
	Write([]byte) (int, error)
	Close() error
} {
	t.Helper()
	inner, err := proto.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	meta, err := proto.Marshal(&v2pb.AsUserRequest{User: user, Type: typ, Metadata: inner})
	if err != nil {
		t.Fatal(err)
	}
	stream, err := s.OpenContext(t.Context(), v2pb.StreamType_STREAM_TYPE_AS_USER, meta, "test")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = stream.Close() })
	return stream
}

func execAs(t *testing.T, s *link.Session, user string, req *v2pb.ExecRequest) *v2pb.RpcResponse {
	t.Helper()
	return callAs(t, s, user, &v2pb.RpcRequest{Payload: &v2pb.RpcRequest_Exec{Exec: req}})
}

func callAs(t *testing.T, s *link.Session, user string, req *v2pb.RpcRequest) *v2pb.RpcResponse {
	t.Helper()
	stream := openAs(t, s, user, v2pb.StreamType_STREAM_TYPE_RPC, nil)
	_ = link.WriteFrame(stream, req) // an agent that refuses may have closed it
	var resp v2pb.RpcResponse
	if err := link.ReadFrame(stream, &resp); err != nil {
		t.Fatal(err)
	}
	return &resp
}

func shell(script string) *v2pb.ExecRequest {
	return &v2pb.ExecRequest{Command: "/bin/sh", Args: []string{"-c", script}, TimeoutMs: 20_000}
}

func TestAsUser_Exec(t *testing.T) {
	t.Setenv("PLATYPUS_SECRET", "hunter2")
	name, switches := testUser(t)
	s := asUserAgent(t)
	secret := filepath.Join(t.TempDir(), "secret")
	if err := os.WriteFile(secret, []byte("s3"), 0o600); err != nil {
		t.Fatal(err)
	}
	req := shell(`id -u; id -G | wc -w; echo "$USER $LOGNAME $X"; env; pwd; umask; grep CapEff /proc/self/status; cat "$1"; exit 3`)
	req.Args, req.Env = append(req.Args, "sh", secret), map[string]string{"X": "1"}
	out := execAs(t, s, name, req)
	e := out.GetExec()
	text := string(e.GetStdout())
	t.Logf("%s%s", text, e.GetStderr())
	if out.GetError() != "" || e.GetError() != "" || e.GetExitCode() != 3 || !strings.Contains(text, name+" "+name+" 1\n") || strings.Contains(text, "hunter2") {
		t.Fatalf("got %v", out)
	}
	if switches && (strings.HasPrefix(text, "0\n") || strings.Contains(text, "s3") || strings.Contains(text, "CapEff:") && !strings.Contains(text, "CapEff:\t0000000000000000")) {
		t.Fatalf("it did not run as %s: %s", name, text)
	}
	// Without the user the same agent still runs as itself.
	plain, err := link.CallRPC(t.Context(), s, &v2pb.RpcRequest{Payload: &v2pb.RpcRequest_Exec{Exec: shell("id -u; echo $PLATYPUS_SECRET")}}, "")
	if err != nil || switches && string(plain.GetExec().GetStdout()) != "0\nhunter2\n" {
		t.Fatalf("got %v, %v", plain, err)
	}
}

// An agent started by hand has the terminal of who did it. A command of another
// user is in a session of its own, so it cannot open that one.
func TestAsUser_ExecHasItsOwnSession(t *testing.T) {
	name, switches := testUser(t)
	if _, err := os.Stat("/proc/self/stat"); err != nil || !switches {
		t.Skip("needs root and /proc")
	}
	e := execAs(t, asUserAgent(t), name, shell(`echo $$; cut -d " " -f 6 /proc/$$/stat`)).GetExec()
	if f := strings.Fields(string(e.GetStdout())); len(f) != 2 || f[0] != f[1] {
		t.Fatalf("process and session: %q%s", f, e.GetStderr())
	}
}

// The end of the time kills all that the command started, as another user too.
func TestAsUser_ExecTimeout(t *testing.T) {
	name, _ := testUser(t)
	req := shell("sleep 30 & sleep 30")
	req.TimeoutMs = 500
	began := time.Now()
	e := execAs(t, asUserAgent(t), name, req).GetExec()
	if !strings.Contains(string(e.GetStderr()), "timed out") || time.Since(began) > 5*time.Second {
		t.Fatalf("after %s: %v", time.Since(began), e)
	}
}

func readProcess(t *testing.T, stream interface{ Read([]byte) (int, error) }) (out string, code int32) {
	t.Helper()
	var opened v2pb.ProcessOpenResponse
	if err := link.ReadFrame(stream, &opened); err != nil || opened.GetError() != "" {
		t.Fatalf("open: %v, %v", &opened, err)
	}
	var b bytes.Buffer
	for {
		var f v2pb.ProcessFrame
		if err := link.ReadFrame(stream, &f); err != nil {
			t.Fatalf("%v after %s", err, b.String())
		}
		b.Write(f.GetStdout())
		b.Write(f.GetStderr())
		if x := f.GetExit(); x != nil {
			return b.String(), x.GetCode()
		}
	}
}

func TestAsUser_Terminal(t *testing.T) {
	name, switches := testUser(t)
	s := asUserAgent(t)
	for _, pty := range []bool{true, false} {
		req := &v2pb.ProcessOpenRequest{Command: "/bin/sh", Args: []string{"-c", `echo "uid=$(id -u) $USER"; tty && : <>"$(tty)" && echo reopened; stty size; exit 4`}, Pty: pty, Cols: 91, Rows: 33}
		out, code := readProcess(t, openAs(t, s, name, v2pb.StreamType_STREAM_TYPE_PROCESS_OPEN, req))
		t.Log(out)
		if code != 4 || !strings.Contains(out, name) || switches && strings.Contains(out, "uid=0 ") ||
			pty && (!strings.Contains(out, "reopened") || !strings.Contains(out, "33 91")) {
			t.Fatalf("pty %v: code %d: %s", pty, code, out)
		}
	}
}

// What cannot be done as the user is refused, and nothing runs.
func TestAsUser_Refused(t *testing.T) {
	s := asUserAgent(t)
	name, _ := testUser(t)
	mark := filepath.Join(t.TempDir(), "ran")
	touch := &v2pb.ProcessOpenRequest{Command: "touch", Args: []string{mark}}
	for user, code := range map[string]string{
		"no-such-user": runas.CodeNoSuchUser, "": runas.CodeBadName, "0": runas.CodeBadName, "+0": runas.CodeBadName, "-G": runas.CodeBadName,
	} {
		if resp := execAs(t, s, user, &v2pb.ExecRequest{Command: "touch", Args: []string{mark}}); resp.GetError() != code || resp.GetExec() != nil {
			t.Errorf("command as %q: %v", user, resp)
		}
		var rej v2pb.StreamReject
		if err := link.ReadFrame(openAs(t, s, user, v2pb.StreamType_STREAM_TYPE_PROCESS_OPEN, touch), &rej); err != nil || rej.GetCode() != code {
			t.Errorf("terminal as %q: %v, %v", user, &rej, err)
		}
	}
	// Even an answer type that the server expects says so in its error.
	var opened v2pb.ProcessOpenResponse
	if err := link.ReadFrame(openAs(t, s, "no-such-user", v2pb.StreamType_STREAM_TYPE_PROCESS_OPEN, touch), &opened); err != nil || !strings.Contains(opened.GetError(), "no-such-user") || opened.GetPid() != 0 {
		t.Errorf("got %v, %v", &opened, err)
	}
	for v, label := range v2pb.StreamType_name {
		typ := v2pb.StreamType(v)
		if typ == v2pb.StreamType_STREAM_TYPE_PROCESS_OPEN || typ == v2pb.StreamType_STREAM_TYPE_RPC {
			continue
		}
		var rej v2pb.StreamReject
		if err := link.ReadFrame(openAs(t, s, name, typ, &v2pb.AsUserRequest{User: "root", Type: v2pb.StreamType_STREAM_TYPE_PROCESS_OPEN}), &rej); err != nil || rej.GetCode() != "unsupported_type" {
			t.Errorf("%s: %v, %v", label, &rej, err)
		}
	}
	for _, req := range []*v2pb.RpcRequest{
		{Payload: &v2pb.RpcRequest_ListDir{ListDir: &v2pb.ListDirRequest{Path: "/"}}},
		{Payload: &v2pb.RpcRequest_Delete{Delete: &v2pb.DeleteRequest{Path: mark}}},
		{Payload: &v2pb.RpcRequest_PluginCall{PluginCall: &v2pb.PluginCallRequest{PluginId: "com.platypus.sys-process", Method: "exec"}}},
		{},
	} {
		if resp := callAs(t, s, name, req); resp.GetError() == "" || resp.GetPayload() != nil {
			t.Errorf("%v: %v", req, resp)
		}
	}
	if _, err := os.Stat(mark); err == nil {
		t.Error("a refused command ran")
	}
}

// The second barrier: a plugin that works with the agent's rights gets nothing
// in a call as a user, however the call got there.
func TestAsUser_HostFunctionsOfTheAgent(t *testing.T) {
	name, _ := testUser(t)
	u, err := runas.Lookup(t.Context(), name)
	if err != nil {
		t.Fatal(err)
	}
	reg := installSysFilesRead(t)
	req := &v2pb.PluginCallRequest{PluginId: "com.platypus.sys-files-read", Method: "stat", Payload: []byte(`{"path":"/etc/passwd"}`)}
	if r := reg.Invoke(t.Context(), req); strings.Contains(r.String(), "only as the agent") || r.GetError() != "" {
		t.Fatalf("as the agent: %v", r)
	}
	if r := reg.Invoke(runas.With(t.Context(), u), req); !strings.Contains(r.String()+string(r.GetPayload()), "works only as the agent, not as "+name) {
		t.Fatalf("as %s: %v", name, r)
	}
}
