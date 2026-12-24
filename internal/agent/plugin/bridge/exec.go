package bridge

import (
	"context"
	"maps"

	"github.com/WangYihang/Platypus/internal/agent/plugin"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// execPluginID is the merged sys-process plugin: it owns the exec
// RPC (this file) plus the process_open stream. The merge keeps
// `exec` and `process` as separate capability families on the
// manifest, so the host runtime still gates each call independently.
const execPluginID = "com.platypus.sys-process"

// What is kept of the output of a command. Both have to fit into one frame
// (link.FrameMaxBytes). The guide and platypus-cli name these numbers.
const (
	maxStdoutBytes = 900 << 10
	maxStderrBytes = 100 << 10
)

// Exec runs a command through the plugin. The output goes past it, see
// plugin.ExecOutput; what the plugin has as Stderr is why the command was
// stopped.
func Exec(reg *plugin.Registry) func(ctx context.Context, req *v2pb.ExecRequest) *v2pb.ExecResponse {
	return func(ctx context.Context, req *v2pb.ExecRequest) *v2pb.ExecResponse {
		envCopy := map[string]string{}
		maps.Copy(envCopy, req.GetEnv())
		var resp execJSONResponse
		out := &plugin.ExecOutput{Stdout: plugin.Head{Limit: maxStdoutBytes}, Stderr: plugin.Head{Limit: maxStderrBytes}}
		pluginErr, err := invokeJSON(plugin.KeepExecOutput(ctx, out), reg, execPluginID, "exec", execJSONRequest{
			Command:   req.GetCommand(),
			Args:      req.GetArgs(),
			Env:       envCopy,
			CWD:       req.GetCwd(),
			TimeoutMS: req.GetTimeoutMs(),
		}, &resp)
		if err != nil {
			return &v2pb.ExecResponse{Error: "bridge: " + err.Error()}
		}
		if pluginErr != "" {
			return &v2pb.ExecResponse{Error: pluginErr}
		}
		stdout, stderr := out.Stdout.Bytes, out.Stderr.Bytes
		if !req.GetRaw() {
			stdout, stderr = out.Stdout.Text(), out.Stderr.Text()
		}
		return &v2pb.ExecResponse{
			Stdout:          stdout,
			Stderr:          append(stderr, resp.Stderr...),
			ExitCode:        resp.ExitCode,
			Error:           resp.Error,
			StdoutTruncated: out.Stdout.Truncated,
			StderrTruncated: out.Stderr.Truncated,
		}
	}
}

type execJSONRequest struct {
	Command   string            `json:"command"`
	Args      []string          `json:"args,omitempty"`
	Env       map[string]string `json:"env,omitempty"`
	CWD       string            `json:"cwd,omitempty"`
	TimeoutMS uint32            `json:"timeout_ms,omitempty"`
}

type execJSONResponse struct {
	ExitCode int32 `json:"exit_code,omitempty"`
	// Stderr has only what host_exec adds to it: that the time was up.
	Stderr string `json:"stderr,omitempty"`
	Error  string `json:"error,omitempty"`
}
