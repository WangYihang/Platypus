package plugin

import (
	"errors"
	"runtime"
	"sort"
	"sync/atomic"

	"github.com/WangYihang/Platypus/internal/agent/lookonly"
	"github.com/WangYihang/Platypus/internal/agent/runas"
	"github.com/WangYihang/Platypus/internal/pluginbundle"
	"github.com/WangYihang/Platypus/internal/plugincompat"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// HostFunctionNames returns the names of the host functions this agent
// registers in the "platypus" import namespace, sorted. It is read off
// the registration table (buildHostFunctions) itself, so the
// advertisement can never drift from what a plugin can actually import.
// Building the table only creates closures; nothing is invoked.
func HostFunctionNames() []string {
	fns := (&pluginCtx{}).buildHostFunctions()
	out := make([]string, 0, len(fns))
	for _, f := range fns {
		if f.Namespace == hostNamespace {
			out = append(out, f.Name)
		}
	}
	sort.Strings(out)
	return out
}

// noForwarding: the agent runs with --no-forwarding.
var noForwarding atomic.Bool

// SetForwarding says whether FeatureTCPConnect is announced. Call it
// before the agent connects.
func SetForwarding(on bool) { noForwarding.Store(!on) }

// noDirect: the agent runs with --no-direct.
var noDirect atomic.Bool

// SetDirect says whether FeatureDirect is announced. Call it before the agent
// connects.
func SetDirect(on bool) { noDirect.Store(!on) }

// SupportedFeatures returns the protocol feature flags this agent
// build implements (see plugincompat.Feature*). Add a flag here when a
// change that is not a host function needs the server to know which
// agents have it.
func SupportedFeatures() []string {
	features := []string{
		// The typed-RPC bridge round-trips ConfigAuditRequest /
		// ConfigAuditResponse through protojson with this build's
		// generated code, which knows their `continuation` fields.
		plugincompat.FeatureContinuation,
		// Every typed-RPC bridge decodes plugin responses with
		// DiscardUnknown (bridge.protoUnmarshalLenient).
		plugincompat.FeatureTolerantTypedResponses,
		// host_fs_listdir_page streams in filesystem order on request.
		plugincompat.FeatureListdirStream,
		// host_fs_listdir_page serves browse snapshots on request.
		plugincompat.FeatureListdirSnapshot,
		// The agent ships its logs on STREAM_TYPE_LOG_FORWARD
		// (internal/agent/logship).
		plugincompat.FeatureLogForward,
		// host_exec bounds each captured stream to max_output_bytes,
		// keeps the tail, and reports stdout_truncated/stderr_truncated
		// (internal/agent/plugin/host_exec.go).
		plugincompat.FeatureExecMaxOutput,
		// ExecRequest.raw (internal/agent/plugin/bridge/exec.go).
		plugincompat.FeatureExecRaw,
		// host_fs_stat and listdir entries carry uid/gid on unix
		// (internal/agent/plugin/host_fs_owner_unix.go).
		plugincompat.FeatureFSStatOwner,
		// The agent sends its resource usage on
		// STREAM_TYPE_HOST_METRICS (internal/agent/usage).
		plugincompat.FeatureHostMetrics,
		// A typed stream is not bounded by the plugin's memory
		// (streamCtx.freeLastResult).
		plugincompat.FeatureStreamResultsFreed,
		// host_fs_write_range honours a FILE_WRITE's append
		// (streamCtx.appendMode).
		plugincompat.FeatureFileWriteAppend,
		// host_fs_read_range sends a range to the stream on request
		// (host_fs_send.go).
		plugincompat.FeatureFSReadToStream,
		// closeWithPeer.
		plugincompat.FeatureFileReadStops,
		// STREAM_TYPE_FILE_UPLOAD (internal/agent/plugin/upload.go).
		plugincompat.FeatureFileUploadParts,
		// FileUploadOpen.exact, owner and set_mode.
		plugincompat.FeatureFileUploadExact,
		// STREAM_TYPE_DISK_SPACE (internal/agent/diskspace).
		plugincompat.FeatureDiskSpace,
		// STREAM_TYPE_AGENT_END (internal/agent/ending).
		plugincompat.FeatureAgentEnd,
		// bridge.securityPluginID.
		plugincompat.FeatureWindowsSecurity,
		// ConnectCheckRequest (internal/forward).
		plugincompat.FeatureConnectCheck,
		// STREAM_TYPE_SSH (internal/agent/sshserve).
		plugincompat.FeatureSSH,
		// STREAM_TYPE_DROP_PLACE (internal/agent/drop).
		plugincompat.FeatureDropPlace,
		// PluginConfigureRequest (settings.go).
		plugincompat.FeaturePluginSettings,
	}
	if !noForwarding.Load() {
		features = append(features, plugincompat.FeatureTCPConnect)
	}
	if !noDirect.Load() {
		// STREAM_TYPE_DIRECT (internal/agent/direct.go).
		features = append(features, plugincompat.FeatureDirect)
	}
	if runas.Supported {
		// STREAM_TYPE_AS_USER (internal/agent/runas).
		features = append(features, plugincompat.FeatureRunAsUser)
	}
	if runtime.GOOS == "linux" {
		// NeighboursRequest (internal/agent/neighbours).
		features = append(features, plugincompat.FeatureNeighbours)
		// host_command (internal/agent/plugin/host_command.go).
		features = append(features, plugincompat.FeatureFixedCommands)
	}
	if lookonly.Active() {
		// The host is look only (docs/design/look-only.md): said at each
		// connection so the server shows it and leaves the host out of what it
		// would refuse. The agent refuses regardless of what the server knows.
		features = append(features, plugincompat.FeatureLookOnly)
	}
	return features
}

// Advertisement is what this agent reports to the server on enroll and
// on every SysInfo refresh.
func Advertisement() plugincompat.Advertisement {
	return plugincompat.Advertisement{
		HostFunctions: HostFunctionNames(),
		Features:      SupportedFeatures(),
	}
}

// AdvertisementProto is Advertisement in its wire form.
func AdvertisementProto() *v2pb.AgentSupport {
	a := Advertisement()
	return &v2pb.AgentSupport{HostFunctions: a.HostFunctions, Features: a.Features}
}

// CodeNeedsAgentUpgrade is the install error code for a plugin whose
// manifest requires a feature this agent lacks. The server uses the
// same code for its own compatibility gate.
const CodeNeedsAgentUpgrade = "needs_agent_upgrade"

// checkRequiredFeatures refuses a manifest that needs a feature this agent
// does not have. The server checks the same before an install; this is for
// installs that come another way.
func checkRequiredFeatures(m *pluginbundle.Manifest) error {
	features := plugincompat.NormalizeFeatures(m.RequiresFeatures)
	support := plugincompat.Resolve(&plugincompat.Advertisement{Features: SupportedFeatures()})
	v := plugincompat.Check(plugincompat.Requirements{Features: features}, support)
	if v.OK() {
		return nil
	}
	return errors.New(m.ID + "@" + m.Version + ": " + v.Reason())
}
