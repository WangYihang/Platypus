package plugin

import (
	"context"
	"os/exec"
	"slices"

	extism "github.com/extism/go-sdk"

	"github.com/WangYihang/Platypus/internal/agent/runas"
)

// userHostFuncs are the host functions for a call as a user of the host: they
// start programs as that user, or touch nothing of the host.
var userHostFuncs = []string{
	"host_exec", "host_process_spawn", "host_process_relay", "host_process_kill",
	"host_stream_read", "host_stream_write", "host_stream_close", "host_log", "host_uname",
}

// asUser refuses m in a call as a user of the host unless it is one of
// userHostFuncs. The others work with the rights of the agent. So a new host
// function is refused there until somebody has thought of it.
func asUser(name string, m hostMethod) hostMethod {
	if slices.Contains(userHostFuncs, name) {
		return m
	}
	return func(pctx *pluginCtx, ctx context.Context, p *extism.CurrentPlugin, stack []uint64) {
		if u := runas.From(ctx); u != nil {
			returnEnvelope(p, stack, denied(name+" works only as the agent, not as "+u.Name()))
			return
		}
		m(pctx, ctx, p, stack)
	}
}

// surround prepares cmd for the user of the call. Without one it only adds
// env to own, the environment the host function gives a program; with no env
// the program gets the agent's.
func surround(ctx context.Context, cmd *exec.Cmd, own []string, env map[string]string) error {
	if u := runas.From(ctx); u != nil {
		return u.Prepare(cmd, env)
	}
	if len(env) > 0 {
		cmd.Env = append(own, envSliceFromMap(env)...)
	}
	return nil
}
