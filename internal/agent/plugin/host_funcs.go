package plugin

import (
	"context"
	"encoding/json"
	"sync"
	"sync/atomic"
	"time"

	extism "github.com/extism/go-sdk"
	"github.com/tetratelabs/wazero/api"

	"github.com/WangYihang/Platypus/internal/pluginbundle"
)

// hostNamespace is the wasm import namespace under which every host
// function this package registers lives. PDKs reference functions as
// `("platypus", "host_log")`, etc. Distinct from extism's own
// `extism:host/user` namespace so a plugin can't accidentally shadow
// our names by binding into the default namespace.
const hostNamespace = "platypus"

// pluginCtx is what the host functions need to enforce a plugin's
// capabilities. It is built at load, and every pooled instance has a copy with
// its own state (forInstance); route finds the copy of the instance that
// calls. See pool.go.
type pluginCtx struct {
	id              string
	manifest        *pluginbundle.Manifest
	granted         map[pluginbundle.CapabilityID]bool
	stateDir        string
	logSink         *logBuffer
	secrets         secretValues
	now             func() time.Time
	maxFileReadSize int64
	maxKVValueSize  int64

	// corr is the correlation id of the call in flight on this
	// instance, stamped on host_log lines; set per call.
	corr atomic.Pointer[string]

	// curMethod is the plugin method of the call in flight on this instance,
	// set per call beside corr. The look-only command gate reads it to decide
	// which commands this call may run; a host function reached with none set
	// (a background goroutine the plugin spawned, say) is refused there.
	curMethod atomic.Pointer[string]

	// activeStreamPtr is the stream of the call in flight, for host_stream_*.
	// One is enough: an instance runs one call at a time.
	activeStreamPtr atomic.Pointer[streamCtx]

	// processHandles are the processes that this instance started with
	// host_process_*. reapProcessHandles ends them, so that a crashed plugin
	// leaves none.
	processMu            sync.Mutex
	processHandles       map[uint32]*processHandle
	processHandleCounter uint32

	// netHandles is the per-instance TCP-dial table for the host_net_*
	// family. Same lifecycle as processHandles: cleared on plugin
	// teardown via reapNetHandles so a crashed plugin doesn't leak a
	// live TCP conn.
	netMu            sync.Mutex
	netHandles       map[uint32]*netHandle
	netHandleCounter uint32

	// dirStreams holds the directories host_fs_listdir_page opened in
	// filesystem order during the current wasm call. Scoped by
	// beginCall: every dispatcher closes it when the call ends.
	dirStreams dirStreamTable

	// browse is the browse-snapshot store host_fs_listdir_page uses
	// with "order": "snapshot"; nil means the process-wide one
	// (browseSnapshots). Tests set their own.
	browse *browseStore

	// procRoot, when set, stands in for /proc in every fs.read host
	// call (see procPath). A test seam: empty in production, set only
	// through export_test.go so process-scanning plugins can be tested
	// against a /proc that holds just the test's own processes.
	procRoot string
}

// buildHostFunctions returns the host functions for one plugin. One whose
// capability is missing answers with an error and does nothing.
//
// Input comes as an i64 offset into the plugin's memory. The answer is the
// offset of a JSON envelope, {"ok":bool,"data":...,"error":"..."}, which every
// PDK can decode; host_log returns an i32, 0 for ok.
func (pctx *pluginCtx) buildHostFunctions() []extism.HostFunction {
	return []extism.HostFunction{
		pctx.newHostFunc("host_log", []api.ValueType{api.ValueTypeI32, api.ValueTypeI64},
			[]api.ValueType{api.ValueTypeI32}, (*pluginCtx).hostLog),
		pctx.newHostFunc("host_kv_get", []api.ValueType{api.ValueTypeI64},
			[]api.ValueType{api.ValueTypeI64}, (*pluginCtx).hostKVGet),
		pctx.newHostFunc("host_kv_put", []api.ValueType{api.ValueTypeI64, api.ValueTypeI64},
			[]api.ValueType{api.ValueTypeI64}, (*pluginCtx).hostKVPut),
		pctx.newHostFunc("host_fs_read", []api.ValueType{api.ValueTypeI64},
			[]api.ValueType{api.ValueTypeI64}, (*pluginCtx).hostFSRead),
		pctx.newHostFunc("host_fs_read_range", []api.ValueType{api.ValueTypeI64},
			[]api.ValueType{api.ValueTypeI64}, (*pluginCtx).hostFSReadRange),
		pctx.newHostFunc("host_fs_listdir", []api.ValueType{api.ValueTypeI64},
			[]api.ValueType{api.ValueTypeI64}, (*pluginCtx).hostFSListdir),
		pctx.newHostFunc("host_fs_listdir_page", []api.ValueType{api.ValueTypeI64},
			[]api.ValueType{api.ValueTypeI64}, (*pluginCtx).hostFSListdirPage),
		pctx.newHostFunc("host_fs_stat", []api.ValueType{api.ValueTypeI64},
			[]api.ValueType{api.ValueTypeI64}, (*pluginCtx).hostFSStat),
		pctx.newHostFunc("host_fs_readlink", []api.ValueType{api.ValueTypeI64},
			[]api.ValueType{api.ValueTypeI64}, (*pluginCtx).hostFSReadlink),
		pctx.newHostFunc("host_fs_write", []api.ValueType{api.ValueTypeI64},
			[]api.ValueType{api.ValueTypeI64}, (*pluginCtx).hostFSWrite),
		pctx.newHostFunc("host_fs_mkdir", []api.ValueType{api.ValueTypeI64},
			[]api.ValueType{api.ValueTypeI64}, (*pluginCtx).hostFSMkdir),
		pctx.newHostFunc("host_fs_chmod", []api.ValueType{api.ValueTypeI64},
			[]api.ValueType{api.ValueTypeI64}, (*pluginCtx).hostFSChmod),
		pctx.newHostFunc("host_fs_delete", []api.ValueType{api.ValueTypeI64},
			[]api.ValueType{api.ValueTypeI64}, (*pluginCtx).hostFSDelete),
		pctx.newHostFunc("host_fs_rename", []api.ValueType{api.ValueTypeI64},
			[]api.ValueType{api.ValueTypeI64}, (*pluginCtx).hostFSRename),
		pctx.newHostFunc("host_exec", []api.ValueType{api.ValueTypeI64},
			[]api.ValueType{api.ValueTypeI64}, (*pluginCtx).hostExec),
		pctx.newHostFunc("host_command", []api.ValueType{api.ValueTypeI64},
			[]api.ValueType{api.ValueTypeI64}, (*pluginCtx).hostCommand),
		pctx.newHostFunc("host_uname", []api.ValueType{},
			[]api.ValueType{api.ValueTypeI64}, (*pluginCtx).hostUname),
		pctx.newHostFunc("host_home_dir", []api.ValueType{},
			[]api.ValueType{api.ValueTypeI64}, (*pluginCtx).hostHomeDir),
		pctx.newHostFunc("host_http", []api.ValueType{api.ValueTypeI64},
			[]api.ValueType{api.ValueTypeI64}, (*pluginCtx).hostHTTP),

		// They work on the active stream of the instance, so they take no id
		// of a stream.
		pctx.newHostFunc("host_stream_read", []api.ValueType{},
			[]api.ValueType{api.ValueTypeI64}, (*pluginCtx).hostStreamRead),
		pctx.newHostFunc("host_stream_write", []api.ValueType{api.ValueTypeI64},
			[]api.ValueType{api.ValueTypeI64}, (*pluginCtx).hostStreamWrite),
		pctx.newHostFunc("host_stream_close", []api.ValueType{},
			[]api.ValueType{api.ValueTypeI64}, (*pluginCtx).hostStreamClose),

		pctx.newHostFunc("host_fs_write_range", []api.ValueType{api.ValueTypeI64},
			[]api.ValueType{api.ValueTypeI64}, (*pluginCtx).hostFSWriteRange),

		// Streaming process spawn — wasm migration target for the
		// legacy STREAM_TYPE_PROCESS_OPEN handler. Gated by CapProcess.
		pctx.newHostFunc("host_process_spawn", []api.ValueType{api.ValueTypeI64},
			[]api.ValueType{api.ValueTypeI64}, (*pluginCtx).hostProcessSpawn),
		pctx.newHostFunc("host_process_relay", []api.ValueType{api.ValueTypeI64},
			[]api.ValueType{api.ValueTypeI64}, (*pluginCtx).hostProcessRelay),
		pctx.newHostFunc("host_process_kill", []api.ValueType{api.ValueTypeI64},
			[]api.ValueType{api.ValueTypeI64}, (*pluginCtx).hostProcessKill),

		// Outbound TCP dial — framework primitive for plugins that
		// need a raw bidirectional byte pipe to a host:port target.
		// Currently no system plugin claims it; preserved as an
		// extension point for future port-forward / proxy plugins.
		// Gated by CapNetDial.
		pctx.newHostFunc("host_net_dial", []api.ValueType{api.ValueTypeI64},
			[]api.ValueType{api.ValueTypeI64}, (*pluginCtx).hostNetDial),
		pctx.newHostFunc("host_net_relay", []api.ValueType{api.ValueTypeI64},
			[]api.ValueType{api.ValueTypeI64}, (*pluginCtx).hostNetRelay),
		pctx.newHostFunc("host_net_close", []api.ValueType{api.ValueTypeI64},
			[]api.ValueType{api.ValueTypeI64}, (*pluginCtx).hostNetClose),

		// Inbound TCP listen — framework primitive paired with
		// host_net_dial for plugins that need to bind a port.
		// Same "no current consumer; reserved for future port-
		// forward / proxy plugins" status. Gated by CapNetListen +
		// manifest's net.listen.binds allowlist (glob-matched).
		pctx.newHostFunc("host_net_listen", []api.ValueType{api.ValueTypeI64},
			[]api.ValueType{api.ValueTypeI64}, (*pluginCtx).hostNetListen),
		pctx.newHostFunc("host_net_accept", []api.ValueType{api.ValueTypeI64},
			[]api.ValueType{api.ValueTypeI64}, (*pluginCtx).hostNetAccept),
	}
}

// hostMethod is a host function implementation on pluginCtx.
type hostMethod func(*pluginCtx, context.Context, *extism.CurrentPlugin, []uint64)

func (pctx *pluginCtx) newHostFunc(name string, params, returns []api.ValueType, m hostMethod) extism.HostFunction {
	hf := extism.NewHostFunctionWithStack(name, pctx.route(lookOnlyGuard(name, asUser(name, m)), params, returns), params, returns)
	hf.SetNamespace(hostNamespace)
	return hf
}

// route calls m with the pluginCtx of the calling instance, which
// instance.call puts into the context: all instances share the module's host
// functions. A call without one, as in tests, uses pctx.
//
// In a typed stream it also frees each result once the next call comes
// (streamCtx.freeLastResult).
func (pctx *pluginCtx) route(m hostMethod, params, returns []api.ValueType) func(context.Context, *extism.CurrentPlugin, []uint64) {
	returnsBlock := len(returns) == 1 && returns[0] == api.ValueTypeI64
	return func(ctx context.Context, p *extism.CurrentPlugin, stack []uint64) {
		target := pctx
		if inst, ok := ctx.Value(instanceCtxKey{}).(*pluginCtx); ok && inst != nil {
			target = inst
		}
		s := target.activeStream()
		if s == nil || s.wire == nil {
			m(target, ctx, p, stack)
			return
		}
		s.freeLastResult(p, stack[:len(params)])
		m(target, ctx, p, stack)
		if returnsBlock {
			s.lastResult = stack[0]
		}
	}
}

// forInstance returns the pluginCtx for one pooled instance: the same
// plugin-wide settings and shared stores (log ring, browse snapshots,
// KV directory), with fresh per-call state (active stream, directory
// walk handles, correlation id, process and TCP handle tables).
func (pctx *pluginCtx) forInstance() *pluginCtx {
	return &pluginCtx{
		id:              pctx.id,
		manifest:        pctx.manifest,
		granted:         pctx.granted,
		stateDir:        pctx.stateDir,
		logSink:         pctx.logSink,
		secrets:         pctx.secrets,
		now:             pctx.now,
		maxFileReadSize: pctx.maxFileReadSize,
		maxKVValueSize:  pctx.maxKVValueSize,
		browse:          pctx.browse,
		procRoot:        pctx.procRoot,
	}
}

// setCorrelationID records the correlation id of the call starting on
// this instance.
func (pctx *pluginCtx) setCorrelationID(id string) {
	pctx.corr.Store(&id)
}

// correlationID is the id of the call in flight, or "".
func (pctx *pluginCtx) correlationID() string {
	if v := pctx.corr.Load(); v != nil {
		return *v
	}
	return ""
}

// setMethod records the plugin method of the call starting on this instance.
func (pctx *pluginCtx) setMethod(method string) {
	pctx.curMethod.Store(&method)
}

// method is the plugin method of the call in flight, or "" when none is set
// (so the look-only command gate refuses a call it cannot attribute).
func (pctx *pluginCtx) method() string {
	if v := pctx.curMethod.Load(); v != nil {
		return *v
	}
	return ""
}

// envelope is the JSON shape every host function returns. Ok=true with
// Data populated for the success case; Ok=false with Error populated
// for capability_denied / IO errors. Plugins MUST tolerate Data being
// any of {string, base64-bytes, object} — the per-call doc spells out
// which shape applies.
type envelope struct {
	Ok    bool            `json:"ok"`
	Data  json.RawMessage `json:"data,omitempty"`
	Error string          `json:"error,omitempty"`
}

// returnEnvelope writes the envelope into plugin memory and stuffs the
// resulting offset into stack[0]. On allocator failure we fall back to
// returning offset=0 — the plugin's PDK should treat that as a
// host-side error.
func returnEnvelope(p *extism.CurrentPlugin, stack []uint64, env envelope) {
	b, err := json.Marshal(env)
	if err != nil {
		stack[0] = 0
		return
	}
	off, err := p.WriteBytes(b)
	if err != nil {
		stack[0] = 0
		return
	}
	stack[0] = off
}

func denied(reason string) envelope {
	return envelope{Ok: false, Error: "capability_denied: " + reason}
}
func failed(reason string) envelope { return envelope{Ok: false, Error: reason} }
func okData(d any) envelope {
	b, _ := json.Marshal(d)
	return envelope{Ok: true, Data: b}
}

// readStringArg pulls one string out of a single-i64 stack slot.
func readStringArg(p *extism.CurrentPlugin, slot uint64) (string, error) {
	return p.ReadString(slot)
}

// rawJSONString quotes s as a JSON string literal so it can be embedded
// in envelope.Data without re-marshalling the entire payload through
// json.Marshal. Used by host_kv_get / host_fs_read where Data is a raw
// string (not a structured object) and the value may be large.
func rawJSONString(s string) json.RawMessage {
	b, _ := json.Marshal(s)
	return json.RawMessage(b)
}
