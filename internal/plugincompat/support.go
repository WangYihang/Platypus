package plugincompat

import (
	"sort"
	"strings"
)

// Wasm import modules a plugin may reference.
const (
	// ModulePlatypus is the namespace of the agent's own host
	// functions (internal/agent/plugin/host_funcs.go).
	ModulePlatypus = "platypus"
	// ModuleExtismKernel is the extism runtime kernel (alloc, input,
	// output, var, config, log, ...). The agent gets it from the extism
	// go-sdk it links, not from its own registration table.
	ModuleExtismKernel = "extism:host/env"
	// ModuleExtismUser is extism's default namespace for host
	// functions. The agent registers nothing there, so an import from
	// it can never resolve.
	ModuleExtismUser = "extism:host/user"
	// ModuleWASI is WASI preview 1. Every agent enables it
	// (internal/agent/plugin/loader.go: EnableWasi).
	ModuleWASI = "wasi_snapshot_preview1"
)

// Feature flags an agent may advertise for protocol changes that are
// not host functions.
const (
	// FeatureContinuation: the agent's typed-RPC bridge knows the
	// `continuation` field resumable jobs put on typed requests
	// (ConfigAuditRequest.continuation). An agent without it rejects
	// that field, so a resumable job on it would fail mid-way.
	FeatureContinuation = "plugin_continuation"
	// FeatureTolerantTypedResponses: the agent's typed-RPC bridges
	// ignore unknown fields when decoding a plugin's JSON response, so
	// a plugin may add response fields (e.g. sys-config-audit 3.1.0's
	// coverage) without breaking the agent. An agent without it
	// rejects such a response.
	FeatureTolerantTypedResponses = "typed_response_unknown_fields"
	// FeatureListdirStream: host_fs_listdir_page with "order": "fs" streams
	// the directory unsorted. An agent without it pages by name, which is only
	// slower, so plugins need not require it.
	FeatureListdirStream = "listdir_stream"
	// FeatureListdirSnapshot: host_fs_listdir_page with "order": "snapshot"
	// pages a snapshot that the agent keeps, with offset, total, sort and
	// filter. An agent without it pages by name and returns no "order", so a
	// plugin can tell; the server tells by ListDirResponse.browse.
	FeatureListdirSnapshot = "listdir_snapshot"
	// FeatureLogForward: the agent forwards its own and its plugins'
	// log lines over STREAM_TYPE_LOG_FORWARD and applies the
	// forwarding level the server pushes on that stream. An
	// agent without it forwards nothing; the server shows its logs
	// view as unavailable for that host.
	FeatureLogForward = "log_forward"
	// FeatureExecMaxOutput: host_exec honours max_output_bytes, keeps the tail
	// of each stream and reports stdout_truncated and stderr_truncated. An
	// agent without it ignores the field, so a plugin requires it only when it
	// needs the limit or reads the flags.
	FeatureExecMaxOutput = "exec_max_output"
	// FeatureExecRaw: the agent knows ExecRequest.raw, the output of a command
	// byte by byte. Others answer with text all the same.
	FeatureExecRaw = "exec_raw"
	// FeatureFSStatOwner: host_fs_stat and the host_fs_listdir(_page)
	// entries carry the owner's numeric "uid" and "gid" on unix agents.
	// An agent without it, or on Windows, omits both fields,
	// so a plugin reports the owner as unknown rather than requiring
	// this flag.
	FeatureFSStatOwner = "fs_stat_owner"
	// FeatureHostMetrics: the agent measures CPU, memory, disk and
	// network usage and sends it over STREAM_TYPE_HOST_METRICS.
	// An agent without it leaves no usage history.
	FeatureHostMetrics = "host_metrics"
	// FeatureStreamResultsFreed: in a typed stream the agent frees each
	// host function result once the plugin makes its next call.
	// On an agent without it a plugin that does not free them itself
	// (sys-files-write before 1.0.2) runs out of memory: see
	// operations.HostFiles.CheckWrite.
	FeatureStreamResultsFreed = "stream_results_freed"
	// FeatureFileWriteAppend: a FILE_WRITE with append set adds to the
	// end of the file. An agent without it writes from the start.
	FeatureFileWriteAppend = "file_write_append"
	// FeatureFileReadStops: a FILE_READ or FILE_ARCHIVE ends as soon as
	// the server closes its side. Other agents wait minutes for the
	// server to read on, and hold a plugin instance meanwhile.
	FeatureFileReadStops = "file_read_stops"
	// FeatureFSReadToStream: host_fs_read_range with "to_stream" sends the
	// range to the FILE_READ stream the plugin serves and returns "sent". An
	// agent without it returns the first 256 KiB as before, so a plugin can
	// tell and need not require it.
	FeatureFSReadToStream = "fs_read_to_stream"
	// FeatureFileUploadParts: the agent serves STREAM_TYPE_FILE_UPLOAD,
	// file uploads in parts that survive a lost connection. No
	// plugin needs it; the server falls back to one FILE_WRITE stream.
	FeatureFileUploadParts = "file_upload_parts"
	// FeatureFileUploadExact: such an upload can refuse links on the way, and
	// has its owner and mode before it has its name. Files for many hosts
	// need it.
	FeatureFileUploadExact = "file_upload_exact"
	// FeatureTCPConnect: the agent opens TCP connections for port
	// forwarding (STREAM_TYPE_TCP_CONNECT, #491). Agents without it, or
	// started with --no-forwarding, reject the stream type.
	FeatureTCPConnect = "tcp_connect"
	// FeatureNeighbours: the agent answers a NeighboursRequest and says which
	// of its network interfaces others can see. Linux only.
	FeatureNeighbours = "neighbours"
	// FeatureDiskSpace: the agent serves STREAM_TYPE_DISK_SPACE, the search
	// for what uses the space of a file system. On a system where it
	// cannot search, it says so.
	FeatureDiskSpace = "disk_space"
	// FeatureAgentEnd: the agent serves STREAM_TYPE_AGENT_END: it stops, or
	// removes itself from the host. Older ones have to be stopped there.
	FeatureAgentEnd = "agent_end"
	// FeatureWindowsSecurity: on Windows the agent runs the security checks of
	// sys-security-windows. Older ones ask sys-security, which is for
	// Linux only.
	FeatureWindowsSecurity = "windows_security"
	// FeatureConnectCheck: the agent answers a ConnectCheckRequest, whether it
	// reaches an address and port (#606).
	FeatureConnectCheck = "connect_check"
	// FeatureFixedCommands: the agent has the capability `commands`
	// (docs/design/fixed-commands.md). Linux only. An agent without it skips
	// the field, so ParseManifest asks every such manifest for this flag.
	FeatureFixedCommands = "fixed_commands"
	// FeatureRunAsUser: the agent serves STREAM_TYPE_AS_USER for terminals and
	// commands, and on Linux for files (docs/design/run-as-user.md). Not on Windows. That it can
	// become a user, it says only when asked: it has to run as root.
	FeatureRunAsUser = "run_as_user"
	// FeatureSSH: the agent serves STREAM_TYPE_SSH, also as a user of the host
	// (docs/design/ssh-tools.md).
	FeatureSSH = "ssh"
	// FeatureDropPlace: the agent serves STREAM_TYPE_DROP_PLACE, where files
	// belong that are dropped on a terminal or a desktop (#674), and on Windows
	// takes an upload as who is signed in there.
	FeatureDropPlace = "drop_place"
	// FeaturePluginSettings: the agent serves PluginConfigureRequest and says
	// which settings a plugin takes (docs/design/plugin-secrets.md).
	FeaturePluginSettings = "plugin_settings"
	// FeatureDirect: the agent serves STREAM_TYPE_DIRECT, files that go
	// directly between it and the computer of a user (#646). One started with
	// --no-direct rejects the stream type.
	FeatureDirect = "direct"
	// FeatureLookOnly: the host is set to look only (docs/design/look-only.md).
	// The agent answers what looks and refuses all that runs, writes, connects
	// or installs; the server cannot change that. Said at each connection so
	// the server shows it and leaves the host out of what it would refuse. The
	// server does not set it; whoever runs the host does, on the host.
	FeatureLookOnly = "look_only"
)

// Advertisement is what an agent reports about its plugin runtime: the
// names of the host functions it registers under ModulePlatypus, and
// its feature flags. A nil *Advertisement means the agent reported
// nothing (built before #406), see Resolve.
type Advertisement struct {
	HostFunctions []string `json:"host_functions"`
	Features      []string `json:"features"`
}

// LegacyHostFunctions are the host functions every agent built before
// #406 registers: the registration table as it stood before #403 added
// host_fs_listdir_page (git log -p internal/agent/plugin/host_funcs.go,
// commit ec9538b). This is a historical snapshot and never grows; an
// agent that registers more says so in its Advertisement.
var LegacyHostFunctions = []string{
	"host_log",
	"host_kv_get",
	"host_kv_put",
	"host_fs_read",
	"host_fs_read_range",
	"host_fs_listdir",
	"host_fs_stat",
	"host_fs_write",
	"host_fs_mkdir",
	"host_fs_chmod",
	"host_fs_delete",
	"host_fs_rename",
	"host_exec",
	"host_uname",
	"host_http",
	"host_stream_read",
	"host_stream_write",
	"host_stream_close",
	"host_fs_write_range",
	"host_process_spawn",
	"host_process_relay",
	"host_process_kill",
	"host_net_dial",
	"host_net_relay",
	"host_net_close",
	"host_net_listen",
	"host_net_accept",
}

// ExtismKernelFunctions are the exports of the kernel module
// (ModuleExtismKernel) of extism go-sdk v1.7.1, which every agent so far
// links. An agent cannot list them itself, as the go-sdk keeps the module
// private. When the agent moves to one with more functions, advertise them
// with a feature.
var ExtismKernelFunctions = []string{
	"alloc", "free", "length", "length_unsafe", "reset",
	"load_u8", "load_u64", "store_u8", "store_u64",
	"input_load_u8", "input_load_u64", "input_set", "input_length", "input_offset",
	"output_set", "output_length", "output_offset",
	"error_set", "error_get", "memory_bytes",
	"config_get", "var_get", "var_set",
	"http_request", "http_status_code", "http_headers",
	"get_log_level", "log_trace", "log_debug", "log_info", "log_warn", "log_error",
}

// Support is an agent's resolved support set.
type Support struct {
	// Legacy is true when the agent advertised nothing; the sets then
	// hold the legacy defaults.
	Legacy        bool
	HostFunctions map[string]bool
	Features      map[string]bool
}

// Resolve turns an advertisement into a Support. nil means a legacy
// agent: only LegacyHostFunctions and no features.
func Resolve(adv *Advertisement) Support {
	if adv == nil {
		return Support{Legacy: true, HostFunctions: toSet(LegacyHostFunctions), Features: map[string]bool{}}
	}
	return Support{HostFunctions: toSet(adv.HostFunctions), Features: toSet(adv.Features)}
}

// HasFeature reports whether the agent advertised the feature flag.
func (s Support) HasFeature(f string) bool { return s.Features[f] }

// Requirements is what a plugin build needs from the agent, read from
// its wasm import section.
type Requirements struct {
	// HostFunctions are the ModulePlatypus imports.
	HostFunctions []string
	// Kernel are the ModuleExtismKernel imports.
	Kernel []string
	// Unresolvable are imports from modules no agent provides, as
	// "module::name".
	Unresolvable []string
	// Features are the agent feature flags the plugin's manifest
	// declares in requires_features: protocol changes a wasm import
	// list cannot show, such as a new field in a typed response.
	Features []string
}

var kernelSet = toSet(ExtismKernelFunctions)

// RequirementsOf groups a module's imports by provider. WASI imports
// are dropped: every agent provides WASI.
func RequirementsOf(imports []Import) Requirements {
	var req Requirements
	for _, im := range imports {
		switch im.Module {
		case ModulePlatypus:
			req.HostFunctions = append(req.HostFunctions, im.Name)
		case ModuleExtismKernel:
			req.Kernel = append(req.Kernel, im.Name)
		case ModuleWASI:
		default:
			req.Unresolvable = append(req.Unresolvable, im.Module+"::"+im.Name)
		}
	}
	req.HostFunctions = sortedUnique(req.HostFunctions)
	req.Kernel = sortedUnique(req.Kernel)
	req.Unresolvable = sortedUnique(req.Unresolvable)
	return req
}

// Verdict is the result of checking a plugin build against an agent.
type Verdict struct {
	// Missing lists what the agent lacks: platypus host function
	// names bare, kernel functions as "extism:host/env::name",
	// unresolvable imports as "module::name", features as
	// "feature <name>".
	Missing []string
	// Unsupported is true when an import can never resolve on any
	// agent (unknown module); upgrading the agent will not help.
	Unsupported bool
}

// OK reports whether the agent can run the plugin.
func (v Verdict) OK() bool { return len(v.Missing) == 0 }

// Reason is the operator-facing explanation, e.g.
// "needs agent upgrade: missing host_fs_listdir_page". Empty when OK.
func (v Verdict) Reason() string {
	if v.OK() {
		return ""
	}
	if v.Unsupported {
		return "unsupported plugin: imports " + strings.Join(v.Missing, ", ") + " that no agent provides"
	}
	return NeedsUpgradePrefix + "missing " + strings.Join(v.Missing, ", ")
}

// NeedsUpgradePrefix starts every "agent too old" reason, so callers
// and the UI can recognise it.
const NeedsUpgradePrefix = "needs agent upgrade: "

// Check reports what the agent lacks to load a plugin with req.
func Check(req Requirements, s Support) Verdict {
	var v Verdict
	if len(req.Unresolvable) > 0 {
		v.Unsupported = true
		v.Missing = append(v.Missing, req.Unresolvable...)
		return v
	}
	for _, f := range req.HostFunctions {
		if !s.HostFunctions[f] {
			v.Missing = append(v.Missing, f)
		}
	}
	for _, f := range req.Kernel {
		if !kernelSet[f] {
			v.Missing = append(v.Missing, ModuleExtismKernel+"::"+f)
		}
	}
	for _, f := range req.Features {
		if !s.HasFeature(f) {
			v.Missing = append(v.Missing, "feature "+f)
		}
	}
	return v
}

// CheckFeature reports whether the agent has feature f.
func CheckFeature(f string, s Support) Verdict {
	if s.HasFeature(f) {
		return Verdict{}
	}
	return Verdict{Missing: []string{"feature " + f}}
}

func toSet(xs []string) map[string]bool {
	m := make(map[string]bool, len(xs))
	for _, x := range xs {
		m[x] = true
	}
	return m
}

func sortedUnique(xs []string) []string {
	if len(xs) == 0 {
		return nil
	}
	sort.Strings(xs)
	out := xs[:1]
	for _, x := range xs[1:] {
		if x != out[len(out)-1] {
			out = append(out, x)
		}
	}
	return out
}
