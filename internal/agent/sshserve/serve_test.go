//go:build !windows

package sshserve

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/creack/pty"
	"golang.org/x/crypto/ssh"

	"github.com/WangYihang/Platypus/internal/agent/runas"
	"github.com/WangYihang/Platypus/internal/link"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// The ssh, scp and rsync of the system talk to Serve, which starts this test
// program as it does the agent. proxyCommand is this program as ProxyCommand.
const proxyCommand = "test-proxy"

func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == Command {
		os.Exit(Main(os.Args[2:]))
	}
	if len(os.Args) > 2 && os.Args[1] == proxyCommand {
		conn, err := net.Dial("unix", os.Args[2])
		if err != nil {
			os.Exit(1)
		}
		go func() { _, _ = io.Copy(conn, os.Stdin); _ = conn.(*net.UnixConn).CloseWrite() }()
		_, _ = io.Copy(os.Stdout, conn)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// host is a Platypus server with one host, as far as SSH needs it.
type host struct {
	t      *testing.T
	config string // of ssh
	// answer decides about what starts; nil allows all and records nothing.
	answer func(*v2pb.SshStart) *v2pb.SshAnswer

	mu     sync.Mutex
	starts []*v2pb.SshStart
	screen bytes.Buffer
	typed  bytes.Buffer
	sizes  []string
	ends   int
	served sync.WaitGroup
	links  []net.Conn

	portless atomic.Bool
}

func need(t *testing.T, programs ...string) {
	t.Helper()
	for _, p := range programs {
		if _, err := exec.LookPath(p); err != nil {
			t.Skip("needs " + p)
		}
	}
}

func newHost(t *testing.T, as *runas.User) *host {
	t.Helper()
	need(t, "ssh")
	dir, err := os.MkdirTemp("", "ssh") // short, for the socket
	if err != nil {
		t.Fatal(err)
	}
	h := &host{t: t, config: filepath.Join(dir, "config")}
	ctx, cancel := context.WithCancel(context.Background())
	if as != nil {
		ctx = runas.With(ctx, as)
	}
	l, err := net.Listen("unix", filepath.Join(dir, "s"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = l.Close()
		cancel()
		h.served.Wait()
		_ = os.RemoveAll(dir)
	})
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	text := "Host web-01\n  User platypus\n  ProxyCommand \"" + self + "\" " + proxyCommand + " " + filepath.Join(dir, "s") +
		"\n  StrictHostKeyChecking no\n  UserKnownHostsFile /dev/null\n  LogLevel ERROR\n"
	if err := os.WriteFile(h.config, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	go func() {
		for {
			client, err := l.Accept()
			if err != nil {
				return
			}
			server, agent := net.Pipe()
			h.mu.Lock()
			h.links = append(h.links, server)
			h.mu.Unlock()
			h.served.Go(func() {
				if err := (Host{NoForwarding: h.portless.Load()}).Serve(ctx, agent); err != nil {
					t.Errorf("Serve: %v", err)
					_ = agent.Close()
				}
			})
			h.served.Go(func() { h.relay(client, server) })
		}
	}()
	return h
}

// relay is the part of the server.
func (h *host) relay(client, agent net.Conn) {
	defer func() { _ = client.Close(); _ = agent.Close() }()
	var mu sync.Mutex
	send := func(f *v2pb.SshFrame) error {
		mu.Lock()
		defer mu.Unlock()
		return link.WriteFrame(agent, f)
	}
	h.served.Go(func() {
		buf := make([]byte, 8<<10)
		for {
			n, err := client.Read(buf)
			if n > 0 && send(&v2pb.SshFrame{Payload: &v2pb.SshFrame_Data{Data: buf[:n]}}) != nil || err != nil {
				_ = agent.Close()
				return
			}
		}
	})
	for {
		var f v2pb.SshFrame
		if link.ReadFrame(agent, &f) != nil {
			return
		}
		h.mu.Lock()
		answer := (*v2pb.SshAnswer)(nil)
		if s := f.GetStart(); s != nil {
			h.starts = append(h.starts, s)
			answer = &v2pb.SshAnswer{}
			if h.answer != nil {
				answer = h.answer(s)
			}
			answer.Id = s.GetId()
		}
		h.screen.Write(f.GetTerminal().GetOutput())
		h.typed.Write(f.GetTerminal().GetInput())
		if r := f.GetTerminal().GetResize(); r != nil {
			h.sizes = append(h.sizes, strconv.Itoa(int(r.Cols))+"x"+strconv.Itoa(int(r.Rows)))
		}
		if f.GetEnd() != nil {
			h.ends++
		}
		h.mu.Unlock()
		if answer != nil {
			// Not from here: the agent may be sending.
			go func() { _ = send(&v2pb.SshFrame{Payload: &v2pb.SshFrame_Answer{Answer: answer}}) }()
		}
		if b := f.GetData(); b != nil {
			if _, err := client.Write(b); err != nil {
				return
			}
		}
	}
}

func (h *host) cut() {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, l := range h.links {
		_ = l.Close()
	}
}

func (h *host) started() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	var all []string
	for _, s := range h.starts {
		all = append(all, strings.TrimSpace(strings.TrimPrefix(s.GetKind().String(), "KIND_")+" "+s.GetText()))
	}
	return strings.Join(all, "\n")
}

func (h *host) command(name string, args ...string) *exec.Cmd {
	return exec.CommandContext(h.t.Context(), name, append([]string{"-F", h.config}, args...)...)
}

// ssh runs a command on the host and returns what it wrote and its exit code.
func (h *host) ssh(stdin string, args ...string) (stdout, stderr string, code int) {
	h.t.Helper()
	cmd := h.command("ssh", args...)
	var out, errs bytes.Buffer
	cmd.Stdin, cmd.Stdout, cmd.Stderr = strings.NewReader(stdin), &out, &errs
	err := cmd.Run()
	if cmd.ProcessState == nil {
		h.t.Fatal(err)
	}
	return out.String(), errs.String(), cmd.ProcessState.ExitCode()
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(20 * time.Second); !ok(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("never: " + what)
		}
	}
}

func TestCommands(t *testing.T) {
	h := newHost(t, nil)
	for name, tc := range map[string]struct {
		stdin string
		args  []string
		out   string
		code  int
	}{
		"exit code":        {args: []string{"echo out; echo err >&2; exit 7"}, out: "out\n", code: 7},
		"input to its end": {stdin: "a\nb\n", args: []string{"wc -l"}, out: "2\n"},
		"a shell":          {stdin: "echo from $0; exit 3\n", out: "from ", code: 3},
		"a signal":         {args: []string{"kill -TERM $$"}, code: 255},
		"git's setting":    {args: []string{"-o", "SetEnv=GIT_PROTOCOL=version=2 LD_PRELOAD=/x", "web-01", "echo $GIT_PROTOCOL-$LD_PRELOAD"}, out: "version=2-\n"},
	} {
		t.Run(name, func(t *testing.T) {
			args := tc.args
			if len(args) < 2 {
				args = append([]string{"web-01"}, args...)
			}
			out, errs, code := h.ssh(tc.stdin, args...)
			if code != tc.code || !strings.HasPrefix(strings.TrimLeft(out, " "), tc.out) || tc.out == "" && out != "" {
				t.Errorf("wrote %q and %q, exit code %d", out, errs, code)
			}
		})
	}
	if _, errs, _ := h.ssh("", "web-01", "echo err >&2"); errs != "err\n" {
		t.Errorf("the error output is %q", errs)
	}
	many := "SetEnv="
	for i := range 120 {
		many += fmt.Sprintf(" LC_X%d=1", i)
	}
	if out, _, _ := h.ssh("", "-o", many, "web-01", "env | grep -c ^LC_X"); strings.TrimSpace(out) != "100" {
		t.Errorf("it took %q variables", out)
	}
	if s := h.started(); !strings.Contains(s, "COMMAND wc -l\n") || !strings.Contains(s, "SHELL") {
		t.Errorf("the server heard of\n%s", s)
	}
}

func tree(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	big := bytes.Repeat([]byte("0123456789abcdef"), 200<<10) // 3 MiB
	for name, content := range map[string][]byte{"big": big, "sub/näme with space": []byte("x"), "sub/empty": nil} {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, content, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func same(t *testing.T, a, b string) {
	t.Helper()
	if out, err := exec.CommandContext(t.Context(), "diff", "-r", a, b).CombinedOutput(); err != nil {
		t.Errorf("not the same: %v\n%s", err, out)
	}
}

func TestFiles(t *testing.T) {
	h := newHost(t, nil)
	from, dir := tree(t), t.TempDir()
	run := func(t *testing.T, cmd *exec.Cmd) {
		t.Helper()
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
	}
	t.Run("scp", func(t *testing.T) {
		need(t, "scp")
		there, back := filepath.Join(dir, "there"), filepath.Join(dir, "back")
		run(t, h.command("scp", "-r", from, "web-01:"+there))
		run(t, h.command("scp", "-r", "web-01:"+there, back))
		same(t, from, back)
		if !strings.Contains(h.started(), "SFTP") {
			t.Errorf("the server heard of\n%s", h.started())
		}
	})
	t.Run("a relative path is in the home", func(t *testing.T) {
		need(t, "scp")
		t.Setenv("HOME", dir)
		run(t, h.command("scp", "-r", from, "web-01:mine"))
		same(t, from, filepath.Join(dir, "mine"))
	})
	t.Run("rsync", func(t *testing.T) {
		need(t, "rsync")
		there, back := filepath.Join(dir, "r-there"), filepath.Join(dir, "r-back")
		ssh := "ssh -F " + h.config
		run(t, exec.CommandContext(t.Context(), "rsync", "-a", "-e", ssh, from+"/", "web-01:"+there+"/"))
		run(t, exec.CommandContext(t.Context(), "rsync", "-a", "-e", ssh, "web-01:"+there+"/", back+"/"))
		same(t, from, back)
		if !strings.Contains(h.started(), "COMMAND rsync --server") {
			t.Errorf("the server heard of\n%s", h.started())
		}
	})
}

// onTerminal starts ssh on a terminal of its own.
func (h *host) onTerminal(size *pty.Winsize, args ...string) (*exec.Cmd, *os.File, func() string) {
	h.t.Helper()
	cmd := h.command("ssh", args...)
	cmd.Env = append(os.Environ(), "TERM=vt100")
	tty, err := pty.StartWithSize(cmd, size)
	if err != nil {
		h.t.Fatal(err)
	}
	var mu sync.Mutex
	var out bytes.Buffer
	go func() {
		buf := make([]byte, 4<<10)
		for {
			n, err := tty.Read(buf)
			mu.Lock()
			out.Write(buf[:n])
			mu.Unlock()
			if err != nil {
				return
			}
		}
	}()
	h.t.Cleanup(func() { _ = cmd.Process.Kill(); _ = tty.Close() })
	return cmd, tty, func() string { mu.Lock(); defer mu.Unlock(); return out.String() }
}

func TestTerminal(t *testing.T) {
	h := newHost(t, nil)
	h.answer = func(s *v2pb.SshStart) *v2pb.SshAnswer { return &v2pb.SshAnswer{Record: s.GetTerminal()} }
	cmd, tty, out := h.onTerminal(&pty.Winsize{Cols: 111, Rows: 33}, "-L", h.config+".l:db.internal:5432", "web-01")
	type_ := func(s string) {
		if _, err := io.WriteString(tty, s); err != nil {
			t.Fatal(err)
		}
	}
	type_("stty size; echo term=$TERM; echo rea''dy\n")
	eventually(t, "the size, the kind of terminal and the shell", func() bool {
		s := out()
		return strings.Contains(s, "33 111") && strings.Contains(s, "term=vt100") && strings.Contains(s, "ready")
	})
	if err := pty.Setsize(tty, &pty.Winsize{Cols: 122, Rows: 44}); err != nil {
		t.Fatal(err)
	}
	h.eventuallySized("122x44")
	type_("stty size; sleep 100; echo cod''e=$?\n")
	eventually(t, "the new size", func() bool { return strings.Contains(out(), "44 122") })
	// What ssh is refused, its person sees.
	if conn, err := net.Dial("unix", h.config+".l"); err == nil {
		_ = conn.Close()
	}
	eventually(t, "why -L ends", func() bool { return strings.Contains(out(), "reaches only localhost") })
	type_("\x03")
	type_("echo aga''in; exit 5\n")
	eventually(t, "Ctrl+C", func() bool { return strings.Contains(out(), "again") })
	_ = cmd.Wait()
	if code := cmd.ProcessState.ExitCode(); code != 5 {
		t.Errorf("exit code %d", code)
	}
	eventually(t, "the end", func() bool { h.mu.Lock(); defer h.mu.Unlock(); return h.ends == 1 })
	h.mu.Lock()
	defer h.mu.Unlock()
	if s := h.starts[0]; !s.GetTerminal() || s.GetCols() != 111 || s.GetRows() != 33 {
		t.Errorf("began as %v", s)
	}
	if !strings.Contains(h.screen.String(), "ready") || !strings.Contains(h.typed.String(), "exit 5") {
		t.Errorf("recorded %q and %q", h.screen.String(), h.typed.String())
	}
}

func (h *host) eventuallySized(size string) {
	h.t.Helper()
	eventually(h.t, "size "+size, func() bool { h.mu.Lock(); defer h.mu.Unlock(); return slices.Contains(h.sizes, size) })
}

// The person reads what the server says about the session, a program does not.
func TestNotice(t *testing.T) {
	h := newHost(t, nil)
	h.answer = func(*v2pb.SshStart) *v2pb.SshAnswer { return &v2pb.SshAnswer{Notice: "this session is not recorded"} }
	if out, errs, code := h.ssh("", "-tt", "web-01", "echo ran"); code != 0 || !strings.Contains(out, "ran") || !strings.Contains(errs, "Platypus: this session is not recorded") {
		t.Errorf("on a terminal: exit code %d, %q, %q", code, out, errs)
	}
	if out, errs, _ := h.ssh("", "web-01", "echo ran"); out != "ran\n" || errs != "" {
		t.Errorf("without a terminal: %q, %q", out, errs)
	}
}

// What the server refuses does not start, and the client says why.
func TestRefused(t *testing.T) {
	h := newHost(t, nil)
	h.answer = func(*v2pb.SshStart) *v2pb.SshAnswer { return &v2pb.SshAnswer{Refused: "the recording cannot begin"} }
	file := filepath.Join(t.TempDir(), "ran")
	_, errs, code := h.ssh("", "web-01", "touch "+file)
	if code != 255 || !strings.Contains(errs, "the recording cannot begin") {
		t.Errorf("exit code %d, %q", code, errs)
	}
	if _, err := os.Stat(file); err == nil {
		t.Error("the command ran")
	}
	if _, errs, code := h.ssh("", "-o", "LogLevel=INFO", "-W", "localhost:1", "web-01"); code == 0 || !strings.Contains(errs, "the recording cannot begin") {
		t.Errorf("a port: exit code %d, %q", code, errs)
	}
}

// The sockets of the host are its own, as its ports are.
func TestSocketOfTheHost(t *testing.T) {
	h := newHost(t, nil)
	here, there := h.config+".here", h.config+".there"
	l, err := net.Listen("unix", there)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	go func() {
		for c, err := l.Accept(); err == nil; c, err = l.Accept() {
			_, _ = io.WriteString(c, "reached")
			_ = c.Close()
		}
	}()
	cmd := h.command("ssh", "-N", "-L", here+":"+there, "web-01")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }()
	eventually(t, "the socket", func() bool {
		c, err := net.Dial("unix", here)
		if err != nil {
			return false
		}
		defer func() { _ = c.Close() }()
		got, _ := io.ReadAll(c)
		return string(got) == "reached"
	})
	if !strings.Contains(h.started(), "CONNECT "+there) {
		t.Errorf("the server heard of\n%s", h.started())
	}
}

func TestPorts(t *testing.T) {
	h := newHost(t, nil)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() { _, _ = io.Copy(c, c); _ = c.Close() }()
		}
	}()
	_, port, _ := net.SplitHostPort(l.Addr().String())
	if out, errs, _ := h.ssh("hello", "-W", "localhost:"+port, "web-01"); out != "hello" {
		t.Errorf("got %q, %q", out, errs)
	}
	if !strings.Contains(h.started(), "CONNECT localhost:"+port) {
		t.Errorf("the server heard of\n%s", h.started())
	}
	for _, target := range []string{"10.0.0.1:80", "example.com:80", "169.254.169.254:80", "0.0.0.0:80"} {
		if _, errs, code := h.ssh("", "-o", "LogLevel=INFO", "-W", target, "web-01"); code == 0 || !strings.Contains(errs, "only localhost") {
			t.Errorf("%s: exit code %d, %q", target, code, errs)
		}
	}
	h.portless.Store(true) // the agent runs with --no-forwarding
	for _, target := range []string{"localhost:" + port, h.config} {
		if _, errs, code := h.ssh("", "-o", "LogLevel=INFO", "-W", target, "web-01"); code == 0 || !strings.Contains(errs, "--no-forwarding") {
			t.Errorf("%s with --no-forwarding: exit code %d, %q", target, code, errs)
		}
	}
	if out, errs, _ := h.ssh("", "web-01", "echo here"); out != "here\n" {
		t.Errorf("a command with --no-forwarding: %q, %q", out, errs)
	}
}

func gone(pid string) bool {
	if _, err := os.Stat("/proc/self"); err == nil {
		status, err := os.ReadFile("/proc/" + strings.TrimSpace(pid) + "/stat")
		return err != nil || strings.Contains(string(status), ") Z ")
	}
	return exec.Command("kill", "-0", strings.TrimSpace(pid)).Run() != nil
}

// Programs that do not listen to a hangup: %s gets the ids of their processes.
const (
	deaf = `trap "" HUP; sleep 1000 & echo $$ $! >%[1]s.new; mv %[1]s.new %[1]s; while :; do sleep 1000; done`
	// Only the child, of which nothing shows when the shell has ended.
	deafChild = `(trap "" HUP; exec sleep 1000) >/dev/null 2>&1 </dev/null & echo $$ $! >%[1]s.new; mv %[1]s.new %[1]s; while :; do sleep 1000; done`
	// It writes all the time.
	deafAndLoud = `trap "" HUP PIPE; sleep 1000 & echo $$ $! >%[1]s.new; mv %[1]s.new %[1]s; while :; do echo loud; done 2>/dev/null`
)

func noneRuns(t *testing.T, pids []byte) {
	t.Helper()
	if len(bytes.Fields(pids)) != 2 {
		t.Fatalf("the program wrote %q", pids)
	}
	for pid := range strings.FieldsSeq(string(pids)) {
		eventually(t, "process "+pid+" ends", func() bool { return gone(pid) })
	}
}

// Nothing is left on the host when the connection breaks, not even what does
// not listen to a hangup.
func TestNothingIsLeftAfterACut(t *testing.T) {
	for name, line := range map[string]string{"deaf": deaf, "deaf child": deafChild} {
		for _, args := range [][]string{{"web-01"}, {"-t", "web-01"}} {
			t.Run(fmt.Sprint(name, args), func(t *testing.T) {
				t.Parallel()
				leavesNothing(t, line, args...)
			})
		}
	}
}

func leavesNothing(t *testing.T, line string, args ...string) {
	t.Helper()
	h := newHost(t, nil)
	file := filepath.Join(t.TempDir(), "pids")
	args = append(args, fmt.Sprintf(line, file))
	var cmd *exec.Cmd
	if args[0] == "-t" {
		cmd, _, _ = h.onTerminal(&pty.Winsize{Cols: 80, Rows: 24}, args...)
	} else {
		cmd = h.command("ssh", args...)
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
	}
	eventually(t, "the command runs", func() bool { _, err := os.Stat(file); return err == nil })
	pids, _ := os.ReadFile(file)
	h.cut()
	h.served.Wait() // Serve returns after everything has ended
	noneRuns(t, pids)
	_ = cmd.Wait()
}

// clientConn is a wire as the SSH library wants it.
type clientConn struct {
	net.Conn
	w *wire
}

func (c clientConn) Read(p []byte) (int, error)  { return c.w.Read(p) }
func (c clientConn) Write(p []byte) (int, error) { return c.w.Write(p) }
func (c clientConn) Close() error                { return c.w.Close() }
func (c clientConn) RemoteAddr() net.Addr        { return &net.TCPAddr{} }

// Nor when the agent itself is gone, or when a signal ends the process.
func TestNothingIsLeftWithoutTheAgent(t *testing.T) {
	for name, end := range map[string]func(cmd *exec.Cmd, in, out io.Closer){
		"nobody reads": func(_ *exec.Cmd, in, out io.Closer) { _ = out.Close(); _ = in.Close() },
		"Ctrl+C":       func(cmd *exec.Cmd, _, _ io.Closer) { _ = cmd.Process.Signal(os.Interrupt) },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			self, err := os.Executable()
			if err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command(self, Command)
			in, err := cmd.StdinPipe()
			if err != nil {
				t.Fatal(err)
			}
			out, err := cmd.StdoutPipe()
			if err != nil {
				t.Fatal(err)
			}
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			said, toClient := io.Pipe()
			conn := &wire{out: in, data: said}
			go func() {
				for {
					var f v2pb.SshFrame
					if err := link.ReadFrame(out, &f); err != nil {
						_ = toClient.CloseWithError(err)
						return
					}
					if s := f.GetStart(); s != nil {
						_ = conn.send(&v2pb.SshFrame{Payload: &v2pb.SshFrame_Answer{Answer: &v2pb.SshAnswer{Id: s.GetId()}}})
					}
					_, _ = toClient.Write(f.GetData())
				}
			}()
			c, channels, requests, err := ssh.NewClientConn(clientConn{w: conn}, "", &ssh.ClientConfig{HostKeyCallback: ssh.InsecureIgnoreHostKey()}) //nolint:gosec // G106: a test
			if err != nil {
				t.Fatal(err)
			}
			client := ssh.NewClient(c, channels, requests)
			defer func() { _ = client.Close() }()
			session, err := client.NewSession()
			if err != nil {
				t.Fatal(err)
			}
			session.Stdout = io.Discard
			file := filepath.Join(t.TempDir(), "pids")
			if err := session.Start(fmt.Sprintf(deafAndLoud, file)); err != nil {
				t.Fatal(err)
			}
			eventually(t, "the command runs", func() bool { _, err := os.Stat(file); return err == nil })
			pids, _ := os.ReadFile(file)
			end(cmd, in, out)
			_ = cmd.Wait()
			noneRuns(t, pids)
		})
	}
}

// Cron starts the agent with SHELL=/bin/sh, whatever the user of it logs in with.
func TestTheLoginShellCounts(t *testing.T) {
	need(t, "getent")
	line, err := exec.CommandContext(t.Context(), "getent", "passwd", strconv.Itoa(os.Geteuid())).Output()
	if err != nil {
		t.Skip("the host does not know who runs this test")
	}
	want := strings.TrimSpace(string(line[bytes.LastIndexByte(line, ':')+1:]))
	if base := filepath.Base(want); base == "nologin" || base == "false" || want == "" {
		t.Skip("who runs this test has no shell")
	}
	cron := filepath.Join(t.TempDir(), "sh")
	if err := os.Symlink("/bin/sh", cron); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SHELL", cron)
	if out, errs, _ := newHost(t, nil).ssh("", "web-01", "echo $SHELL"); out != want+"\n" {
		t.Errorf("the shell is %q, want %q; %s", out, want, errs)
	}
}

// As a user of the host: its ids and groups for commands and files, and nothing
// of the agent. The account needs no shell to log in with.
func TestAsAUser(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("needs root")
	}
	who, err := user.Lookup("nobody")
	if err != nil {
		t.Skip("needs the user nobody")
	}
	u, err := runas.Lookup(t.Context(), "nobody")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("SECRET_OF_THE_AGENT", "x")
	h := newHost(t, u)
	out, errs, code := h.ssh("", "web-01", "id -u; id -g; id -G; echo $USER $SECRET_OF_THE_AGENT; cat /etc/shadow")
	if want := who.Uid + "\n" + who.Gid + "\n" + who.Gid + "\nnobody\n"; out != want || code == 0 || !strings.Contains(errs, "denied") {
		t.Errorf("got %q, want %q; %q", out, want, errs)
	}
	need(t, "scp")
	secret := filepath.Join(t.TempDir(), "secret")
	if err := os.WriteFile(secret, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := h.command("scp", "-q", "web-01:/etc/shadow", secret+"2").CombinedOutput(); err == nil {
		t.Errorf("read a file of root: %s", out)
	}
	if out, err := h.command("scp", "-q", secret, "web-01:/etc/platypus-test").CombinedOutput(); err == nil {
		_ = os.Remove("/etc/platypus-test")
		t.Errorf("wrote where only root may: %s", out)
	}
}

// Only a user with ids that are not root's is one.
func TestBecomeRefuses(t *testing.T) {
	for _, ids := range [][]string{{"0", "0"}, {"1"}, {"x", "1"}, {"-1", "1"}, {"4294967295", "1"}, {"1", "4294967295"}} {
		if err := become(ids); err == nil {
			t.Fatalf("%v is a user", ids)
		}
	}
}

// The server hears which user the client named, in a form that it can send.
func TestNamedUser(t *testing.T) {
	h := newHost(t, nil)
	for named, want := range map[string]string{"": "platypus", "root": "root", "a\tb": "a\tb", "x\xff": "x\uFFFD", strings.Repeat("y", 300): strings.Repeat("y", maxUser)} {
		args := []string{"web-01", "true"}
		if named != "" {
			args = append([]string{"-o", "User=" + named}, args...)
		}
		if _, errs, code := h.ssh("", args...); code != 0 {
			t.Logf("this ssh refuses %q: %s", named, errs)
			continue
		}
		h.mu.Lock()
		last := h.starts[len(h.starts)-1]
		h.mu.Unlock()
		if last.User == nil || last.GetUser() != want {
			t.Errorf("%q: the server heard %q", named, last.GetUser())
		}
	}
}
