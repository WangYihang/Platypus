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
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/creack/pty"
	"golang.org/x/crypto/ssh"
)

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

// noneRuns is asked once Serve has returned. What was killed can take a moment to
// be gone if it has another parent.
func noneRuns(t *testing.T, pids []byte) {
	t.Helper()
	if len(bytes.Fields(pids)) != 2 {
		t.Fatalf("the program wrote %q", pids)
	}
	for pid := range strings.FieldsSeq(string(pids)) {
		eventually(t, "process "+pid+" ends", func() bool { return gone(pid) })
	}
}

// Nothing is left on the host when the connection breaks or ctx ends, not even
// what does not listen to a hangup.
func TestNothingIsLeft(t *testing.T) {
	for end, cut := range map[string]func(*host){"cut": (*host).cut, "ctx": func(h *host) { h.cancel() }} {
		for name, line := range map[string]string{"deaf": deaf, "deaf child": deafChild, "loud": deafAndLoud} {
			for _, args := range [][]string{{"web-01"}, {"-t", "web-01"}} {
				t.Run(fmt.Sprint(end, name, args), func(t *testing.T) {
					t.Parallel()
					leavesNothing(t, cut, line, args...)
				})
			}
		}
	}
}

// Also what was being started when the connection ended.
func TestNothingIsLeftOfAStart(t *testing.T) {
	defer func() { testStep = func(string) {} }()
	for _, args := range [][]string{{"web-01"}, {"-t", "web-01"}} {
		t.Run(fmt.Sprint(args), func(t *testing.T) {
			over := make(chan struct{})
			testStep = func(step string) {
				switch step {
				case programStarted:
					<-over
				case connectionOver:
					close(over)
				}
			}
			leavesNothing(t, (*host).cut, deaf, args...)
		})
	}
}

func leavesNothing(t *testing.T, cut func(*host), line string, args ...string) {
	t.Helper()
	h := newHost(t, Options{})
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
	cut(h)
	h.over()
	if ends := h.ended(); len(ends) != 1 || ends[0].Err != nil {
		t.Errorf("when Serve returned, this had ended: %v", ends)
	}
	noneRuns(t, pids)
	_ = cmd.Wait()
}

// deafConn is a connection of which Close wakes nothing and a Write can hang.
type deafConn struct {
	in     io.Reader
	out    io.Writer
	hangs  atomic.Bool
	closed atomic.Bool
}

func (c *deafConn) Read(p []byte) (int, error) { return c.in.Read(p) }
func (c *deafConn) Write(p []byte) (int, error) {
	if c.hangs.Load() {
		select {}
	}
	return c.out.Write(p)
}
func (c *deafConn) Close() error { c.closed.Store(true); return nil }

// direct is a client without ssh, and Serve with ctx and o on a deafConn.
func direct(t *testing.T, ctx context.Context, o Options) (*ssh.Client, *deafConn, <-chan error) {
	t.Helper()
	in, toServer := io.Pipe()
	fromServer, out := io.Pipe()
	t.Cleanup(func() { _ = toServer.Close(); _ = fromServer.Close() })
	conn := &deafConn{in: in, out: out}
	done := make(chan error, 1)
	go func() {
		err := Serve(ctx, conn, o)
		_ = out.Close() // for the client
		done <- err
	}()
	c, channels, requests, err := ssh.NewClientConn(newStream(pair{fromServer, toServer}), "", &ssh.ClientConfig{HostKeyCallback: ssh.InsecureIgnoreHostKey()}) //nolint:gosec // G106: a test
	if err != nil {
		t.Fatal(err)
	}
	return ssh.NewClient(c, channels, requests), conn, done
}

type pair struct {
	io.Reader
	io.WriteCloser
}

func returned(t *testing.T, done <-chan error) error {
	t.Helper()
	select {
	case err := <-done:
		return err
	case <-time.After(15 * time.Second):
		buf := make([]byte, 1<<20)
		t.Fatalf("Serve does not return\n%s", buf[:runtime.Stack(buf, true)])
		return nil
	}
}

// Serve returns on ctx although Close of the connection wakes neither a Read nor a
// Write, and then no program is left and no Ended is missing.
func TestAConnectionThatCloseDoesNotWake(t *testing.T) {
	port := echo(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var allowed, ended atomic.Int32
	client, conn, done := direct(t, ctx, Options{Allow: func(context.Context, Request) (Watch, error) {
		allowed.Add(1)
		return Watch{Ended: func(End) { ended.Add(1) }}, nil
	}})
	var files []string
	for i, terminal := range []bool{false, true} {
		s, err := client.NewSession()
		if err != nil {
			t.Fatal(err)
		}
		s.Stdout = io.Discard
		if terminal {
			if err := s.RequestPty("vt100", 24, 80, nil); err != nil {
				t.Fatal(err)
			}
		}
		file := filepath.Join(t.TempDir(), fmt.Sprint("pids", i))
		if err := s.Start(fmt.Sprintf(deafAndLoud, file)); err != nil {
			t.Fatal(err)
		}
		files = append(files, file)
	}
	s, err := client.NewSession()
	if err != nil {
		t.Fatal(err)
	}
	if err := s.RequestSubsystem("sftp"); err != nil {
		t.Fatal(err)
	}
	// Its target says nothing, so nothing but the end wakes it.
	if _, err := client.Dial("tcp", "localhost:"+port); err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		eventually(t, "the command runs", func() bool { _, err := os.Stat(f); return err == nil })
	}
	conn.hangs.Store(true)
	cancel()
	if err := returned(t, done); !errors.Is(err, context.Canceled) {
		t.Errorf("Serve returned %v", err)
	}
	if !conn.closed.Load() || allowed.Load() != 4 || ended.Load() != 4 {
		t.Errorf("closed: %v, %d allowed, %d ended", conn.closed.Load(), allowed.Load(), ended.Load())
	}
	for _, f := range files {
		pids, _ := os.ReadFile(f)
		noneRuns(t, pids)
	}
}

// What moved away from its program and holds its output keeps nobody waiting.
func TestADetachedProgramHoldsNothingUp(t *testing.T) {
	need(t, "setsid")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ended := make(chan End, 1)
	client, _, done := direct(t, ctx, Options{Allow: func(context.Context, Request) (Watch, error) {
		return Watch{Ended: func(e End) { ended <- e }}, nil
	}})
	s, err := client.NewSession()
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "pid")
	if err := s.Start("setsid sh -c 'echo $$ >" + file + ".new; mv " + file + ".new " + file + "; exec sleep 1000' & wait"); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the program runs", func() bool { _, err := os.Stat(file); return err == nil })
	pid, _ := os.ReadFile(file)
	defer func() { _ = exec.Command("kill", strings.TrimSpace(string(pid))).Run() }()
	cancel()
	_ = returned(t, done)
	select {
	case e := <-ended:
		if e.Err != nil {
			t.Errorf("ended with %v", e)
		}
	default:
		t.Error("no end")
	}
}

// A yes after the end starts nothing.
func TestALateYes(t *testing.T) {
	for _, kind := range []Kind{Command, SFTP, Forward} {
		t.Run(kind.String(), func(t *testing.T) {
			port := echo(t)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			file := filepath.Join(t.TempDir(), "ran")
			asked := make(chan struct{})
			var ends []End
			client, _, done := direct(t, ctx, Options{Allow: func(ctx context.Context, _ Request) (Watch, error) {
				close(asked)
				<-ctx.Done()
				return Watch{Ended: func(e End) { ends = append(ends, e) }}, nil
			}})
			switch kind {
			case Forward:
				go func() { _, _ = client.Dial("tcp", "localhost:"+port) }()
			default:
				s, err := client.NewSession()
				if err != nil {
					t.Fatal(err)
				}
				if kind == SFTP {
					err = s.RequestSubsystem("sftp")
				} else {
					err = s.Start("touch " + file)
				}
				if err != nil {
					t.Fatal(err)
				}
			}
			<-asked
			cancel()
			_ = returned(t, done)
			if len(ends) != 1 || !errors.Is(ends[0].Err, context.Canceled) {
				t.Errorf("ended: %v", ends)
			}
			if _, err := os.Stat(file); err == nil {
				t.Error("it ran")
			}
		})
	}
}

// Without an answer nothing is read, and nothing starts.
func TestNobodyToAsk(t *testing.T) {
	a, b := net.Pipe()
	defer func() { _ = b.Close() }()
	if err := Serve(t.Context(), a, Options{}); err == nil || !strings.Contains(err.Error(), "Allow is nil") {
		t.Errorf("got %v", err)
	}
	if _, err := b.Write([]byte("x")); err == nil {
		t.Error("the connection is still open")
	}
}

func TestVersion(t *testing.T) {
	for _, v := range []string{"Example", "SSH-1.99-x", "SSH-2.0-", "SSH-2.0-a\r\nb", "SSH-2.0-ä", "SSH-2.0-" + strings.Repeat("a", 250)} {
		a, _ := net.Pipe()
		if err := Serve(t.Context(), a, Options{Allow: AllowAll, Version: v}); err == nil || !strings.Contains(err.Error(), "Version") {
			t.Errorf("%q: %v", v, err)
		}
	}
	for given, want := range map[string]string{"": "SSH-2.0-sshserve", "SSH-2.0-Example_1": "SSH-2.0-Example_1"} {
		ctx, cancel := context.WithCancel(t.Context())
		client, _, done := direct(t, ctx, Options{Allow: AllowAll, Version: given})
		if got := string(client.ServerVersion()); got != want {
			t.Errorf("%q: %q", given, got)
		}
		cancel()
		_ = returned(t, done)
	}
}

// A function of the caller that panics opens nothing and ends the connection.
func TestPanics(t *testing.T) {
	for name, tc := range map[string]struct {
		options func(Options) Options
		request string // or a target
		starts  bool
	}{
		"Options.Allow":  {func(o Options) Options { o.Allow = func(context.Context, Request) (Watch, error) { panic("oh") }; return o }, "", false},
		"Options.Target": {func(o Options) Options { o.Target = func(Target) error { panic("oh") }; return o }, "localhost:", false},
		"Watch.Output":   {watching(Watch{Output: func([]byte) { panic("oh") }}), "", true},
		"Watch.Input":    {watching(Watch{Input: func([]byte) { panic("oh") }}), "", true},
		"Watch.Resize":   {watching(Watch{Resize: func(uint16, uint16) { panic("oh") }}), "", true},
		"Watch.Ended":    {watching(Watch{Ended: func(End) { panic("oh") }}), "", true},
	} {
		t.Run(name, func(t *testing.T) {
			file := filepath.Join(t.TempDir(), "ran")
			client, _, done := direct(t, t.Context(), tc.options(Options{Allow: AllowAll}))
			if tc.request != "" {
				l, err := net.Listen("tcp", "127.0.0.1:0")
				if err != nil {
					t.Fatal(err)
				}
				var reached sync.WaitGroup
				reached.Go(func() {
					if _, err := l.Accept(); err == nil {
						t.Error("it was reached")
					}
				})
				if _, err := client.Dial("tcp", strings.Replace(l.Addr().String(), "127.0.0.1", "localhost", 1)); err == nil {
					t.Error("it connected")
				}
				_ = l.Close()
				reached.Wait()
			} else {
				s, err := client.NewSession()
				if err != nil {
					t.Fatal(err)
				}
				if err := s.RequestPty("vt100", 24, 80, nil); err != nil {
					t.Fatal(err)
				}
				s.Stdin = strings.NewReader("x\n")
				_ = s.Start("echo >" + file + "; read x; echo $x; [ " + name + " = Watch.Ended ] || exec sleep 1000")
				_ = s.WindowChange(30, 90)
			}
			err := returned(t, done)
			if err == nil || !strings.Contains(err.Error(), name+" panicked: oh") || !strings.Contains(err.Error(), "end_test.go") {
				t.Errorf("Serve returned %v", err)
			}
			if _, err := os.Stat(file); err == nil && !tc.starts {
				t.Error("it ran")
			}
		})
	}
}

func watching(w Watch) func(Options) Options {
	return func(o Options) Options {
		o.Allow = func(context.Context, Request) (Watch, error) { return w, nil }
		return o
	}
}

// A file operation that hangs, here the opening of a FIFO, holds Serve up for a
// moment only.
func TestSFTPThatHangs(t *testing.T) {
	need(t, "mkfifo", "sftp")
	var end End
	h := newHost(t, Options{Allow: func(context.Context, Request) (Watch, error) { return Watch{Ended: func(e End) { end = e }}, nil }})
	fifo := filepath.Join(t.TempDir(), "fifo")
	if err := exec.Command("mkfifo", fifo).Run(); err != nil {
		t.Fatal(err)
	}
	defer func() { // lets it go on
		if f, err := os.OpenFile(fifo, os.O_RDWR, 0); err == nil {
			time.Sleep(50 * time.Millisecond)
			_ = f.Close()
		}
	}()
	cmd := h.command("sftp", "-b", "-", "web-01")
	cmd.Stdin = strings.NewReader("put /etc/hostname " + fifo + "\n")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	eventually(t, "SFTP", func() bool { return strings.Contains(h.requests(), "sftp") })
	time.Sleep(300 * time.Millisecond)
	h.cancel()
	h.over()
	if end.Err == nil {
		t.Errorf("ended as %v", end)
	}
	_ = cmd.Process.Kill()
	_ = cmd.Wait()
}

func TestTooManyAtOnce(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	client, _, done := direct(t, ctx, Options{Allow: AllowAll})
	for range maxChannels {
		if _, err := client.NewSession(); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := client.NewSession(); err == nil {
		t.Error("one more was let in")
	}
	cancel()
	_ = returned(t, done)
}
