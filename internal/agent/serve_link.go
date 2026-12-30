package agent

import (
	"context"
	"fmt"
	"io"
	"sync"
	"sync/atomic"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/WangYihang/Platypus/internal/agent/lookonly"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/log"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// AgentHandlerDeps has the handlers of the streams that the agent serves
// itself. Every other type (file_read, process_open, …) belongs to a system
// plugin that claims it in its manifest, and goes to PluginStream.
type AgentHandlerDeps struct {
	RPC        AgentRPCHandlers
	Upgrade    UpgradeHandler
	PluginMgmt PluginMgmtHandler
	DiskSpace  DiskSpaceHandler
	DropPlace  DropPlaceHandler
	End        EndHandler

	// TCPConnect serves STREAM_TYPE_TCP_CONNECT, port forwarding:
	// (*forward.Connector).Serve. Its ctx also ends with the link. Nil
	// (--no-forwarding) rejects the stream type.
	TCPConnect func(ctx context.Context, stream io.ReadWriteCloser, metadata []byte) error

	// SSH serves STREAM_TYPE_SSH, see sshserve.Host. Its ctx also ends with
	// the link. An error is why it did not begin.
	SSH func(ctx context.Context, stream io.ReadWriteCloser) error
	// Terminals reports whether the host has terminals. Without them it has no
	// SSH either: who took the plugin away wants no shell here.
	Terminals func() bool
	// Direct is the server (host:port) as the agent dials it. Empty
	// (--no-direct) rejects STREAM_TYPE_DIRECT.
	Direct string

	// PluginStream is asked first; if it handled the stream, the switch below
	// is skipped. Without it (nil) the types of the plugins are rejected.
	PluginStream PluginStreamDispatcher

	// OnDrain hears the server's drain notice (STREAM_TYPE_LINK_DRAIN,
	// #438): the link is about to close and the agent should reconnect
	// after a random delay below within. Nil rejects the stream type.
	OnDrain func(within time.Duration, reason string)

	// OnRelayHosts hears STREAM_TYPE_RELAY_HOSTS (#595). Nil rejects it.
	OnRelayHosts func(*v2pb.RelayHosts)

	// OnServerAddresses hears STREAM_TYPE_SERVER_ADDRESSES. Nil rejects it.
	OnServerAddresses func([]string)

	// Open, when set, counts the streams of the server that are open:
	// terminals, transfers, tunnels, requests.
	Open *atomic.Int64
}

// PluginStreamDispatcher is Registry.DispatchStream of internal/agent/plugin,
// which this package must not import. It returns false when no plugin claims
// the type; with true, the error is that of the plugin.
type PluginStreamDispatcher func(ctx context.Context, t v2pb.StreamType, stream io.ReadWriteCloser, metadata []byte) (handled bool, err error)

// UpgradeHandler serves STREAM_TYPE_AGENT_UPGRADE, see
// (*UpgradeRunner).Handle. After PHASE_EXITING it replaces the process, so it
// does not return from an upgrade that worked. An error is sent as
// PHASE_FAILED and returned for the log.
type UpgradeHandler func(ctx context.Context, stream io.ReadWriteCloser, req *v2pb.AgentUpgradeRequest) error

// PluginMgmtHandler processes one STREAM_TYPE_PLUGIN_MGMT stream:
// install / uninstall / list / enable / get_logs. The dispatcher inside
// the handler picks the variant from req.op. Production impl:
// (*plugin.Registry).HandleMgmt in internal/agent/plugin/mgmt_stream.go.
type PluginMgmtHandler func(ctx context.Context, stream io.ReadWriteCloser, req *v2pb.PluginMgmtRequest) error

// DiskSpaceHandler processes one STREAM_TYPE_DISK_SPACE stream. Production
// impl: (*diskspace.Searcher).Handle in internal/agent/diskspace.
type DiskSpaceHandler func(ctx context.Context, stream io.ReadWriteCloser, req *v2pb.DiskSpaceRequest) error

// DropPlaceHandler processes one STREAM_TYPE_DROP_PLACE stream, see
// (drop.Finder).Handle.
type DropPlaceHandler func(ctx context.Context, stream io.ReadWriteCloser, req *v2pb.DropPlaceRequest) error

// EndHandler processes STREAM_TYPE_AGENT_END, see (*ending.Ender).Handle.
type EndHandler func(ctx context.Context, stream io.ReadWriteCloser, req *v2pb.AgentEndRequest) error

// ServeLink accepts the streams of the link and gives each to the handler of
// its type, in a goroutine of its own. It returns nil when the session was
// closed, and an error after which the agent should connect again.
func ServeLink(ctx context.Context, sess *link.Session, deps AgentHandlerDeps) error {
	// Close the session when ctx cancels so the blocked Accept
	// returns; normal peer-initiated close unwinds through
	// io.EOF below.
	done := make(chan struct{})
	defer close(done)
	go func() {
		select {
		case <-ctx.Done():
			_ = sess.Close()
		case <-done:
		}
	}()

	// Wait for the handlers in flight, which may still sync a file or kill a
	// process. Otherwise they would pile up with each reconnect.
	var wg sync.WaitGroup
	defer wg.Wait()

	// A connection attempt to a target must not hold up the next link.
	linkCtx, linkEnded := context.WithCancel(ctx)
	defer linkEnded()
	deps.TCPConnect = untilDone(linkCtx, deps.TCPConnect)
	// Nor may a plugin's stream, which has no time limit.
	if serve := deps.PluginStream; serve != nil {
		deps.PluginStream = func(ctx context.Context, t v2pb.StreamType, stream io.ReadWriteCloser, metadata []byte) (bool, error) {
			ctx, cancel := withLink(ctx, linkCtx)
			defer cancel()
			return serve(ctx, t, stream, metadata)
		}
	}
	if serve := deps.SSH; serve != nil {
		deps.SSH = func(ctx context.Context, stream io.ReadWriteCloser) error {
			ctx, cancel := withLink(ctx, linkCtx)
			defer cancel()
			return serve(ctx, stream)
		}
	}

	for {
		hdr, stream, err := sess.Accept()
		if err != nil {
			// Operator-initiated shutdown (Ctrl+C / SIGTERM) is the
			// only "we meant for this to happen" path — exit cleanly
			// so the CLI returns 0 and any process supervisor doesn't
			// flap-restart us.
			if ctx.Err() != nil {
				return nil
			}
			// Anything else is a lost link. With an error main.go connects
			// again; nil would end the process.
			return fmt.Errorf("agent: ServeLink accept: %w", err)
		}
		wg.Go(func() {
			if deps.Open != nil {
				deps.Open.Add(1)
				defer deps.Open.Add(-1)
			}
			dispatchStream(ctx, hdr, stream, deps)
		})
	}
}

// untilDone returns serve with a ctx that also ends with link.
func untilDone(link context.Context, serve func(context.Context, io.ReadWriteCloser, []byte) error) func(context.Context, io.ReadWriteCloser, []byte) error {
	if serve == nil {
		return nil
	}
	return func(ctx context.Context, stream io.ReadWriteCloser, metadata []byte) error {
		ctx, cancel := withLink(ctx, link)
		defer cancel()
		return serve(ctx, stream, metadata)
	}
}

// withLink returns ctx, ended with link too.
func withLink(ctx, link context.Context) (context.Context, func()) {
	ctx, cancel := context.WithCancel(ctx)
	stop := context.AfterFunc(link, cancel)
	return ctx, func() { stop(); cancel() }
}

// dispatchStream handles the server's notices, forwarded connections, direct ones
// and the end of the agent, and passes every other stream to dispatchAgentStream.
func dispatchStream(ctx context.Context, hdr *v2pb.StreamHeader, stream io.ReadWriteCloser, deps AgentHandlerDeps) {
	// On a look-only host every stream the server opens is checked against the
	// list before anything else (docs/design/look-only.md). A refused type
	// gets the host_look_only reject here, including the notice types the
	// server only tells (e.g. RELAY_HOSTS) and before any handler sees it.
	// Allowed and Inspect types fall through; Inspect (RPC, PLUGIN_MGMT) is
	// looked at deeper, by its method or operation.
	if lookonly.Active() && lookonly.StreamVerdict(hdr.GetType()) == lookonly.Refuse {
		rejectStream(stream, lookonly.RefuseCode, lookonly.RefuseMessage())
		return
	}
	if takeNotice(hdr, stream, deps) {
		return
	}
	if hdr.GetType() == v2pb.StreamType_STREAM_TYPE_TCP_CONNECT && deps.TCPConnect != nil {
		// Never a plugin's, and one line each would flood the log.
		if err := deps.TCPConnect(ctx, stream, hdr.GetMetadata()); err != nil {
			log.Debug("agent: forwarded connection %s: %v", hdr.GetCorrelationId(), err)
		}
		return
	}
	if hdr.GetType() == v2pb.StreamType_STREAM_TYPE_AGENT_END {
		// Before the plugins: none may claim it.
		serveRequest(ctx, hdr, stream, "end", deps.End)
		return
	}
	if hdr.GetType() == v2pb.StreamType_STREAM_TYPE_AS_USER {
		// Before the plugins too: one that claims it would run as the agent.
		serveAsUser(ctx, hdr, stream, deps)
		return
	}
	if hdr.GetType() == v2pb.StreamType_STREAM_TYPE_DIRECT && deps.Direct != "" {
		serveRequest(ctx, hdr, stream, "direct", directHandler(hdr, deps))
		return
	}
	dispatchAgentStream(ctx, hdr, stream, deps)
}

// takeNotice reads what the server only tells, and reports whether stream was that.
func takeNotice(hdr *v2pb.StreamHeader, stream io.ReadWriteCloser, deps AgentHandlerDeps) bool {
	switch t := hdr.GetType(); {
	case t == v2pb.StreamType_STREAM_TYPE_LINK_DRAIN && deps.OnDrain != nil:
		within, reason, err := ReadLinkDrain(hdr, stream)
		if err != nil {
			log.Warn("agent: malformed drain notice: %v", err)
			return true
		}
		deps.OnDrain(within, reason)
	case t == v2pb.StreamType_STREAM_TYPE_RELAY_HOSTS && deps.OnRelayHosts != nil:
		readNotice(stream, &v2pb.RelayHosts{}, deps.OnRelayHosts)
	case t == v2pb.StreamType_STREAM_TYPE_SERVER_ADDRESSES && deps.OnServerAddresses != nil:
		readNotice(stream, &v2pb.ServerAddresses{}, func(m *v2pb.ServerAddresses) { deps.OnServerAddresses(m.GetAddresses()) })
	default:
		return false
	}
	return true
}

// readNotice gives take the message m, the only one of stream.
func readNotice[M proto.Message](stream io.ReadCloser, m M, take func(M)) {
	defer func() { _ = stream.Close() }()
	if err := link.ReadFrame(stream, m); err != nil {
		log.Warn("agent: malformed %s: %v", m.ProtoReflect().Descriptor().Name(), err)
		return
	}
	take(m)
}

// dispatchAgentStream picks the handler for hdr.Type. Unknown
// types get a StreamReject frame before we close — lets the peer
// distinguish "agent version doesn't support this" from an
// outright crash.
func dispatchAgentStream(ctx context.Context, hdr *v2pb.StreamHeader, stream io.ReadWriteCloser, deps AgentHandlerDeps) {
	log.L.Debug("link.stream_open",
		"stream_type", hdr.GetType().String(),
		"correlation_id", hdr.GetCorrelationId(),
		"link_session_id", hdr.GetLinkSessionId(),
	)
	// Seed both ids into ctx so per-RPC log lines and any sub-spans
	// they emit (process_list.*, file_*, etc.) carry the same values
	// the server stamped on the wire.
	ctx = ContextWithStreamIDs(ctx, hdr.GetCorrelationId(), hdr.GetLinkSessionId())
	// Join the server's trace when it sent one (tracing on at both
	// ends); otherwise ctx is unchanged.
	ctx = link.ContextWithTraceContext(ctx, hdr)
	ctx, endStreamSpan := startStreamSpan(ctx, hdr)
	defer endStreamSpan()

	// Plugin claim consultation: a system plugin may have declared
	// ownership of this stream type via its manifest's `streams:`
	// arm. When it has + the host-side provider is available, the
	// plugin handles the stream and we skip the legacy switch.
	// (false, nil) means no plugin owned this type — fall through.
	if deps.PluginStream != nil {
		handled, err := deps.PluginStream(ctx, hdr.Type, stream, hdr.Metadata)
		if handled {
			if err != nil {
				log.Warn("agent: plugin-claimed stream %s for %s: %v",
					hdr.Type.String(), hdr.CorrelationId, err)
			}
			return
		}
	}

	serveStreamByType(ctx, hdr, stream, deps)
}

// serveStreamByType routes a stream the plugin claim did not handle to its
// legacy built-in handler, by stream type.
func serveStreamByType(ctx context.Context, hdr *v2pb.StreamHeader, stream io.ReadWriteCloser, deps AgentHandlerDeps) {
	switch hdr.Type {
	case v2pb.StreamType_STREAM_TYPE_RPC:
		if err := ServeRPCStream(ctx, stream, deps.RPC); err != nil {
			log.Warn("agent: RPC stream for %s: %v", hdr.CorrelationId, err)
		}
	case v2pb.StreamType_STREAM_TYPE_AGENT_UPGRADE:
		serveRequest(ctx, hdr, stream, "upgrade", deps.Upgrade)
	case v2pb.StreamType_STREAM_TYPE_PLUGIN_MGMT:
		if lookonly.Active() && !lookOnlyAllowsMgmt(hdr, stream) {
			return
		}
		serveRequest(ctx, hdr, stream, "plugin-mgmt", deps.PluginMgmt)
	case v2pb.StreamType_STREAM_TYPE_DISK_SPACE:
		serveRequest(ctx, hdr, stream, "disk-space", deps.DiskSpace)
	case v2pb.StreamType_STREAM_TYPE_SSH:
		serveSSH(ctx, stream, deps)
	case v2pb.StreamType_STREAM_TYPE_DROP_PLACE:
		serveRequest(ctx, hdr, stream, "drop-place", deps.DropPlace)
	case v2pb.StreamType_STREAM_TYPE_PROCESS_OPEN:
		rejectWithoutPlugin(stream, "com.platypus.sys-process")
	case v2pb.StreamType_STREAM_TYPE_FILE_READ, v2pb.StreamType_STREAM_TYPE_FILE_SCAN, v2pb.StreamType_STREAM_TYPE_FILE_ARCHIVE:
		rejectWithoutPlugin(stream, "com.platypus.sys-files-read")
	case v2pb.StreamType_STREAM_TYPE_FILE_WRITE:
		rejectWithoutPlugin(stream, "com.platypus.sys-files-write")
	default:
		rejectStream(stream, "unsupported_type", fmt.Sprintf("no handler for %s", hdr.Type))
	}
}

func serveSSH(ctx context.Context, stream io.ReadWriteCloser, deps AgentHandlerDeps) {
	switch {
	case deps.SSH == nil:
		rejectStream(stream, "unsupported_type", "ssh handler not registered")
		return
	case deps.Terminals != nil && !deps.Terminals():
		rejectWithoutPlugin(stream, "com.platypus.sys-process")
		return
	}
	if err := deps.SSH(ctx, stream); err != nil {
		log.Warn("agent: %v", err)
		rejectStream(stream, "ssh_failed", err.Error())
	}
}

// serveRequest gives handle the stream and the request in its header.
func serveRequest[T any, M interface {
	*T
	proto.Message
}](ctx context.Context, hdr *v2pb.StreamHeader, stream io.ReadWriteCloser, what string, handle func(context.Context, io.ReadWriteCloser, M) error) {
	if handle == nil {
		rejectStream(stream, "unsupported_type", what+" handler not registered")
		return
	}
	req := M(new(T))
	if err := proto.Unmarshal(hdr.Metadata, req); err != nil {
		rejectStream(stream, "malformed_metadata", fmt.Sprintf("parse %s: %v", req.ProtoReflect().Descriptor().Name(), err))
		return
	}
	if err := handle(ctx, stream, req); err != nil {
		log.Warn("agent: %s stream for %s: %v", what, hdr.CorrelationId, err)
	}
}

// lookOnlyAllowsMgmt decides a plugin-management request on a look-only host.
// list and get_logs are allowed; uninstall, enable and configure are refused;
// install is allowed only for a plugin on the list, so a taken-over server
// cannot install one that runs commands. It reports whether to serve the
// request, and writes the reject frame itself when not.
func lookOnlyAllowsMgmt(hdr *v2pb.StreamHeader, stream io.ReadWriteCloser) bool {
	req := &v2pb.PluginMgmtRequest{}
	if err := proto.Unmarshal(hdr.GetMetadata(), req); err != nil {
		rejectStream(stream, "malformed_metadata", fmt.Sprintf("parse PluginMgmtRequest: %v", err))
		return false
	}
	op, target := mgmtOp(req)
	switch lookonly.MgmtVerdict(op) {
	case lookonly.Allow:
		return true
	case lookonly.Inspect: // install: only the plugins of the list
		if lookonly.PluginAllowed(target) {
			return true
		}
		rejectStream(stream, lookonly.RefuseCode, lookonly.RefuseMessage())
		return false
	default: // Refuse
		rejectStream(stream, lookonly.RefuseCode, lookonly.RefuseMessage())
		return false
	}
}

// mgmtOp names the operation of a plugin-management request and, for an
// install, the plugin it targets.
func mgmtOp(req *v2pb.PluginMgmtRequest) (op, target string) {
	switch {
	case req.GetInstall() != nil:
		return "install", req.GetInstall().GetPluginId()
	case req.GetUninstall() != nil:
		return "uninstall", ""
	case req.GetList() != nil:
		return "list", ""
	case req.GetEnable() != nil:
		return "enable", ""
	case req.GetGetLogs() != nil:
		return "get_logs", ""
	case req.GetConfigure() != nil:
		return "configure", ""
	default:
		return "", ""
	}
}

// rejectWithoutPlugin refuses a stream that only the plugin id serves. The
// message is that of a call of a plugin that is not there.
func rejectWithoutPlugin(stream io.ReadWriteCloser, id string) {
	const code = "plugin_not_installed"
	rejectStream(stream, code, code+": "+id)
}

// rejectStream writes a StreamReject frame and closes. Best-effort:
// errors writing the frame are logged but not propagated; the peer
// will observe an abrupt close either way.
func rejectStream(stream io.ReadWriteCloser, code, message string) {
	defer func() { _ = stream.Close() }()
	rej := &v2pb.StreamReject{Code: code, Message: message}
	if err := link.WriteFrame(stream, rej); err != nil {
		log.Debug("agent: reject frame write: %v", err)
	}
}
