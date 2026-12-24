package platypus

import (
	"context"
	"fmt"

	"github.com/WangYihang/Platypus/sdk/go/v2/api"
)

// execTimeout is how long a command may run, the most that the server allows.
const execTimeout = 5 * 60 * 1000 // ms

// Result is what came of a command on one host.
type Result struct {
	Host, HostID string
	// State is succeeded or failed. In a task also offline or cancelled, where
	// nothing was sent, and unknown, where the command may have run.
	State string
	// OK: it ran and ended with 0.
	OK       bool
	ExitCode int
	// Stdout and Stderr are text: a byte that is none is lost. Use Download
	// for the contents of a file, or API().Exec with Raw for every byte.
	Stdout, Stderr string
	// Truncated: the output was longer, and its end is missing. A host sends at
	// most 900 KiB of stdout and 100 KiB of stderr, and a task keeps 16 KiB of each.
	Truncated bool
	// Error says why it did not run, or what else went wrong.
	Error string
}

// Exec runs a program on the host and waits for it. After 5 minutes it is
// stopped, with exit code -1.
// There is no shell: use "sh", "-c", line for one. An exit code other than 0
// is no error.
func (h *Host) Exec(ctx context.Context, command string, args ...string) (*Result, error) {
	project, err := h.client.ProjectID(ctx)
	if err != nil {
		return nil, err
	}
	r, err := h.client.api.Exec(ctx, project, h.AgentID, &api.V2RPCExecBody{Command: command, Args: args, TimeoutMs: new(int64(execTimeout))})
	if err != nil {
		return nil, err
	}
	if r.Error != "" {
		return nil, fmt.Errorf("%s: %w: %s", h.Name, ErrNotRun, r.Error)
	}
	out := &Result{
		Host: h.Name, HostID: h.ID, State: "succeeded", OK: r.ExitCode == 0,
		ExitCode: int(r.ExitCode), Stdout: r.Stdout, Stderr: r.Stderr,
		Truncated: r.StdoutTruncated || r.StderrTruncated,
	}
	if !out.OK {
		out.State = "failed"
	}
	return out, nil
}

// Exec starts a program on every host that matches f, and does not wait:
// Results of the task does. Hosts that wait for approval or were rejected are
// left out: compare with Hosts to see which. More than 500 hosts are an error,
// and none gets the command. So is an empty filter; set All for every host.
func (c *Client) Exec(ctx context.Context, f Filter, command string, args ...string) (*Task, error) {
	if err := f.checkForMany(); err != nil {
		return nil, err
	}
	var agents []string
	for h, err := range c.listHosts(ctx, f) {
		if err != nil {
			return nil, err
		}
		if h.ApprovalStatus == "approved" && h.AgentID != "" {
			agents = append(agents, h.AgentID)
		}
	}
	if len(agents) == 0 {
		return nil, fmt.Errorf("host: %w: none matches %s", ErrNotFound, f)
	}
	project, err := c.ProjectID(ctx)
	if err != nil {
		return nil, err
	}
	started, err := c.api.BulkExec(ctx, project, &api.BulkExecRequest{
		AgentIDs: agents, Command: command, Args: args, Async: new(true),
		TimeoutMs: new(int64(execTimeout)), Selector: new(f.String()),
	})
	if err != nil {
		return nil, err
	}
	if started.BulkTaskView == nil {
		return nil, fmt.Errorf("%w: no task", api.ErrNotPlatypus)
	}
	return c.task(started.BulkTaskView), nil
}
