package lookonly

import (
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// Verdict is what a look-only agent does with a request.
type Verdict int

const (
	// Refuse: the agent rejects the request. The default for anything not on a
	// list, so a stream type or a method a later version adds is refused until
	// it is classified here.
	Refuse Verdict = iota
	// Allow: the agent serves the request. It is one that only looks.
	Allow
	// Inspect: the agent looks deeper before deciding — the method of an RPC,
	// the operation of a plugin-management request, the target of an install.
	Inspect
	// GateCommand: a host function that runs a command (host_exec, host_command).
	// It is not refused outright; the handler checks the exact command against
	// the per-(plugin, method) command table (CheckExecCommand / CheckFixedCommand)
	// and refuses anything it does not name.
	GateCommand
)

// RefuseCode is the StreamReject code and the RpcResponse error prefix for a
// request a look-only host will not serve. The server shows it and offers the
// command that lifts it on the host.
const RefuseCode = "host_look_only"

// RefuseMessage explains the refusal and names the command that lifts it on
// the host, as the web UI shows for an old link to a refused view.
func RefuseMessage() string {
	return RefuseCode + ": this host is set to look only, so it answers what looks " +
		"and refuses this. To lift it, run `sudo platypus-agent look-only off` on the host."
}

// streamVerdicts classifies every v2pb.StreamType the server can open to the
// agent (docs/design/look-only.md, "Every request to the agent"). A type that
// is missing here reads as Refuse through StreamVerdict; TestStreamVerdict_Exhaustive
// fails for one left out, so a new type is a deliberate choice, not an opening.
var streamVerdicts = map[v2pb.StreamType]Verdict{
	v2pb.StreamType_STREAM_TYPE_UNSPECIFIED: Refuse, // no type named → nothing to serve

	// Runs: terminals, commands, programs.
	v2pb.StreamType_STREAM_TYPE_PROCESS_OPEN: Refuse, // terminal, container terminal, container logs
	v2pb.StreamType_STREAM_TYPE_SSH:          Refuse, // terminal, commands and files
	v2pb.StreamType_STREAM_TYPE_AS_USER:      Refuse, // wraps the three above and files, as another user
	v2pb.StreamType_STREAM_TYPE_DROP_PLACE:   Refuse, // only for a terminal or a desktop

	// Writes or sends files.
	v2pb.StreamType_STREAM_TYPE_FILE_WRITE:  Refuse,
	v2pb.StreamType_STREAM_TYPE_FILE_UPLOAD: Refuse,
	v2pb.StreamType_STREAM_TYPE_DIRECT:      Refuse, // only for copying files

	// Reads file contents (the agent is root; keys, passwords and its own key
	// are files). Names and sizes stay, through RPC list_dir/stat.
	v2pb.StreamType_STREAM_TYPE_FILE_READ:    Refuse,
	v2pb.StreamType_STREAM_TYPE_FILE_SCAN:    Refuse,
	v2pb.StreamType_STREAM_TYPE_FILE_ARCHIVE: Refuse,

	// Connects outward, or opens a port.
	v2pb.StreamType_STREAM_TYPE_TCP_CONNECT: Refuse, // reaches services that trust the host
	v2pb.StreamType_STREAM_TYPE_RELAY_HOSTS: Refuse, // opens a port for other hosts

	// Would end the agent, which would lift the option.
	v2pb.StreamType_STREAM_TYPE_AGENT_END: Refuse,

	// Carries no handler the agent serves inbound; refuse by default.
	v2pb.StreamType_STREAM_TYPE_EVENT:         Refuse,
	v2pb.StreamType_STREAM_TYPE_PLUGIN_STREAM: Refuse, // no plugin on the list has one

	// Looks deeper: the method or the operation decides.
	v2pb.StreamType_STREAM_TYPE_RPC:         Inspect, // by the RPC method (RPCMethodVerdict)
	v2pb.StreamType_STREAM_TYPE_PLUGIN_MGMT: Inspect, // by the operation (MgmtVerdict)

	// Looks: what the option is for.
	v2pb.StreamType_STREAM_TYPE_DISK_SPACE: Allow, // free space, like list_dir

	// Upgrades: only a version signed with the key built into the agent and
	// newer than its own. A taken-over server chooses when, not what.
	v2pb.StreamType_STREAM_TYPE_AGENT_UPGRADE: Allow,

	// About the connection only; the server's key stays pinned.
	v2pb.StreamType_STREAM_TYPE_LINK_DRAIN:       Allow,
	v2pb.StreamType_STREAM_TYPE_LINK_ARRIVALS:    Allow,
	v2pb.StreamType_STREAM_TYPE_SERVER_ADDRESSES: Allow,

	// The server's answers to what the agent asks: an interval, a level, a
	// certificate for the key the agent already holds.
	v2pb.StreamType_STREAM_TYPE_HOST_METRICS: Allow,
	v2pb.StreamType_STREAM_TYPE_LOG_FORWARD:  Allow,
	v2pb.StreamType_STREAM_TYPE_CERT_RENEW:   Allow,
}

// StreamVerdict is what a look-only agent does with a stream of type t. A type
// not in the table reads as Refuse, so an unclassified or later-added type is
// refused until someone puts it in streamVerdicts on purpose.
func StreamVerdict(t v2pb.StreamType) Verdict {
	if v, ok := streamVerdicts[t]; ok {
		return v
	}
	return Refuse
}

// rpcMethodVerdicts classifies every method of the native RPC switch
// (internal/agent/rpc_stream.go dispatchRPCInner). plugin_call is Inspect: the
// plugin and its method decide (PluginCallAllowed). A method missing here reads
// as Refuse through RPCMethodVerdict.
var rpcMethodVerdicts = map[string]Verdict{
	// Looks: names, sizes, owners, free space, facts of the host.
	"list_dir":             Allow,
	"stat":                 Allow,
	"sys_info":             Allow,
	"process_list":         Allow,
	"security_scan":        Allow,
	"list_security_checks": Allow,
	"list_config_auditors": Allow,
	"neighbours":           Allow, // reads a kernel table, sends nothing

	// config_audit leaks: its match field returns the first and last four
	// characters of every secret it finds. Refused here as well as on the
	// plugin, because this RPC method runs the same auditor.
	"config_audit": Refuse,

	// Runs or writes.
	"exec":   Refuse,
	"delete": Refuse,
	"rename": Refuse,
	"mkdir":  Refuse,
	"chmod":  Refuse,

	// Would make the host try any address for the server.
	"connect_check": Refuse,

	// The plugin and its method decide.
	"plugin_call": Inspect,
}

// RPCMethodVerdict is what a look-only agent does with the native RPC method,
// and whether the method is one it knows. An unknown method reads as Refuse,
// so a later-added RPC is refused until it is classified.
func RPCMethodVerdict(method string) (v Verdict, known bool) {
	if v, ok := rpcMethodVerdicts[method]; ok {
		return v, true
	}
	return Refuse, false
}

// allowedPluginMethods is the list in the agent: for each Platypus system
// plugin, the methods a look-only host answers. A plugin not here, and a
// method not in its set, are refused — including every plugin of somebody
// else and every plugin of one's own (docs/design/look-only.md, "The
// plugins"). A method the server adds to a plugin is refused until it is
// added here; TestPluginMethods_Exhaustive fails for a method of an embedded
// plugin that is neither allowed here nor in refusedPluginMethods.
//
// The decisions follow the owner's answers: contents of files refused
// (recommendation 1), environment variables and command history refused
// (recommendation 2), system logs allowed (recommendation 3). `list_file_caps`
// stays off the list. Only lists, not actions: `unit_action` is refused where
// `list_units` is allowed.
var allowedPluginMethods = map[string]map[string]bool{
	"com.platypus.sys-info": {"sys_info": true},

	// Processes (command lines are in it — what looking is for).
	"com.platypus.sys-procs-linux":   {"process_list": true},
	"com.platypus.sys-procs-darwin":  {"process_list": true},
	"com.platypus.sys-procs-windows": {"process_list": true},

	// Services and units: lists only.
	"com.platypus.sys-systemd-linux":    {"list_units": true, "collect_services": true},
	"com.platypus.sys-services-darwin":  {"list_units": true},
	"com.platypus.sys-services-windows": {"list_units": true},

	// Packages, their audits, and file-integrity reports (that a file changed,
	// not what in it).
	"com.platypus.sys-pkg-linux":         {"list_installed": true, "list_upgradable": true, "pending_updates": true, "changed_files": true, "config_checksums": true},
	"com.platypus.sys-pkg-darwin":        {"list_installed": true, "list_upgradable": true},
	"com.platypus.sys-pkg-windows":       {"list_installed": true, "list_upgradable": true},
	"com.platypus.sys-pkg-audit-linux":   {"collect_package_audit": true},
	"com.platypus.sys-pkg-audit-windows": {"collect_package_audit": true},

	// Disks, mounts, free space. list_mounts is off the list on Linux: its
	// fstab options are returned verbatim, and a CIFS/SMB line carries
	// password=/credentials= there. darwin and windows have no fstab (the
	// field is always empty) and take their options from the kernel mount
	// list, so they stay.
	"com.platypus.sys-disk-linux":     {"list_filesystems": true},
	"com.platypus.sys-disk-darwin":    {"list_filesystems": true},
	"com.platypus.sys-disk-windows":   {"list_filesystems": true},
	"com.platypus.sys-mounts-darwin":  {"list_mounts": true},
	"com.platypus.sys-mounts-windows": {"list_mounts": true},

	// Users and logins.
	"com.platypus.sys-users-linux":   {"list_users": true},
	"com.platypus.sys-users-darwin":  {"list_users": true},
	"com.platypus.sys-users-windows": {"list_users": true},
	"com.platypus.sys-logins-linux":  {"collect_auth_events": true},

	// Network, firewall, listeners.
	"com.platypus.sys-net-linux":          {"list_listeners": true, "list_connections": true},
	"com.platypus.sys-net-darwin":         {"list_listeners": true, "list_connections": true},
	"com.platypus.sys-net-windows":        {"list_listeners": true, "list_connections": true},
	"com.platypus.sys-net-security-linux": {"collect_network_security": true},
	"com.platypus.sys-firewall-linux":     {"list_firewall_rules": true, "firewall_state": true},
	"com.platypus.sys-firewall-darwin":    {"list_firewall_rules": true},
	"com.platypus.sys-firewall-windows":   {"list_firewall_rules": true},

	// Containers, hardware.
	"com.platypus.sys-containers-linux": {"collect_containers": true},
	"com.platypus.sys-hardware-linux":   {"collect_hardware": true},

	// Scheduled tasks, autostart.
	"com.platypus.sys-cron-linux":      {"list_cron_jobs": true},
	"com.platypus.sys-tasks-windows":   {"list_tasks": true},
	"com.platypus.sys-autostart-linux": {"collect_autostart": true},

	// Databases, web servers.
	"com.platypus.sys-databases-linux":   {"report": true},
	"com.platypus.sys-web-servers-linux": {"report": true},

	// SSH and security audits; config audit.
	"com.platypus.sys-ssh-audit-linux":  {"collect_ssh_config": true, "collect_ssh_keys": true},
	"com.platypus.sys-security":         {"security_scan": true, "list_security_checks": true},
	"com.platypus.sys-security-windows": {"security_scan": true, "list_security_checks": true},
	// config_audit is off the list: its "match" field returns the first and
	// last four characters of every secret it finds (in credential files, db
	// configs, shell history and process environments), which for a short or
	// middling value is most of it. list_config_auditors is static metadata.
	"com.platypus.sys-config-audit": {"list_config_auditors": true},

	// Credential files: where, not what. Development tools, repositories.
	"com.platypus.sys-credential-files-linux": {"collect_credential_files": true},
	"com.platypus.sys-devtools-linux":         {"collect_devtools": true},
	"com.platypus.sys-git-repos-linux":        {"collect_git_repos": true},

	// System logs: often hold more than one expects, but the first thing one
	// looks at (recommendation 3).
	"com.platypus.sys-journald-linux": {"query": true},
	"com.platypus.sys-log-darwin":     {"query": true},
	"com.platypus.sys-log-windows":    {"query": true},

	// Filesystem read: names, sizes and owners only.
	"com.platypus.sys-files-read": {"list_dir": true, "stat": true},
}

// refusedPluginMethods names the methods of Platypus plugins that a look-only
// host refuses, with the reason. It is not consulted at run time — anything
// not in allowedPluginMethods is already refused — but it makes the refusals
// explicit and lets TestPluginMethods_Exhaustive prove every embedded method
// is a decision, not an oversight.
var refusedPluginMethods = map[string]map[string]string{
	"com.platypus.sys-process":     {"exec": "runs anything"},
	"com.platypus.sys-files-write": {"mkdir": "writes", "chmod": "writes", "delete": "writes", "rename": "writes"},
	// read, scan and archive are stream types (FILE_READ, FILE_SCAN, FILE_ARCHIVE),
	// refused in streamVerdicts; these are the RPC methods of sys-files-read that
	// are not list_dir or stat.
	"com.platypus.sys-files-read":              {"file_contents": "contents of files", "hash_files": "reads file bytes", "newest_files": "walks the filesystem reading contents"},
	"com.platypus.sys-home-proof":              {"write_proof": "writes"},
	"com.platypus.sys-cron-reboot-linux":       {"install_reboot": "writes a boot job; the command on the host does this"},
	"com.platypus.sys-systemd-linux":           {"unit_action": "runs or changes a unit", "show_unit": "systemctl show returns Environment= with secrets"},
	"com.platypus.sys-services-darwin":         {"unit_action": "runs or changes a unit"},
	"com.platypus.sys-services-windows":        {"unit_action": "runs or changes a unit"},
	"com.platypus.sys-env-linux":               {"collect_env": "environment variables", "collect_env_files": "environment variables"},
	"com.platypus.sys-env-darwin":              {"collect_env": "environment variables", "collect_env_files": "environment variables"},
	"com.platypus.sys-env-windows":             {"collect_env": "environment variables", "collect_env_files": "environment variables"},
	"com.platypus.sys-command-history-linux":   {"collect_history": "command history"},
	"com.platypus.sys-command-history-darwin":  {"collect_history": "command history"},
	"com.platypus.sys-command-history-windows": {"collect_history": "command history"},
	"com.platypus.sys-file-caps-linux":         {"list_file_caps": "stays off the list"},
	"com.platypus.sys-config-audit":            {"config_audit": "its match field returns the first and last four characters of every secret it finds"},
	"com.platypus.sys-mounts-linux":            {"list_mounts": "fstab options are returned verbatim; a CIFS/SMB line carries password= there"},
}

// PluginCallAllowed reports whether a look-only host answers method on the
// plugin pluginID. A plugin not on the list, and a method not in its set, are
// refused.
func PluginCallAllowed(pluginID, method string) bool {
	return allowedPluginMethods[pluginID][method]
}

// MethodClassified reports whether (pluginID, method) is a decision this gate
// has made: either allowed, or explicitly refused with a reason. The
// exhaustiveness test uses it to prove no method of an embedded plugin is left
// unclassified, so a method a plugin gains is a deliberate choice here.
func MethodClassified(pluginID, method string) bool {
	if allowedPluginMethods[pluginID][method] {
		return true
	}
	_, refused := refusedPluginMethods[pluginID][method]
	return refused
}

// RefusedReason returns the recorded reason a method is refused, and whether
// one is recorded. For tests and for making the table legible.
func RefusedReason(pluginID, method string) (string, bool) {
	r, ok := refusedPluginMethods[pluginID][method]
	return r, ok
}

// PluginAllowed reports whether any method of pluginID is allowed, i.e. the
// plugin is one a look-only host installs and calls at all. Used to gate an
// install to the plugins of the list.
func PluginAllowed(pluginID string) bool {
	return len(allowedPluginMethods[pluginID]) > 0
}

// AllowedPluginIDs returns the Platypus plugins a look-only host installs and
// calls, for tests and for showing the list.
func AllowedPluginIDs() []string { return keysOf(allowedPluginMethods) }

// AllowedMethods returns the methods of pluginID a look-only host answers.
func AllowedMethods(pluginID string) []string { return boolKeys(allowedPluginMethods[pluginID]) }

// RefusedPluginIDs returns the plugins with a method explicitly refused.
func RefusedPluginIDs() []string { return keysOfStr(refusedPluginMethods) }

// RefusedMethods returns the explicitly refused methods of pluginID.
func RefusedMethods(pluginID string) []string { return strKeys(refusedPluginMethods[pluginID]) }

func keysOf(m map[string]map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

func keysOfStr(m map[string]map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

func boolKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

func strKeys(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

// mgmtVerdicts classifies the operations of a plugin-management request
// (docs/design/look-only.md). Install is Inspect: only the plugins of the list
// (PluginAllowed). An operation missing here reads as Refuse.
var mgmtVerdicts = map[string]Verdict{
	"install":   Inspect, // only the plugins of the list; without them nothing to see
	"list":      Allow,
	"get_logs":  Allow,
	"uninstall": Refuse, // not needed
	"enable":    Refuse, // settings could change what a plugin does
	"configure": Refuse,
}

// MgmtVerdict is what a look-only agent does with a plugin-management
// operation. An unknown operation reads as Refuse.
func MgmtVerdict(op string) Verdict {
	if v, ok := mgmtVerdicts[op]; ok {
		return v
	}
	return Refuse
}

// hostFuncVerdicts is the second barrier: the host functions a wasm plugin
// calls to touch the real host (internal/agent/plugin/host_funcs.go). Even a
// plugin and method the request gate allowed cannot, while look-only, run a
// command, write a file, open a socket or make an HTTP request through them.
// Reading is what looking is: reads, stats, directory lists and the plugin's
// own key-value store stay, so the methods that compute a verdict from a
// config file keep working; the method list and the answer audit (the methods
// whose answer could carry file contents, environment variables or secrets are
// off the list) keep those answers from leaking. Stream host functions act on
// a stream the request gate already judged, so they are not gated again here.
var hostFuncVerdicts = map[string]Verdict{
	// Looks and the plugin's own scratch: allowed.
	"host_log":             Allow,
	"host_kv_get":          Allow,
	"host_kv_put":          Allow, // the plugin's own store under the agent data dir, not a host file
	"host_fs_read":         Allow, // a looking method reads a file to judge it; its answer is the verdict, not the bytes
	"host_fs_read_range":   Allow,
	"host_fs_listdir":      Allow,
	"host_fs_listdir_page": Allow,
	"host_fs_stat":         Allow,
	"host_fs_readlink":     Allow, // a link's target is a name, like stat
	"host_uname":           Allow,
	"host_home_dir":        Allow,
	"host_http":            Refuse, // connects out
	"host_stream_read":     Allow,  // the stream was judged by StreamVerdict already
	"host_stream_write":    Allow,
	"host_stream_close":    Allow,

	// Writes to the host.
	"host_fs_write":       Refuse,
	"host_fs_write_range": Refuse,
	"host_fs_mkdir":       Refuse,
	"host_fs_chmod":       Refuse,
	"host_fs_delete":      Refuse,
	"host_fs_rename":      Refuse,

	// Runs. host_exec and host_command are not refused outright: the handler
	// checks the exact command against the command table (#710 c). spawn, relay
	// and kill stay refused — no look-only reader starts or signals a process.
	"host_exec":          GateCommand,
	"host_command":       GateCommand,
	"host_process_spawn": Refuse,
	"host_process_relay": Refuse,
	"host_process_kill":  Refuse,

	// Connects or listens.
	"host_net_dial":   Refuse,
	"host_net_relay":  Refuse,
	"host_net_close":  Refuse,
	"host_net_listen": Refuse,
	"host_net_accept": Refuse,
}

// HostFuncVerdict is what a look-only agent does with a host function, and
// whether the function is one it knows. An unknown host function reads as
// Refuse, so a later-added one is refused under look-only until it is
// classified here (HostFuncNames and the plugin-side test keep the two in step).
func HostFuncVerdict(name string) (v Verdict, known bool) {
	if v, ok := hostFuncVerdicts[name]; ok {
		return v, true
	}
	return Refuse, false
}

// HostFuncNames returns every classified host function name, for the test that
// proves the built host functions and this table are in step.
func HostFuncNames() []string {
	out := make([]string, 0, len(hostFuncVerdicts))
	for k := range hostFuncVerdicts {
		out = append(out, k)
	}
	return out
}
