package sshserve

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/WangYihang/Platypus/internal/agent"
	"github.com/WangYihang/Platypus/internal/agent/runas"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/log"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// Command is the first argument of the program that Serve starts. Main is it.
const Command = "ssh-session"

// Dir is the folder in the data directory of an agent on Windows.
const Dir = "ssh"

// stopGrace is longer than the process takes to end what it started: two seconds
// for what does not listen, see pkg/ssh/sshserve.
const stopGrace = 5 * time.Second

// maxSaid is how much of the error output of the process is kept.
const maxSaid = 4 << 10

// noPorts is the argument after Command if the client reaches no ports.
const noPorts = "no-ports"

// Host is what the agent says about its host.
type Host struct {
	// Data is the directory of the agent.
	Data string
	// NoForwarding: the agent forwards no ports, nor does SSH then.
	NoForwarding bool
}

// Serve joins the stream to a new process that speaks SSH, as the user of the
// call or as the agent. It returns once the process and what that started have
// ended. An error is why it did not begin; nothing was sent then.
func (h Host) Serve(ctx context.Context, stream io.ReadWriteCloser) error {
	cmd, err := h.ownProgram(ctx)
	if err != nil {
		return err
	}
	in, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	said := &firstBytes{}
	cmd.Stderr = said
	if err := cmd.Start(); err != nil {
		return err
	}
	// The end of its input is how it learns that the connection is over. It
	// is killed only if that does not help.
	hangUp := context.AfterFunc(ctx, func() { _ = in.Close() })
	defer hangUp()
	var ready v2pb.SshFrame
	if err := link.ReadFrame(out, &ready); err != nil || ready.GetReady() == nil {
		_ = in.Close()
		_ = cmd.Wait()
		return errors.New("ssh did not start: " + cmp.Or(said.String(), "the program of the agent ended"))
	}
	go func() {
		_, _ = io.Copy(in, stream)
		_ = in.Close()
	}()
	ended := make(chan struct{})
	over := make(chan struct{})
	go func() {
		defer close(over)
		select {
		case <-ended:
			return
		case <-ctx.Done():
		}
		select {
		case <-ended:
		case <-time.After(stopGrace):
			_ = cmd.Process.Kill()
		}
	}()
	if err := link.WriteFrame(stream, &ready); err == nil {
		_, _ = io.Copy(stream, out)
	}
	// Without the server it still has to end what it started, and what it says
	// about that must not hold it up.
	_ = in.Close()
	_, _ = io.Copy(io.Discard, out)
	err = cmd.Wait()
	close(ended)
	<-over
	_ = stream.Close()
	if err != nil {
		log.Debug("ssh session: %v: %s", err, said)
	}
	return nil
}

// ownProgram is this program, to be started for one connection.
func (h Host) ownProgram(ctx context.Context) (*exec.Cmd, error) {
	self, err := os.Executable()
	if runtime.GOOS == "linux" {
		// Also when the file was deleted or replaced by a newer agent.
		self, err = "/proc/self/exe", nil
	}
	if err != nil {
		return nil, err
	}
	if runtime.GOOS == "windows" {
		dir := filepath.Join(h.Data, Dir)
		if err := agent.OwnDir(dir); err != nil {
			return nil, fmt.Errorf("the agent cannot keep other users out of its folder for ssh, so it does not start it: %w", err)
		}
		if sshd, err := asSSHD(self, dir); err == nil {
			self = sshd
		} else {
			log.Warn("ssh: VS Code will not connect, as this program has no copy with the name it looks for: %v", err)
		}
	}
	cmd := exec.Command(self, Command) //nolint:gosec // G204: this program
	cmd.Args[0] = "platypus-agent"
	if h.NoForwarding {
		cmd.Args = append(cmd.Args, noPorts)
	}
	if u := runas.From(ctx); u != nil {
		ids, err := u.PrepareToBecome(cmd)
		if err != nil {
			return nil, err
		}
		cmd.Args = append(cmd.Args, ids...)
	} else if sh := runas.LoginShell(ctx); sh != "" {
		// Not that of the agent: cron gives it /bin/sh.
		cmd.Env = append(os.Environ(), "SHELL="+sh)
	}
	return cmd, nil
}

var (
	copying sync.Mutex
	// ours: this process made the copy, or has compared it.
	ours bool
)

// asSSHD is a copy of the program self in dir, with the name sshd.exe. VS Code looks
// on Windows for the process of this name that started it, to end with it, and
// waits for ever without one. It is no link: Windows would not delete that
// while the agent runs, so it would stay when the agent is removed.
func asSSHD(self, dir string) (string, error) {
	copying.Lock()
	defer copying.Unlock()
	own, err := os.Stat(self)
	if err != nil {
		return "", err
	}
	name := filepath.Join(dir, "sshd.exe")
	if have, err := os.Stat(name); err == nil && have.Size() == own.Size() && have.ModTime().Equal(own.ModTime()) {
		if ours = ours || sameContent(self, name); ours {
			return name, nil
		}
	}
	from, err := os.Open(self) //nolint:gosec // G304: this program
	if err != nil {
		return "", err
	}
	defer func() { _ = from.Close() }()
	tmp := name + ".tmp"
	to, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o700) //nolint:gosec // G304: in the directory of the agent
	if err != nil {
		return "", err
	}
	_, err = io.Copy(to, from)
	if err = errors.Join(err, to.Close()); err == nil {
		err = os.Chtimes(tmp, own.ModTime(), own.ModTime())
	}
	if err == nil {
		err = os.Rename(tmp, name)
	}
	if err != nil {
		_ = os.Remove(tmp)
		return "", err
	}
	ours = true
	return name, nil
}

func sameContent(a, b string) bool {
	var sums [2][sha256.Size]byte
	for i, name := range []string{a, b} {
		f, err := os.Open(name) //nolint:gosec // G304: this program and its copy
		if err != nil {
			return false
		}
		h := sha256.New()
		_, err = io.Copy(h, f)
		_ = f.Close()
		if err != nil {
			return false
		}
		h.Sum(sums[i][:0])
	}
	return sums[0] == sums[1]
}

// firstBytes keeps the begin of what is written to it.
type firstBytes struct{ b bytes.Buffer }

func (f *firstBytes) Write(p []byte) (int, error) {
	f.b.Write(p[:min(len(p), maxSaid-min(f.b.Len(), maxSaid))])
	return len(p), nil
}

func (f *firstBytes) String() string { return strings.TrimSpace(f.b.String()) }
