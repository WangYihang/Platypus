package plugin

import (
	"context"
	"io/fs"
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

// userFileFuncs work on files with the rights of the user, inside runas.Do. A
// goroutine that one of them starts would have the rights of the agent, and so
// has a program: neither belongs here.
var userFileFuncs = []string{
	"host_fs_read", "host_fs_read_range", "host_fs_listdir", "host_fs_listdir_page", "host_fs_stat", "host_fs_readlink",
	"host_fs_write", "host_fs_write_range", "host_fs_mkdir", "host_fs_chmod", "host_fs_delete", "host_fs_rename",
}

// asUser refuses m in a call as a user of the host unless it is one of
// userHostFuncs or userFileFuncs. The others work with the rights of the agent.
// So a new host function is refused there until somebody has thought of it.
func asUser(name string, m hostMethod) hostMethod {
	if slices.Contains(userHostFuncs, name) {
		return m
	}
	files := slices.Contains(userFileFuncs, name)
	return func(pctx *pluginCtx, ctx context.Context, p *extism.CurrentPlugin, stack []uint64) {
		u := runas.From(ctx)
		switch {
		case u == nil:
			m(pctx, ctx, p, stack)
		case !files:
			returnEnvelope(p, stack, denied(name+" works only as the agent, not as "+u.Name()))
		default:
			if err := u.Do(func() { m(pctx, ctx, p, stack) }); err != nil {
				returnEnvelope(p, stack, failed(cannotSwitch(err)))
			}
		}
	}
}

// cannotSwitch is the text for an error of runas.User.Do. The server knows it
// by the code.
func cannotSwitch(err error) string { return runas.CodeCannotSwitch + ": " + err.Error() }

// userName is as whom a call works on the host, "" for the agent.
func userName(ctx context.Context) string {
	if u := runas.From(ctx); u != nil {
		return u.Name()
	}
	return ""
}

// notOfAgent returns path, which has no links any more. It refuses a user of
// the host what the kernel would not: the entries of the agent's own process in
// /proc, such as its open files.
func notOfAgent(path string) (string, error) {
	if runas.InDo() && inOwnProc(path) {
		return "", &fs.PathError{Op: "open", Path: path, Err: fs.ErrPermission}
	}
	return path, nil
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
