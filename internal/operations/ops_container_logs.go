package operations

import (
	"context"
	"errors"
	"io"
	"strconv"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/inventory"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// The last lines of a container's log, read from the host each time and not
// stored. Live is the same request again with the time of the last line.

const (
	defaultLogLines = 200
	maxLogLines     = 5000
	// containerLogsTimeout is how long lines are read; those that came until
	// then are the answer.
	containerLogsTimeout = 30 * time.Second
)

// ContainerLogsRequest asks for the last lines of a container.
type ContainerLogsRequest struct {
	HostTarget
	Container string `json:"container" jsonschema:"The full ID, from list_host_containers."`
	// Lines is a number of at most maxLogLines; empty means defaultLogLines.
	Lines string `json:"lines,omitempty"`
	// Since is a time, RFC 3339: only lines from then on.
	Since string `json:"since,omitempty"`
}

func (r *ContainerLogsRequest) scope() Scope { return Scope{Host: &r.HostTarget} }

// ContainerLogs are the last lines of a container, oldest first.
type ContainerLogs struct {
	Lines []ContainerLogLine `json:"lines"`
	// TooLarge: older lines that were asked for are left out, as together
	// they are too large.
	TooLarge bool `json:"too_large"`
	// Incomplete: the host was still sending after 30 seconds, so newer lines
	// are missing.
	Incomplete bool `json:"incomplete"`
	// MaskedValues is how many secrets the inventory policy masked.
	MaskedValues int `json:"masked_values"`
}

func (s *Service) containerLogs(ctx context.Context, c *Call, req *ContainerLogsRequest) (out *ContainerLogs, err error) {
	defer func() {
		// Live asks every other second. A failure has a row of its own.
		key := partReadKey(c.Caller, c.Host.ID, req.Container+" "+strconv.FormatBool(err == nil))
		if !s.logReads.first(key, time.Now()) {
			c.skipAudit()
		}
	}()
	most, since, err := req.bounds()
	if err != nil {
		return nil, err
	}
	ct, err := s.containerOf(ctx, c, req.Container)
	if err != nil {
		return nil, err
	}
	red, _, err := s.redactorFor(ctx, c)
	if err != nil {
		return nil, err
	}
	// Always with --tail: with --since alone, a runtime reads the whole log.
	args := []string{"logs", "--timestamps", "--tail", strconv.Itoa(most)}
	if !since.IsZero() {
		// Podman leaves out the lines of that very moment.
		args = append(args, "--since", since.Add(-time.Millisecond).Format(time.RFC3339Nano))
	}
	stdout, stderr := &logReader{}, &logReader{stderr: true}
	out = &ContainerLogs{}
	run := &v2pb.ProcessOpenRequest{Command: containerProgram, Args: containerArgs(ct, args...)}
	rctx, cancel := context.WithTimeout(ctx, containerLogsTimeout)
	defer cancel()
	code, err := s.readProcess(rctx, c.Host, c.hostAs(), run, nil, stdout.write, stderr.write)
	stdout.end()
	stderr.end()
	if err != nil {
		if !errors.Is(err, context.DeadlineExceeded) || len(stdout.lines)+len(stderr.lines) == 0 {
			return nil, err
		}
		out.Incomplete = true
	}
	out.Lines, out.TooLarge = mergeLogs(stdout, stderr, most)
	if code != 0 && len(out.Lines) == 0 {
		return nil, containerError(string(stderr.said))
	}
	for len(out.Lines) > 0 && out.Lines[0].at.Before(since) {
		out.Lines = out.Lines[1:]
	}
	maskLogs(red, out.Lines)
	out.MaskedValues = red.Masked()
	return out, nil
}

// maskLogs masks each of the two outputs by itself: a line of the other can be
// between the lines of a secret.
func maskLogs(red *inventory.Redactor, lines []ContainerLogLine) {
	for _, stderr := range []bool{false, true} {
		var at []int
		var texts []string
		for i, line := range lines {
			if line.Stderr == stderr {
				at, texts = append(at, i), append(texts, line.Text)
			}
		}
		for i, text := range red.Lines(texts) {
			lines[at[i]].Text = text
		}
	}
}

func (r *ContainerLogsRequest) bounds() (lines int, since time.Time, err error) {
	lines = defaultLogLines
	if r.Lines != "" {
		if lines, err = strconv.Atoi(r.Lines); err != nil || lines < 1 || lines > maxLogLines {
			return 0, since, Errorf(apierror.CodeInvalidArgument, "lines must be 1 to %d", maxLogLines)
		}
	}
	if r.Since != "" {
		if since, err = time.Parse(time.RFC3339Nano, r.Since); err != nil {
			return 0, since, Errorf(apierror.CodeInvalidArgument, "since must be a time such as 2026-01-31T08:00:00Z")
		}
	}
	return lines, since.UTC(), nil
}

// readProcess runs a program that ends by itself on a host, gives it stdin and
// hands on what it writes, for as long as ctx lasts. It returns the exit code. A stream, not an exec:
// that holds the whole output in the plugin's small memory.
func (s *Service) readProcess(ctx context.Context, h *storage.Host, as authz.HostUser, run *v2pb.ProcessOpenRequest, stdin []byte, stdout, stderr func([]byte)) (int32, error) {
	agentID, err := needAgent(&Call{Host: h})
	if err != nil {
		return 0, err
	}
	if s.links == nil {
		return 0, Errorf(apierror.CodeNotConfigured, "agent links not configured")
	}
	sess, ok := s.links.Get(agentID)
	if !ok {
		return 0, Errorf(apierror.CodeOffline, "agent %s not connected", agentID)
	}
	meta, err := proto.Marshal(run)
	if err != nil {
		return 0, err
	}
	stream, err := core.Streams(sess, as).OpenContext(ctx, v2pb.StreamType_STREAM_TYPE_PROCESS_OPEN, meta, "process-"+agentID)
	if err != nil {
		return 0, streamCut(ctx, err)
	}
	defer func() { _ = stream.Close() }()
	var ack v2pb.ProcessOpenResponse
	if err := link.ReadFrame(stream, &ack); err != nil {
		if refused := hostUserRefusal(err); refused != nil {
			return 0, refused
		}
		return 0, streamCut(ctx, err)
	}
	if ack.GetError() != "" {
		return 0, AgentError(ack.GetError())
	}
	if len(stdin) > 0 {
		err := link.WriteFrame(stream, &v2pb.ProcessFrame{Payload: &v2pb.ProcessFrame_Stdin{Stdin: stdin}})
		if err != nil {
			return 0, streamCut(ctx, err)
		}
	}
	return readFrames(ctx, stream, stdout, stderr)
}

func readFrames(ctx context.Context, stream io.Reader, stdout, stderr func([]byte)) (int32, error) {
	for {
		var f v2pb.ProcessFrame
		if err := link.ReadFrame(stream, &f); err != nil {
			return 0, streamCut(ctx, err)
		}
		switch p := f.Payload.(type) {
		case *v2pb.ProcessFrame_Stdout:
			stdout(p.Stdout)
		case *v2pb.ProcessFrame_Stderr:
			stderr(p.Stderr)
		case *v2pb.ProcessFrame_Exit:
			return p.Exit.GetCode(), nil
		}
	}
}
