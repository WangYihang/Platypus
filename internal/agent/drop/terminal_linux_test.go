package drop

import (
	"bufio"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/creack/pty"
	"golang.org/x/sys/unix"

	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// terminal is a shell of the host in a terminal.
type terminal struct {
	*testing.T
	tty *os.File
	out *bufio.Reader
	pid int
	n   int
}

func newTerminal(t *testing.T, cmd *exec.Cmd) *terminal {
	t.Helper()
	cmd.Env = []string{"PS1=", "PATH=/usr/sbin:/usr/bin:/sbin:/bin", "HOME=/"}
	tty, err := pty.Start(cmd)
	if err != nil {
		t.Skip(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = tty.Close(); _ = cmd.Wait() })
	return &terminal{T: t, tty: tty, out: bufio.NewReader(tty), pid: cmd.Process.Pid}
}

func (s *terminal) typed(line string) {
	s.Helper()
	if _, err := s.tty.WriteString(line + "\n"); err != nil {
		s.Fatal(err)
	}
}

// ran types line and waits until it is done.
func (s *terminal) ran(line string) {
	s.Helper()
	s.n++
	s.typed(line + "; echo done$((" + strconv.Itoa(s.n) + "+1000))")
	want := "done" + strconv.Itoa(s.n+1000)
	for {
		got, err := s.out.ReadString('\n')
		if err != nil {
			s.Fatal(err)
		}
		if strings.Contains(got, want) {
			return
		}
	}
}

func (s *terminal) inFront() int {
	n, err := unix.IoctlGetInt(int(s.tty.Fd()), unix.TIOCGPGRP)
	if err != nil {
		s.Fatal(err)
	}
	return n
}

// waits until another program than the shell is in front.
func (s *terminal) waits() {
	s.Helper()
	for until := time.Now().Add(10 * time.Second); s.inFront() == s.pid || programOf("/proc/"+strconv.Itoa(s.inFront())) == "bash"; time.Sleep(time.Millisecond) {
		if time.Now().After(until) {
			s.Fatal("nothing came to the front")
		}
	}
}

func (s *terminal) place() *v2pb.DropPlaceReply {
	s.Helper()
	return clean(ofTerminal(s.Context(), s.inFront()))
}

func bash(t *testing.T) string {
	t.Helper()
	path, err := exec.LookPath("bash")
	if err != nil {
		t.Skip(err)
	}
	return path
}

func TestTerminal(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	odd := filepath.Join(dir, "名字 with\nmore")
	for _, d := range []string{odd, filepath.Join(dir, "gone")} {
		if err := os.Mkdir(d, 0o755); err != nil { //nolint:gosec // a test
			t.Fatal(err)
		}
	}
	if err := os.Symlink(odd, filepath.Join(dir, "link")); err != nil {
		t.Fatal(err)
	}
	s := newTerminal(t, exec.Command(bash(t), "--norc", "--noprofile"))
	is := func(what, folder, why string) {
		t.Helper()
		r := s.place()
		if r.GetPlace().GetFolder() != folder || r.GetWhy() != why || r.GetSure() != (why == "") {
			t.Errorf("%s: %v, want %q %q", what, r, folder, why)
		}
		if !r.GetPlace().GetAsAgent() || r.GetPlace().GetUser() != agentUser() {
			t.Errorf("%s: the files would belong to %v", what, r.GetPlace())
		}
	}
	s.ran("cd " + dir)
	is("at the prompt", dir, "")
	s.ran("cd link")
	is("through a link", odd, "")
	s.typed("cat")
	s.waits()
	is("a program in front", odd, whyProgram)
	if _, err := s.tty.Write([]byte{4}); err != nil {
		t.Fatal(err)
	}
	s.ran("cd ../gone && rmdir ../gone")
	is("a folder that is gone", "", whyGone)
	s.ran("cd " + dir + " && mkdir 'gone (deleted)' gone && cd gone && rmdir ../gone")
	is("another folder with the name that the system shows", "", whyGone)
	s.ran("cd " + dir)
	s.typed("bash --norc --noprofile")
	s.ran("cd /usr")
	is("a shell in the shell", "/usr", "")
}

// A shell that sees other files has a folder that means something else here.
func TestTerminal_OtherFiles(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("needs root")
	}
	cmd := exec.Command(bash(t), "--norc", "--noprofile")
	cmd.SysProcAttr = &syscall.SysProcAttr{Cloneflags: syscall.CLONE_NEWNS}
	s := newTerminal(t, cmd)
	s.ran("cd /usr")
	if r := s.place(); r.GetSure() || r.GetWhy() != whyContainer || r.GetPlace().GetFolder() != "" {
		t.Error(r)
	}
}

func TestTerminal_OfAnother(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("needs root")
	}
	for uid, name := range map[uint32]string{65534: "nobody", 70001: ""} {
		cmd := exec.Command(bash(t), "--norc", "--noprofile")
		cmd.SysProcAttr = &syscall.SysProcAttr{Credential: &syscall.Credential{Uid: uid, Gid: uid}}
		cmd.Dir = "/usr"
		s := newTerminal(t, cmd)
		s.ran(":")
		r := s.place()
		if name != "" && (!r.GetSure() || r.GetPlace().GetUser() != name || r.GetPlace().GetAsAgent() || r.GetPlace().GetFolder() != "/usr") {
			t.Errorf("%s: %v", name, r)
		}
		if name == "" && (r.GetSure() || r.GetPlace().GetFolder() != "") {
			t.Errorf("a user without a name: %v", r)
		}
	}
}

func TestTerminal_Ended(t *testing.T) {
	f := Finder{InFront: func(int) (int, bool) { return 0, false }}
	if r := f.find(t.Context(), &v2pb.DropPlaceRequest{On: &v2pb.DropPlaceRequest_TerminalPid{TerminalPid: 1}}); r.GetError() != "not_found" {
		t.Error(r)
	}
	if r := ofTerminal(t.Context(), 0); r.GetSure() {
		t.Error("sure of nothing", r)
	}
}
