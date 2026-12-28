package pluginbundle

import "gopkg.in/yaml.v3"

// CapabilityID is the stable string a plugin uses to declare access to
// a host-function family. The set is fixed agent-side: a plugin cannot
// invent new capabilities. Keeping this list short and grep-able is
// deliberate — every value here corresponds to enforcement code in
// host_*.go.
type CapabilityID string

const (
	CapLog      CapabilityID = "log"      // host_log; granted implicitly to every plugin
	CapKV       CapabilityID = "kv"       // host_kv_get/put under plugin's own namespace
	CapSysInfo  CapabilityID = "sysinfo"  // host_uname: read-only host snapshot (os/arch)
	CapExec     CapabilityID = "exec"     // host_exec; requires Capabilities.Exec.Commands allowlist
	CapCommands CapabilityID = "commands" // host_command: whole command lines of Capabilities.Commands; does not include CapExec
	CapFSRead   CapabilityID = "fs.read"  // host_fs_read/listdir/stat; requires Capabilities.FSRead.Paths
	CapFSWrite  CapabilityID = "fs.write" // host_fs_write/mkdir/chmod/rename/delete; requires Capabilities.FSWrite.Paths
	CapNetHTTP  CapabilityID = "net.http" // host_http; requires Capabilities.NetHTTP.Hosts
	// CapProcess gates streaming process spawn. It is apart from CapExec,
	// which runs a short command and returns its output: this is an
	// interactive terminal, an operator's full shell.
	CapProcess CapabilityID = "process"
	// CapNetDial gates outbound TCP. It is apart from CapNetHTTP, which is
	// limited to declared hosts: this is a raw connection to anything the
	// agent can reach. The install dialog warns of it. No system plugin
	// declares it.
	CapNetDial CapabilityID = "net.dial"
	// CapNetListen gates inbound TCP listen — host_net_listen /
	// _accept. Distinct from CapNetDial because listening on a port
	// is a different threat model (anyone on the network can connect
	// to a bound port; operator should authorize binds explicitly).
	// Same "extension-point-only" status as CapNetDial.
	CapNetListen CapabilityID = "net.listen"
)

// AllCapabilityIDs is every capability in the order of display. Code with data
// for each capability checks at its start that it covers this list.
var AllCapabilityIDs = []CapabilityID{
	CapLog, CapKV, CapSysInfo,
	CapExec, CapCommands, CapFSRead, CapFSWrite,
	CapNetHTTP, CapProcess, CapNetDial, CapNetListen,
}

// AllCapabilities returns the same list as a fresh slice so
// callers can sort / filter without mutating the package-level
// authority. Cheap (11 entries); allocates once per call.
func AllCapabilities() []CapabilityID {
	out := make([]CapabilityID, len(AllCapabilityIDs))
	copy(out, AllCapabilityIDs)
	return out
}

// allCapabilities is the lookup-friendly companion to
// AllCapabilityIDs, used by manifest validation to reject manifests
// that ask for unknown capabilities. Initialised from
// AllCapabilityIDs so adding a constant up there + the slice entry
// is the single source of truth.
var allCapabilities = func() map[CapabilityID]struct{} {
	m := make(map[CapabilityID]struct{}, len(AllCapabilityIDs))
	for _, c := range AllCapabilityIDs {
		m[c] = struct{}{}
	}
	return m
}()

// ParseCapabilityID returns the capability with that name, false if there is
// none.
func ParseCapabilityID(s string) (CapabilityID, bool) {
	c := CapabilityID(s)
	_, ok := allCapabilities[c]
	if !ok {
		return "", false
	}
	return c, true
}

// CapabilityIDsFromStrings converts the names in a protobuf message and drops
// unknown ones; ValidateGranted is what rejects them with a reason.
func CapabilityIDsFromStrings(in []string) []CapabilityID {
	if len(in) == 0 {
		return nil
	}
	out := make([]CapabilityID, 0, len(in))
	for _, s := range in {
		if c, ok := ParseCapabilityID(s); ok {
			out = append(out, c)
		}
	}
	return out
}

// CapabilityIDsToStrings is the inverse adapter, used when
// building a wire-shape `repeated string` for proto. The naming
// mirrors CapabilityIDsFromStrings so call sites read symmetrically.
func CapabilityIDsToStrings(in []CapabilityID) []string {
	if len(in) == 0 {
		return nil
	}
	out := make([]string, 0, len(in))
	for _, c := range in {
		out = append(out, string(c))
	}
	return out
}

// Manifest is the plugin.yaml spec. See docs/plugins/AUTHORS.md for the
// authoring side. Validation lives in manifest_validate.go so the
// pure-data type definitions stay easy to skim.
type Manifest struct {
	APIVersion   int                  `yaml:"api_version"`
	ID           string               `yaml:"id"`
	Name         string               `yaml:"name"`
	Version      string               `yaml:"version"`
	Author       ManifestAuthor       `yaml:"author"`
	License      string               `yaml:"license"`
	Homepage     string               `yaml:"homepage"`
	Description  string               `yaml:"description"`
	Runtime      ManifestRuntime      `yaml:"runtime"`
	RPC          []ManifestRPC        `yaml:"rpc"`
	Streams      []ManifestStream     `yaml:"streams,omitempty"`
	Capabilities ManifestCapabilities `yaml:"capabilities"`
	Resources    ManifestResources    `yaml:"resources"`
	Signature    ManifestSignature    `yaml:"signature"`
	// RequiresFeatures lists agent feature flags the plugin depends on
	// beyond its wasm imports (see plugincompat.Feature*). The server
	// reads it to hold the plugin back from agents that lack a flag,
	// and the agent refuses the install itself when it lacks one
	// (checkRequiredFeatures), for installs that bypass the server.
	RequiresFeatures []string `yaml:"requires_features,omitempty"`
	// Config declares the deployment-time configuration shape for
	// this plugin. Optional — plugins that take all their parameters
	// at RPC-call time can leave it empty. Nothing checks a config
	// against it yet: the plugin reads what the server sent as
	// platypus_config (docs/plugins/CONFIG_AUTHORING.md).
	Config ManifestConfig `yaml:"config,omitempty"`
	// Translations has the name and description in other languages, by
	// language code such as "zh". What is missing is shown in English. Agents
	// before 2.10.0 ignore it.
	Translations map[string]ManifestText `yaml:"translations,omitempty"`
}

// ManifestText is what people read of a plugin in one language.
type ManifestText struct {
	Name        string `yaml:"name,omitempty" json:"name,omitempty"`
	Description string `yaml:"description,omitempty" json:"description,omitempty"`
}

// ManifestConfig declares the configuration a plugin takes.
//
//   - Schema: a JSON Schema (draft 2020-12), passed on as it is.
//   - Defaults: values for the reader; they are not merged into what the
//     plugin receives.
//   - SecretFields: JSON pointers of the settings that take a secret of the
//     project (docs/design/plugin-secrets.md).
//   - SchemaVersion: bumped on breaking changes. Settings that were saved on a
//     host for another version are not sent.
type ManifestConfig struct {
	Schema        yaml.Node `yaml:"schema,omitempty"`
	Defaults      yaml.Node `yaml:"defaults,omitempty"`
	SecretFields  []string  `yaml:"secret_fields,omitempty"`
	SchemaVersion int       `yaml:"schema_version,omitempty"`
}

// ManifestStream declares a stream the plugin's wasm handles, see
// docs/design/streaming-abi.md. The agent's stream dispatcher asks the
// registry who claims a stream type and hands the stream to that plugin.
type ManifestStream struct {
	// Name is the plugin-author-facing label for the stream — useful
	// in audit logs ("plugin X handled stream foo"). Free-form;
	// uniqueness is per-plugin not global.
	Name string `yaml:"name"`

	// StreamType is the wire-level v2pb.StreamType value (string form
	// matching the proto enum: "STREAM_TYPE_PROCESS_OPEN", etc.).
	// One plugin may claim multiple stream types via multiple
	// ManifestStream entries.
	StreamType string `yaml:"stream_type"`

	// HostHandler is "wasm:<method_name>", the export that handles the
	// stream.
	HostHandler string `yaml:"host_handler"`
}

type ManifestAuthor struct {
	Name  string `yaml:"name"`
	Email string `yaml:"email"`
}

type ManifestRuntime struct {
	Type  string `yaml:"type"`  // "wasm"; only valid value in MVP
	Entry string `yaml:"entry"` // .wasm filename relative to manifest
	ABI   string `yaml:"abi"`   // "extism/1"
	// Lang is informational (the agent doesn't branch on it). Useful
	// for the web UI / authoring docs to render a "written in Rust"
	// vs "written in Go" badge. Plugin authors are expected to set
	// this honestly so the operator-facing tooling can surface it;
	// it's not a security boundary.
	Lang string `yaml:"lang,omitempty"`

	// OSTargets and ArchTargets are the GOOS and GOARCH the server pushes this
	// plugin to; empty means all. Only the server checks them, in
	// reconcileSystemPlugins, not the agent at an install.
	OSTargets   []string `yaml:"os_targets,omitempty"`
	ArchTargets []string `yaml:"arch_targets,omitempty"`
}

// Methods are the names of the methods, without the streams.
func (m *Manifest) Methods() []string {
	out := make([]string, len(m.RPC))
	for i, r := range m.RPC {
		out[i] = r.Name
	}
	return out
}

type ManifestRPC struct {
	Name            string         `yaml:"name"` // wasm export name
	Request         ManifestSchema `yaml:"request"`
	Response        ManifestSchema `yaml:"response"`
	ProtoDescriptor string         `yaml:"proto_descriptor"` // optional FileDescriptorSet path
}

type ManifestSchema struct {
	Proto string `yaml:"proto"` // protobuf message name; informational
}

type ManifestCapabilities struct {
	Exec      *CapExecSpec      `yaml:"exec,omitempty"`
	Commands  CapCommandsSpec   `yaml:"commands,omitempty"`
	FSRead    *CapFSReadSpec    `yaml:"fs.read,omitempty"`
	FSWrite   *CapFSWriteSpec   `yaml:"fs.write,omitempty"`
	NetHTTP   *CapNetHTTPSpec   `yaml:"net.http,omitempty"`
	Process   *CapProcessSpec   `yaml:"process,omitempty"`
	NetDial   *CapNetDialSpec   `yaml:"net.dial,omitempty"`
	NetListen *CapNetListenSpec `yaml:"net.listen,omitempty"`
	KV        bool              `yaml:"kv,omitempty"`
	SysInfo   bool              `yaml:"sysinfo,omitempty"`
}

// CapExecSpec.Commands is the exact-path allowlist of executables the
// plugin is permitted to run. Wildcards are NOT supported by design —
// the operator should be able to read this list and know precisely
// what binaries the plugin can spawn.
type CapExecSpec struct {
	Commands []string `yaml:"commands"`
}

// CapFSReadSpec.Paths is the directory allowlist; reads are permitted
// only for paths that are equal to or descend from one of these. Symlink
// traversal is NOT followed across allowlist boundaries (resolved
// runtime-side in host_fs.go).
type CapFSReadSpec struct {
	Paths []string `yaml:"paths"`
}

// CapFSWriteSpec.Paths is the directory allowlist for fs mutations:
// create / delete / rename / chmod under one of these. Same
// component-aware + symlink-resolved enforcement as CapFSReadSpec.
type CapFSWriteSpec struct {
	Paths []string `yaml:"paths"`
}

// CapNetHTTPSpec.Hosts is the allowlist for outbound HTTP. Each entry
// is a literal hostname (no scheme, no port, no wildcard). Address
// literals (127.0.0.1, ::1) are accepted.
type CapNetHTTPSpec struct {
	Hosts []string `yaml:"hosts"`
}

// CapProcessSpec.Commands is the exact-path allowlist for streaming
// process spawn. Same posture as CapExecSpec: literal paths only, no
// wildcards, so an operator reading the manifest knows precisely
// which binaries the plugin can launch as an interactive PTY.
type CapProcessSpec struct {
	Commands []string `yaml:"commands"`
}

// CapNetDialSpec.Targets is the exact "host:port" allowlist for
// outbound TCP dial. Each entry is a literal target ("10.0.0.5:22",
// "internal-svc:8080") or "*" for unrestricted. "*" is effectively
// SSRF authority and the install dialog flags it prominently.
type CapNetDialSpec struct {
	Targets []string `yaml:"targets"`
}

// Binds are the addresses host_net_listen accepts: "host:port" or a glob such
// as `127.0.0.1:*`, not a range of ports. "*:*" allows privileged ports too
// when the agent runs as root.
type CapNetListenSpec struct {
	Binds []string `yaml:"binds"`
}

type ManifestResources struct {
	MaxMemoryMB     uint32 `yaml:"max_memory_mb"`     // mapped to wazero MemoryLimitPages
	MaxInvocationMS uint64 `yaml:"max_invocation_ms"` // of a call; a stream: plugin/stream_clock.go
	MaxFuel         uint64 `yaml:"max_fuel"`          // accepted, as signed manifests may have it, but not applied

	// MaxInstances limits the instances of this plugin in the agent's pool
	// (internal/agent/plugin/pool.go). 0 is the default, 4, or 16 with
	// streams. 1 runs one call after the other, for wasm that keeps state
	// between calls. The agent may use fewer, to stay within the memory
	// budget.
	MaxInstances uint32 `yaml:"max_instances"`
}

// ManifestSignature carries verification metadata. Algo is fixed to
// "minisign-ed25519" for MVP; the field exists so future algorithms
// can be added without renaming.
type ManifestSignature struct {
	Algo    string `yaml:"algo"`
	KeyID   string `yaml:"key_id"`
	SigFile string `yaml:"sig_file"`
}
