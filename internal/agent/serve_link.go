package agent

import (
	"context"
	"fmt"
	"io"
	"sync"
	"sync/atomic"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/log"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// AgentHandlerDeps bundles the agent's per-stream handler entry
// points. The wire-level dispatch table is intentionally tiny now:
//
//   - RPC          — STREAM_TYPE_RPC, the unary-RPC carrier
//   - Upgrade      — STREAM_TYPE_AGENT_UPGRADE, agent self-update
//   - PluginMgmt   — STREAM_TYPE_PLUGIN_MGMT, install/uninstall/list
//   - TCPConnect   — STREAM_TYPE_TCP_CONNECT, port forwarding
//   - DiskSpace    — STREAM_TYPE_DISK_SPACE, what uses the space
//   - PluginStream — pre-dispatch hook owned by the plugin runtime
//
// Every other stream type (file_read, file_write, file_scan,
// file_archive, process_open) is owned by a system wasm plugin: the
// plugin's manifest claims the stream type, the runtime registers
// the claim with the registry, and PluginStream dispatches the wire
// frames straight into the wasm sandbox. The previous Go-resident
// handlers (HandleFileReadStream et al.) are gone — their
// byte-for-byte wire equivalents now live inside
// examples/plugins/system/sys-{file,process}-* and are delivered to
// the agent via the system-plugin bundle.
type AgentHandlerDeps struct {
	RPC        AgentRPCHandlers
	Upgrade    UpgradeHandler
	PluginMgmt PluginMgmtHandler
	DiskSpace  DiskSpaceHandler

	// TCPConnect serves STREAM_TYPE_TCP_CONNECT, port forwarding (#491):
	// (*forward.Connector).Serve. Its ctx also ends with the link. Nil
	// (--no-forwarding) rejects the stream type.
	TCPConnect func(ctx context.Context, stream io.ReadWriteCloser, metadata []byte) error

	// PluginStream is the dispatch hook the plugin runtime injects.
	// Called before the per-type switch below; when it returns
	// handled=true the switch is skipped. Used by system plugins
	// that have claimed ownership of a stream type via their
	// manifest's `streams:` arm.
	//
	// When nil (the plugin runtime didn't initialise — e.g. unit
	// tests that don't need the wasm path), the type switch handles
	// only the four built-ins above and rejects everything else.
	PluginStream PluginStreamDispatcher

	// OnDrain hears the server's drain notice (STREAM_TYPE_LINK_DRAIN,
	// #438): the link is about to close and the agent should reconnect
	// after a random delay below within. Nil rejects the stream type.
	OnDrain func(within time.Duration, reason string)

	// OnRelayHosts hears STREAM_TYPE_RELAY_HOSTS (#595). Nil rejects it.
	OnRelayHosts func(*v2pb.RelayHosts)

	// Open, when set, counts the streams of the server that are open:
	// terminals, transfers, tunnels, requests.
	Open *atomic.Int64
}

// PluginStreamDispatcher is the signature for the
// AgentHandlerDeps.PluginStream hook. Implementations live in
// internal/agent/plugin (Registry.DispatchStream); declared here so
// the agent package doesn't need to import the plugin package.
//
// Contract:
//   - (true, nil)   plugin owned + ran the stream successfully
//   - (true, err)   plugin owned the stream but the provider errored
//   - (false, nil)  no plugin claimed this type → fall through to the
//     built-in switch in dispatchAgentStream (RPC /
//     upgrade / plugin-mgmt) or end with a reject
type PluginStreamDispatcher func(ctx context.Context, t v2pb.StreamType, stream io.ReadWriteCloser, metadata []byte) (handled bool, err error)

// UpgradeHandler processes one STREAM_TYPE_AGENT_UPGRADE stream.
// Terminal: when the install phase succeeds the handler emits a final
// PHASE_EXITING progress frame and then replaces the process by the
// new binary; the handler therefore never returns from a successful upgrade. Errors
// are reported on-stream as PHASE_FAILED frames and surface here as
// non-nil returns for the dispatch loop to log.
//
// Production impl: (*UpgradeRunner).Handle in upgrade_stream.go.
type UpgradeHandler func(ctx context.Context, stream io.ReadWriteCloser, req *v2pb.AgentUpgradeRequest) error

// PluginMgmtHandler processes one STREAM_TYPE_PLUGIN_MGMT stream:
// install / uninstall / list / enable / get_logs. The dispatcher inside
// the handler picks the variant from req.op. Production impl:
// (*plugin.Registry).HandleMgmt in internal/agent/plugin/mgmt_stream.go.
type PluginMgmtHandler func(ctx context.Context, stream io.ReadWriteCloser, req *v2pb.PluginMgmtRequest) error

// DiskSpaceHandler processes one STREAM_TYPE_DISK_SPACE stream. Production
// impl: (*diskspace.Searcher).Handle in internal/agent/diskspace.
type DiskSpaceHandler func(ctx context.Context, stream io.ReadWriteCloser, req *v2pb.DiskSpaceRequest) error

// ServeLink is the agent-side accept loop. For each incoming yamux
// stream it reads the StreamHeader (already done by sess.Accept),
// routes by Type, and invokes the appropriate per-type handler on
// its own goroutine so a slow handler can't starve the loop.
//
// Returns nil on clean session close; non-nil on a session-level
// error that should terminate the agent (or at least trigger a
// reconnect).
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

	// Join in-flight per-stream handlers before returning so the
	// reconnect loop in cmd/platypus-agent doesn't race a fresh
	// Bootstrap/Serve cycle against goroutines from the previous
	// session that are still in synchronous cleanup (fsync on a
	// file write, kill+wait on a process). Without this, repeated
	// reconnects on a flapping link compound goroutines over time.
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
			// Anything else (server hangup → io.EOF, yamux session
			// teardown, network blip) is an unintended drop. Return a
			// non-nil error so the BackoffRetry loop in main.go
			// reconnects with exponential backoff + jitter rather
			// than treating it as success and exiting the process.
			return fmt.Errorf("agent: ServeLink accept: %w", err)
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			if deps.Open != nil {
				deps.Open.Add(1)
				defer deps.Open.Add(-1)
			}
			dispatchStream(ctx, hdr, stream, deps)
		}()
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

// dispatchStream handles the server's drain notice and forwarded
// connections, and passes every other stream to dispatchAgentStream.
func dispatchStream(ctx context.Context, hdr *v2pb.StreamHeader, stream io.ReadWriteCloser, deps AgentHandlerDeps) {
	if hdr.GetType() == v2pb.StreamType_STREAM_TYPE_LINK_DRAIN && deps.OnDrain != nil {
		within, reason, err := ReadLinkDrain(hdr, stream)
		if err != nil {
			log.Warn("agent: malformed drain notice: %v", err)
			return
		}
		deps.OnDrain(within, reason)
		return
	}
	if hdr.GetType() == v2pb.StreamType_STREAM_TYPE_RELAY_HOSTS && deps.OnRelayHosts != nil {
		defer func() { _ = stream.Close() }()
		var hosts v2pb.RelayHosts
		if err := link.ReadFrame(stream, &hosts); err != nil {
			log.Warn("agent: malformed relay hosts: %v", err)
			return
		}
		deps.OnRelayHosts(&hosts)
		return
	}
	if hdr.GetType() == v2pb.StreamType_STREAM_TYPE_TCP_CONNECT && deps.TCPConnect != nil {
		// Never a plugin's, and one line each would flood the log.
		if err := deps.TCPConnect(ctx, stream, hdr.GetMetadata()); err != nil {
			log.Debug("agent: forwarded connection %s: %v", hdr.GetCorrelationId(), err)
		}
		return
	}
	dispatchAgentStream(ctx, hdr, stream, deps)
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

	switch hdr.Type {
	case v2pb.StreamType_STREAM_TYPE_RPC:
		if err := ServeRPCStream(ctx, stream, deps.RPC); err != nil {
			log.Warn("agent: RPC stream for %s: %v", hdr.CorrelationId, err)
		}
	case v2pb.StreamType_STREAM_TYPE_AGENT_UPGRADE:
		serveRequest(ctx, hdr, stream, "upgrade", deps.Upgrade)
	case v2pb.StreamType_STREAM_TYPE_PLUGIN_MGMT:
		serveRequest(ctx, hdr, stream, "plugin-mgmt", deps.PluginMgmt)
	case v2pb.StreamType_STREAM_TYPE_DISK_SPACE:
		serveRequest(ctx, hdr, stream, "disk-space", deps.DiskSpace)
	default:
		rejectStream(stream, "unsupported_type", fmt.Sprintf("no handler for %s", hdr.Type))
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
