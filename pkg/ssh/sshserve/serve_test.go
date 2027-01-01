//go:build !windows

package sshserve

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/creack/pty"
)

// The ssh, scp, sftp and rsync of the system talk to Serve in this process, with
// this program as ProxyCommand.
const proxyCommand = "test-proxy"

func TestMain(m *testing.M) {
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

// host runs Serve for each connection of ssh.
type host struct {
	t      *testing.T
	config string // of ssh
	served sync.WaitGroup
	cancel context.CancelFunc

	mu     sync.Mutex
	asked  []Request
	ends   []End
	errs   []error
	conns  []net.Conn
	screen bytes.Buffer
	typed  bytes.Buffer
	sizes  []string
}

func need(t *testing.T, programs ...string) {
	t.Helper()
	for _, p := range programs {
		if _, err := exec.LookPath(p); err != nil {
			t.Skipf("needs %s", p)
		}
	}
}

// newHost notes what Serve asks and tells. o decides if it has an Allow.
func newHost(t *testing.T, o Options) *host {
	t.Helper()
	need(t, "ssh")
	dir, err := os.MkdirTemp("", "ssh") // short, for the socket
	if err != nil {
		t.Fatal(err)
	}
	h := &host{t: t, config: filepath.Join(dir, "config")}
	ctx, cancel := context.WithCancel(context.Background())
	h.cancel = cancel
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
	text := "Host web-01\n  User nobody-in-particular\n  ProxyCommand \"" + self + "\" " + proxyCommand + " " + filepath.Join(dir, "s") +
		"\n  StrictHostKeyChecking no\n  UserKnownHostsFile /dev/null\n  LogLevel ERROR\n"
	if err := os.WriteFile(h.config, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	o.Allow = h.noting(o.Allow)
	h.served.Go(func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			h.mu.Lock()
			h.conns = append(h.conns, conn)
			h.mu.Unlock()
			h.served.Go(func() {
				err := Serve(ctx, conn, o)
				h.mu.Lock()
				defer h.mu.Unlock()
				h.errs = append(h.errs, err)
			})
		}
	})
	return h
}

func (h *host) noting(allow func(context.Context, Request) (Watch, error)) func(context.Context, Request) (Watch, error) {
	note := func(f func()) { h.mu.Lock(); defer h.mu.Unlock(); f() }
	return func(ctx context.Context, r Request) (w Watch, err error) {
		note(func() { h.asked = append(h.asked, r) })
		if allow != nil {
			if w, err = allow(ctx, r); err != nil {
				return w, err
			}
		}
		if w.Output == nil {
			w.Output = func(p []byte) { note(func() { h.screen.Write(p) }) }
		}
		if w.Input == nil {
			w.Input = func(p []byte) { note(func() { h.typed.Write(p) }) }
		}
		w.Resize = func(cols, rows uint16) { note(func() { h.sizes = append(h.sizes, fmt.Sprintf("%dx%d", cols, rows)) }) }
		ended := w.Ended
		w.Ended = func(e End) {
			note(func() { h.ends = append(h.ends, e) })
			if ended != nil {
				ended(e)
			}
		}
		return w, nil
	}
}

func (h *host) cut() {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, c := range h.conns {
		_ = c.Close()
	}
}

func (h *host) requests() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	var all []string
	for _, r := range h.asked {
		all = append(all, r.Kind.String()+" "+r.Text)
	}
	return strings.Join(all, "\n") + "\n"
}

func (h *host) ended() []End {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Clone(h.ends)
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

// over waits until Serve has returned for each connection.
func (h *host) over() {
	h.t.Helper()
	eventually(h.t, "Serve returns", func() bool { h.mu.Lock(); defer h.mu.Unlock(); return len(h.errs) == len(h.conns) })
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

func TestCommands(t *testing.T) {
	h := newHost(t, Options{})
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
		"what it leaves":   {args: []string{"(sleep 0.3; echo late) & echo now"}, out: "now\nlate\n"},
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
	for i := range maxEnv + 20 {
		many += fmt.Sprintf(" LC_X%d=1", i)
	}
	if out, _, _ := h.ssh("", "-o", many, "web-01", "env | grep -c ^LC_X"); strings.TrimSpace(out) != strconv.Itoa(maxEnv) {
		t.Errorf("it took %q variables", out)
	}
	if s := h.requests(); !strings.Contains(s, "command wc -l\n") || !strings.Contains(s, "shell /") {
		t.Errorf("it asked for\n%s", s)
	}
	h.over()
	ends := h.ended()
	if len(ends) != len(h.asked) || !slices.Contains(ends, End{Code: 7}) || !slices.Contains(ends, End{Code: -1, Signal: "TERM"}) {
		t.Errorf("%d requests, ended: %v", len(h.asked), ends)
	}
}

// Serve uses what the caller gives, and not the state of this process.
func TestSurroundings(t *testing.T) {
	home, here := t.TempDir(), t.TempDir()
	t.Chdir(here)
	t.Setenv("SECRET", "x")
	h := newHost(t, Options{Home: home, Env: []string{"PATH=" + os.Getenv("PATH"), "MINE=1", "SHELL=/sbin/nologin"}, Shell: "/bin/sh"})
	out, errs, _ := h.ssh("", "web-01", "pwd -P; echo $MINE-$SECRET-$SHELL-$0")
	if real, _ := filepath.EvalSymlinks(home); out != real+"\n1--/bin/sh-/bin/sh\n" {
		t.Errorf("%q, %q", out, errs)
	}
	need(t, "scp")
	if err := os.WriteFile("file", []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := h.command("scp", "file", "web-01:sent").CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if got, err := os.ReadFile(filepath.Join(home, "sent")); err != nil || string(got) != "x" {
		t.Errorf("a relative path of SFTP: %q, %v", got, err)
	}
	if now, _ := os.Getwd(); now != here {
		t.Errorf("the process is in %s now", now)
	}
}

func TestTheUsualShell(t *testing.T) {
	usual := usualShell(nil)
	for env, want := range map[string]string{"SHELL=/bin/sh": "/bin/sh", "SHELL=/sbin/nologin": usual, "SHELL=/bin/false": usual, "SHELL=/no/such": usual, "SHELL=": usual} {
		if got := usualShell([]string{env}); got != want {
			t.Errorf("%s: %s, want %s", env, got, want)
		}
	}
}

func someFiles(t *testing.T) string {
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

func TestFiles(t *testing.T) {
	h := newHost(t, Options{})
	from, dir := someFiles(t), t.TempDir()
	run := func(t *testing.T, cmd *exec.Cmd) {
		t.Helper()
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
	}
	same := func(t *testing.T, to string) {
		t.Helper()
		run(t, exec.CommandContext(t.Context(), "diff", "-r", from, to))
	}
	t.Run("scp", func(t *testing.T) {
		need(t, "scp")
		there, back := filepath.Join(dir, "there"), filepath.Join(dir, "back")
		run(t, h.command("scp", "-r", from, "web-01:"+there))
		run(t, h.command("scp", "-r", "web-01:"+there, back))
		same(t, back)
		if !strings.Contains(h.requests(), "sftp \n") {
			t.Errorf("it asked for\n%s", h.requests())
		}
	})
	t.Run("sftp", func(t *testing.T) {
		need(t, "sftp")
		cmd := h.command("sftp", "-b", "-", "web-01")
		cmd.Stdin = strings.NewReader("put " + from + "/big " + dir + "/put\n")
		run(t, cmd)
		run(t, exec.CommandContext(t.Context(), "cmp", from+"/big", dir+"/put"))
	})
	t.Run("rsync", func(t *testing.T) {
		need(t, "rsync")
		there, back := filepath.Join(dir, "r-there"), filepath.Join(dir, "r-back")
		ssh := "ssh -F " + h.config
		run(t, exec.CommandContext(t.Context(), "rsync", "-a", "-e", ssh, from+"/", "web-01:"+there+"/"))
		run(t, exec.CommandContext(t.Context(), "rsync", "-a", "-e", ssh, "web-01:"+there+"/", back+"/"))
		same(t, back)
		if !strings.Contains(h.requests(), "command rsync --server") {
			t.Errorf("it asked for\n%s", h.requests())
		}
	})
}

func TestTerminal(t *testing.T) {
	h := newHost(t, Options{Name: "Example", Allow: func(context.Context, Request) (Watch, error) { return Watch{Notice: "be nice"}, nil }})
	cmd, tty, out := h.onTerminal(&pty.Winsize{Cols: 111, Rows: 33}, "-L", h.config+".l:db.internal:5432", "web-01")
	type_ := func(s string) {
		if _, err := io.WriteString(tty, s); err != nil {
			t.Fatal(err)
		}
	}
	type_("stty size; echo term=$TERM; echo rea''dy\n")
	eventually(t, "the size, the kind of terminal and the shell", func() bool {
		s := out()
		return strings.Contains(s, "33 111") && strings.Contains(s, "term=vt100") && strings.Contains(s, "ready") && strings.Contains(s, "Example: be nice")
	})
	if err := pty.Setsize(tty, &pty.Winsize{Cols: 122, Rows: 44}); err != nil {
		t.Fatal(err)
	}
	eventually(t, "size 122x44", func() bool { h.mu.Lock(); defer h.mu.Unlock(); return slices.Contains(h.sizes, "122x44") })
	type_("stty size; sleep 100; echo cod''e=$?\n")
	eventually(t, "the new size", func() bool { return strings.Contains(out(), "44 122") })
	// What ssh is refused, its person sees.
	if conn, err := net.Dial("unix", h.config+".l"); err == nil {
		_ = conn.Close()
	}
	eventually(t, "why -L ends", func() bool { return strings.Contains(out(), "Example: ssh reaches only ports of localhost") })
	type_("\x03")
	type_("echo aga''in; exit 5\n")
	eventually(t, "Ctrl+C", func() bool { return strings.Contains(out(), "again") })
	_ = cmd.Wait()
	if code := cmd.ProcessState.ExitCode(); code != 5 {
		t.Errorf("exit code %d", code)
	}
	eventually(t, "the end", func() bool { return slices.Equal(h.ended(), []End{{Code: 5}}) })
	h.mu.Lock()
	defer h.mu.Unlock()
	if r := h.asked[0]; r.Kind != Shell || !r.Terminal || r.Cols != 111 || r.Rows != 33 {
		t.Errorf("began as %v", r)
	}
	if !strings.Contains(h.screen.String(), "ready") || !strings.Contains(h.typed.String(), "exit 5") {
		t.Errorf("recorded %q and %q", h.screen.String(), h.typed.String())
	}
}

// What the caller refuses does not start, and the client says why.
func TestRefused(t *testing.T) {
	h := newHost(t, Options{Name: "Example", Allow: func(context.Context, Request) (Watch, error) { return Watch{}, errors.New("not today") }})
	file := filepath.Join(t.TempDir(), "ran")
	if _, errs, code := h.ssh("", "web-01", "touch "+file); code != 255 || errs != "Example: not today\r\n" {
		t.Errorf("exit code %d, %q", code, errs)
	}
	if _, err := os.Stat(file); err == nil {
		t.Error("the command ran")
	}
	if _, errs, code := h.ssh("", "-o", "LogLevel=INFO", "-W", "localhost:1", "web-01"); code == 0 || !strings.Contains(errs, "not today") {
		t.Errorf("a port: exit code %d, %q", code, errs)
	}
	h.over()
	if ends := h.ended(); len(ends) != 0 {
		t.Errorf("what was refused ended: %v", ends)
	}
}

// echo is a server on localhost that sends back what it gets.
func echo(t *testing.T) (port string) {
	t.Helper()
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
			go func() { _, _ = io.Copy(c, c); _ = c.Close() }()
		}
	}()
	_, port, _ = net.SplitHostPort(l.Addr().String())
	return port
}

func TestPorts(t *testing.T) {
	h := newHost(t, Options{})
	port := echo(t)
	for range 2 {
		if out, errs, _ := h.ssh("hello", "-W", "localhost:"+port, "web-01"); out != "hello" {
			t.Errorf("got %q, %q", out, errs)
		}
	}
	if got, want := h.requests(), strings.Repeat("forward localhost:"+port+"\n", 2); got != want {
		t.Errorf("it asked for\n%s", got)
	}
	for _, target := range []string{"10.0.0.1:80", "example.com:80", "169.254.169.254:80", "0.0.0.0:80", "localhost.example.com:80", "[::]:80", "2130706433:80"} {
		if _, errs, code := h.ssh("", "-o", "LogLevel=INFO", "-W", target, "web-01"); code == 0 || !strings.Contains(errs, "only ports of localhost") {
			t.Errorf("%s: exit code %d, %q", target, code, errs)
		}
	}
	h.over()
	if n := len(h.ended()); n != 2 {
		t.Errorf("%d ends", n)
	}
}

// The caller can widen or narrow the targets, and Allow cannot widen them.
func TestTargets(t *testing.T) {
	port := echo(t)
	name, err := os.Hostname()
	if err != nil {
		t.Skip(err)
	}
	h := newHost(t, Options{Target: func(to Target) error {
		if to.Host != name {
			return errors.New("only " + name)
		}
		return nil
	}})
	if _, errs, code := h.ssh("", "-o", "LogLevel=INFO", "-W", "localhost:"+port, "web-01"); code == 0 || !strings.Contains(errs, "only "+name) {
		t.Errorf("localhost: %d, %q", code, errs)
	}
	_, _, _ = h.ssh("x", "-W", name+":"+port, "web-01") // it may not listen there
	if got := h.requests(); got != "forward "+name+":"+port+"\n" {
		t.Errorf("it asked for %q", got)
	}
}

// Allow hears which user the client named, also for a port.
func TestUser(t *testing.T) {
	h := newHost(t, Options{})
	_, _, _ = h.ssh("", "-l", "root", "web-01", "true")
	_, _, _ = h.ssh("x", "-l", "deploy", "-W", "localhost:"+echo(t), "web-01")
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.asked) != 2 || h.asked[0].User != "root" || h.asked[1].User != "deploy" {
		t.Errorf("it asked for %+v", h.asked)
	}
}

// A socket is no port of localhost: only Target can allow it.
func TestSockets(t *testing.T) {
	h := newHost(t, Options{}) // for a short folder
	path := filepath.Join(filepath.Dir(h.config), "target")
	l, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	go func() {
		for c, err := l.Accept(); err == nil; c, err = l.Accept() {
			_, _ = io.WriteString(c, "here")
			_ = c.Close()
		}
	}()
	if (Target{Socket: path}).Local() {
		t.Error("a socket is Local")
	}
	for name, allowed := range map[string]func(Target) error{"by default": nil, "with Target": func(Target) error { return nil }} {
		asked := make(chan Request, 1)
		client, _, _ := direct(t, t.Context(), Options{Target: allowed, Allow: func(_ context.Context, r Request) (Watch, error) {
			asked <- r
			return Watch{}, nil
		}})
		c, err := client.Dial("unix", path)
		if allowed == nil {
			if err == nil || len(asked) != 0 {
				t.Errorf("%s: it was reached, %v", name, err)
			}
			continue
		}
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got, err := io.ReadAll(c); string(got) != "here" {
			t.Errorf("%s: %q, %v", name, got, err)
		}
		if r := <-asked; r.Target.Socket != path || r.Text != path {
			t.Errorf("%s: asked about %+v", name, r)
		}
	}
}
