package plugin

import (
	"context"

	extism "github.com/extism/go-sdk"

	"github.com/WangYihang/Platypus/internal/agent/lookonly"
)

// lookOnlyGuard is the second barrier (#710). The request gate in the agent's
// dispatch already refuses a stream, RPC method or plugin method that runs,
// writes, connects or installs; this guard sits one layer lower, on the host
// functions a wasm plugin calls to touch the real host. While the host is
// look-only, a host function that runs a command, writes a file, opens a socket
// or makes an HTTP request is refused before it runs — whatever plugin calls
// it, and whatever method let the call in — so a plugin on the list cannot
// reach past its allowed looking to act on the host. An unclassified host
// function is refused too (HostFuncVerdict returns Refuse for an unknown name),
// so a host function added later is closed under look-only until it is
// classified. Reads, stats, directory lists, the plugin's key-value store and
// the stream functions are not gated, so a method that judges a config file
// still works; keeping their answers from leaking is the request gate's job,
// not this one's.
//
// A function that is never gated (HostFuncVerdict == Allow) is returned
// unwrapped, so look-only costs it nothing per call. So is a command function
// (GateCommand — host_exec, host_command): it is not refused here but checked
// against the command table inside its own handler, which knows the plugin, the
// method in flight and the exact program and arguments (#710 c).
func lookOnlyGuard(name string, m hostMethod) hostMethod {
	if v, _ := lookonly.HostFuncVerdict(name); v == lookonly.Allow || v == lookonly.GateCommand {
		return m
	}
	return func(pctx *pluginCtx, ctx context.Context, p *extism.CurrentPlugin, stack []uint64) {
		if lookonly.Active() {
			returnEnvelope(p, stack, denied(lookonly.RefuseCode+": "+name+" is refused on a look-only host; "+lookonly.RefuseMessage()))
			return
		}
		m(pctx, ctx, p, stack)
	}
}
