//go:build !windows

package zmodem

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/creack/pty"
)

// These run the real sz and rz (package lrzsz) under bash in a pty, and are
// skipped where they are not installed.

type shell struct {
	chanLink
	dir string
	pid int
	det Detector
}

func startShell(t *testing.T) *shell {
	t.Helper()
	for _, bin := range []string{"bash", "sz", "rz"} {
		if _, err := exec.LookPath(bin); err != nil {
			t.Skipf("%s is not installed", bin)
		}
	}
	cmd := exec.Command("bash", "--norc", "--noprofile")
	cmd.Dir = t.TempDir()
	cmd.Env = append(os.Environ(), "PS1=ready> ", "TERM=xterm", "HISTFILE=")
	tty, err := pty.StartWithSize(cmd, &pty.Winsize{Cols: 120, Rows: 40})
	if err != nil {
		t.Fatal(err)
	}
	in, out := make(chan []byte, 16), make(chan []byte, 1024)
	go func() {
		defer close(in)
		for {
			b := make([]byte, 4096)
			n, err := tty.Read(b)
			if err != nil {
				return
			}
			in <- b[:n]
		}
	}()
	go func() {
		for p := range out {
			_, _ = tty.Write(p)
		}
	}()
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_ = tty.Close()
		_ = cmd.Wait()
		close(out)
	})
	s := &shell{chanLink: chanLink{in, out}, dir: cmd.Dir, pid: cmd.Process.Pid}
	s.until(t, nil, "ready> ")
	return s
}

// until reads until the output ends with want.
func (s *shell) until(t *testing.T, seen []byte, want string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	for !bytes.HasSuffix(seen, []byte(want)) {
		p, err := s.Next(ctx)
		if err != nil {
			t.Fatalf("no %q in %q: %v", want, seen, err)
		}
		seen = append(seen, p...)
	}
	return string(seen)
}

// start types a command and waits for a transfer to start.
func (s *shell) start(t *testing.T, command string, want Kind) []byte {
	t.Helper()
	_, _ = s.Write([]byte(command + "\r"))
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	for {
		p, err := s.Next(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if _, kind, rest := s.det.Feed(p); kind != None {
			if kind != want {
				t.Fatalf("kind = %d, want %d", kind, want)
			}
			return rest
		}
	}
}

// usable checks that the shell runs a command after a transfer.
func (s *shell) usable(t *testing.T, after []byte) {
	t.Helper()
	s.until(t, after, "ready> ")
	_, _ = s.Write([]byte("\x15echo al''ive\r"))
	if out := s.until(t, nil, "ready> "); !strings.Contains(out, "alive\r\n") {
		t.Errorf("after the transfer: %q", out)
	}
}

func TestRealSz(t *testing.T) {
	s := startShell(t)
	big := randomBytes(3_000_000)
	for name, data := range map[string][]byte{"big.bin": big, "empty": nil, "a b.txt": []byte("hi\n")} {
		if err := os.WriteFile(filepath.Join(s.dir, name), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	rest := s.start(t, `sz big.bin empty "a b.txt"`, HostSends)
	got := map[string]*memSink{}
	after, err := Receive(t.Context(), s, rest, func(_ context.Context, f File) (Sink, error) {
		got[f.Name] = &memSink{file: f}
		return got[f.Name], nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || !bytes.Equal(got["big.bin"].Bytes(), big) || got["a b.txt"].String() != "hi\n" {
		t.Fatalf("got %d files", len(got))
	}
	s.usable(t, after)
}

func TestRealRz(t *testing.T) {
	s := startShell(t)
	big := randomBytes(3_000_000)
	files := []Source{source("big.bin", big), source("empty", nil), source("ünï.txt", []byte("hi\r\n\x18\x11"))}
	rest := s.start(t, "rz", HostReceives)
	after, err := Send(t.Context(), s, rest, func(context.Context) ([]Source, error) { return files, nil })
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string][]byte{"big.bin": big, "empty": nil, "ünï.txt": []byte("hi\r\n\x18\x11")} {
		got, err := os.ReadFile(filepath.Join(s.dir, name))
		if err != nil || !bytes.Equal(got, want) {
			t.Errorf("%s: %d bytes, %v", name, len(got), err)
		}
	}
	s.usable(t, after)

	// rz keeps an existing file unless it is told to overwrite.
	again := source("ünï.txt", []byte("other"))
	rest = s.start(t, "rz", HostReceives)
	after, err = Send(t.Context(), s, rest, func(context.Context) ([]Source, error) { return []Source{again}, nil })
	if err != nil || !errors.Is(again.err, ErrSkip) {
		t.Errorf("existing file: %v, %v", err, again.err)
	}
	s.usable(t, after)
}

// The user may take longer than sz (a minute) and rz wait; here only the
// repeated questions are checked.
func TestRealWaitForTheUser(t *testing.T) {
	old := keepAlive
	keepAlive = 100 * time.Millisecond
	t.Cleanup(func() { keepAlive = old })
	s := startShell(t)
	if err := os.WriteFile(filepath.Join(s.dir, "f"), []byte("data"), 0o600); err != nil {
		t.Fatal(err)
	}
	sink := &memSink{}
	after, err := Receive(t.Context(), s, s.start(t, "sz f", HostSends), func(context.Context, File) (Sink, error) {
		time.Sleep(time.Second)
		return sink, nil
	})
	if err != nil || sink.String() != "data" {
		t.Fatalf("sz: %q, %v", sink.String(), err)
	}
	s.usable(t, after)
	after, err = Send(t.Context(), s, s.start(t, "rz", HostReceives), func(context.Context) ([]Source, error) {
		time.Sleep(time.Second)
		return []Source{source("g", []byte("data"))}, nil
	})
	if err != nil {
		t.Fatalf("rz: %v", err)
	}
	s.usable(t, after)
}

func TestRealCancel(t *testing.T) {
	s := startShell(t)
	if err := os.WriteFile(filepath.Join(s.dir, "big"), randomBytes(20_000_000), 0o600); err != nil {
		t.Fatal(err)
	}
	refuse := errors.New("refused")

	t.Run("sz before", func(t *testing.T) {
		after, err := Receive(t.Context(), s, s.start(t, "sz big", HostSends), func(context.Context, File) (Sink, error) {
			return nil, refuse
		})
		if !errors.Is(err, refuse) {
			t.Fatal(err)
		}
		s.usable(t, after)
	})
	t.Run("sz during", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		sink := &cancelSink{cancel: cancel}
		after, err := Receive(ctx, s, s.start(t, "sz big", HostSends), func(context.Context, File) (Sink, error) { return sink, nil })
		if !errors.Is(err, context.Canceled) || !errors.Is(sink.err, context.Canceled) {
			t.Fatal(err, sink.err)
		}
		s.usable(t, after)
	})
	t.Run("rz before", func(t *testing.T) {
		after, err := Send(t.Context(), s, s.start(t, "rz", HostReceives), func(context.Context) ([]Source, error) { return nil, refuse })
		if !errors.Is(err, refuse) {
			t.Fatal(err)
		}
		s.usable(t, after)
	})
	t.Run("rz during", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		src := source("new", randomBytes(20_000_000))
		src.Reader = &cancelReader{src.Reader, 2_000_000, cancel}
		after, err := Send(ctx, s, s.start(t, "rz", HostReceives), func(context.Context) ([]Source, error) { return []Source{src}, nil })
		if err == nil || src.err == nil {
			t.Fatal(err, src.err)
		}
		s.usable(t, after)
	})
	t.Run("rz killed", func(t *testing.T) {
		// Commands, not random bytes: as keys, those crash bash 5.2 at times.
		src := source("new2", bytes.Repeat([]byte("touch ran\n"), 2_000_000))
		src.Reader = &cancelReader{src.Reader, 2_000_000, func() { _ = exec.Command("pkill", "-KILL", "-P", strconv.Itoa(s.pid), "-x", "rz").Run() }}
		old := idleTimeout
		idleTimeout = time.Second
		defer func() { idleTimeout = old }()
		_, err := Send(t.Context(), s, s.start(t, "rz", HostReceives), func(context.Context) ([]Source, error) { return []Source{src}, nil })
		if err == nil {
			t.Fatal("no error")
		}
		// The tail of the file was typed into the shell, which must not
		// have run any of it.
		_, _ = s.Write([]byte("\x03"))
		_ = (&session{link: s}).drain()
		s.usable(t, []byte("ready> "))
		if _, err := os.Stat(filepath.Join(s.dir, "ran")); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("the shell ran a line of the file: %v", err)
		}
	})
}

type cancelSink struct {
	memSink
	cancel func()
}

func (c *cancelSink) Write(p []byte) (int, error) {
	if n, err := c.memSink.Write(p); err != nil || c.Len() < 1_000_000 {
		return n, err
	}
	c.cancel()
	return len(p), nil
}

type cancelReader struct {
	r interface {
		Read([]byte) (int, error)
	}
	left   int
	cancel func()
}

func (c *cancelReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	if c.left -= n; c.left < 0 && c.cancel != nil {
		c.cancel()
		c.cancel = nil
	}
	return n, err
}
