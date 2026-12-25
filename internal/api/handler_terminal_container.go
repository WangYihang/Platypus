package api

import (
	"bytes"
	"context"
	"io"
	"regexp"
	"time"

	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/operations"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// containerShellWait is how long a runtime has to start a shell.
var containerShellWait = 30 * time.Second

// The line before a container's shell: its process ID there and its path. The
// container writes it, and not every text can be stored with the recording.
var containerShellLine = regexp.MustCompile(`(?m)^` + operations.ContainerShellMark + `(\d{1,10}) ([^\pC\x{FFFD}]{1,256})\r?\n`)

// maxContainerPreface is how much a runtime may print before that line.
const maxContainerPreface = 64 << 10

// containerShell is a shell in a container. Closing it closes the guard too,
// which ends the shell there.
type containerShell struct {
	io.Reader
	shell, guard io.ReadWriteCloser
}

func (c *containerShell) Write(p []byte) (int, error) { return c.shell.Write(p) }

func (c *containerShell) Close() error {
	_ = c.guard.Close()
	return c.shell.Close()
}

// openContainerShell starts the shell in the terminal's container and returns
// its stream, from its first output on, and its path. A shell that comes after
// the caller left or stopped waiting is ended, so the opening goes on for it.
func openContainerShell(ctx context.Context, term *operations.Terminal, cols, rows uint32) (io.ReadWriteCloser, string, error) {
	type opening struct {
		*containerShell
		path string
		err  error
	}
	opened := make(chan opening, 1)
	streams, end := context.WithCancel(context.WithoutCancel(ctx))
	never := time.AfterFunc(2*containerShellWait, end)
	go func() {
		c, path, err := startContainerShell(streams, term, cols, rows)
		never.Stop()
		opened <- opening{c, path, err}
	}()
	late := time.NewTimer(containerShellWait)
	defer late.Stop()
	var err error
	select {
	case o := <-opened:
		if o.err != nil {
			return nil, "", o.err
		}
		context.AfterFunc(ctx, end)
		return o.containerShell, o.path, nil
	case <-late.C:
		err = &shellOpenError{operations.ContainerDidNotAnswer}
	case <-ctx.Done():
		err = context.Cause(ctx)
	}
	go func() {
		if o := <-opened; o.err == nil {
			_ = o.Close()
		}
	}()
	return nil, "", err
}

// startContainerShell starts the shell, and the guard that ends it.
func startContainerShell(ctx context.Context, term *operations.Terminal, cols, rows uint32) (*containerShell, string, error) {
	stream, err := startProcess(term.OpenContainerShell(ctx, cols, rows))
	if err != nil {
		return nil, "", err
	}
	pid, path, rest, err := readContainerShell(stream, term)
	if err != nil {
		_ = stream.Close()
		return nil, "", err
	}
	guard, err := startProcess(term.OpenContainerGuard(ctx, pid))
	if err != nil {
		_ = stream.Close()
		return nil, "", err
	}
	var first bytes.Buffer
	if len(rest) > 0 {
		// A buffer takes every write.
		_ = link.WriteFrame(&first, &v2pb.ProcessFrame{Payload: &v2pb.ProcessFrame_Stdout{Stdout: rest}})
	}
	return &containerShell{Reader: io.MultiReader(&first, stream), shell: stream, guard: guard}, path, nil
}

// startProcess waits until the agent has started the process of a new stream.
func startProcess(stream io.ReadWriteCloser, err error) (io.ReadWriteCloser, error) {
	if err != nil {
		return nil, &linkLostError{err}
	}
	stream, refusal, err := awaitProcess(stream, nil)
	if err == nil && refusal != "" {
		_ = stream.Close()
		err = &shellOpenError{refusal}
	}
	return stream, err
}

// readContainerShell reads up to the line that names the shell, and returns
// what it says and what came after it in the same piece.
func readContainerShell(stream io.Reader, term *operations.Terminal) (pid, shell string, rest []byte, err error) {
	var printed []byte
	for len(printed) < maxContainerPreface {
		var f v2pb.ProcessFrame
		if err := link.ReadFrame(stream, &f); err != nil {
			return "", "", nil, &linkLostError{err}
		}
		if f.GetExit() != nil {
			break
		}
		printed = append(printed, f.GetStdout()...)
		if at := containerShellLine.FindSubmatchIndex(printed); at != nil {
			return string(printed[at[2]:at[3]]), string(printed[at[4]:at[5]]), printed[at[1]:], nil
		}
	}
	return "", "", nil, &shellOpenError{term.ContainerRefusal(string(printed))}
}
