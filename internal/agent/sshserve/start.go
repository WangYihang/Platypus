package sshserve

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/agent/runas"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/log"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// Command is the first argument of the program that Serve starts. Main is it.
const Command = "ssh-session"

// stopGrace is longer than the process takes to end what it started.
const stopGrace = endGrace + 3*time.Second

// maxSaid is how much of the error output of the process is kept.
const maxSaid = 4 << 10

// Serve joins the stream to a new process that speaks SSH, as the user of the
// call or as the agent. It returns once the process and what that started have
// ended. An error is why it did not begin; nothing was sent then.
func Serve(ctx context.Context, stream io.ReadWriteCloser) error {
	cmd, err := ownProgram(ctx)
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
func ownProgram(ctx context.Context) (*exec.Cmd, error) {
	self, err := os.Executable()
	if runtime.GOOS == "linux" {
		// Also when the file was deleted or replaced by a newer agent.
		self, err = "/proc/self/exe", nil
	}
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(self, Command) //nolint:gosec // G204: this program
	cmd.Args[0] = "platypus-agent"
	if u := runas.From(ctx); u != nil {
		ids, err := u.PrepareToBecome(cmd)
		if err != nil {
			return nil, err
		}
		cmd.Args = append(cmd.Args, ids...)
	}
	return cmd, nil
}

// firstBytes keeps the begin of what is written to it.
type firstBytes struct{ b bytes.Buffer }

func (f *firstBytes) Write(p []byte) (int, error) {
	f.b.Write(p[:min(len(p), maxSaid-min(f.b.Len(), maxSaid))])
	return len(p), nil
}

func (f *firstBytes) String() string { return strings.TrimSpace(f.b.String()) }
