package plugin

import (
	"context"
	"fmt"
	"io"

	"google.golang.org/protobuf/proto"

	"github.com/WangYihang/Platypus/internal/agent"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/log"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// DispatchLegacyWasmStream is the dispatch path for typed stream
// types (FILE_READ, FILE_WRITE, PROCESS_OPEN, …) — server opens the
// stream with a typed metadata payload (FileReadRequest etc) and
// expects to read length-prefixed typed-response frames back. The
// "Legacy" in the name is historical: post-E6 the plugin reads &
// writes via the unified host_stream_*, the same host fns the
// PLUGIN_STREAM path uses; the dispatcher just runs in raw-wire
// mode (streamCtx.wire != nil) so host_stream_* skips its envelope
// wrapping and operates directly on the wire.
//
// Differences from DispatchPluginStream (the PLUGIN_STREAM path):
//   - No PluginStreamFrame wrapping. The wire IS a sequence of
//     length-prefixed proto frames matching the existing wire
//     contract — server-side readers don't change.
//   - No inbound pump. The request is in `metadata` (the typed
//     proto bytes the server put in the stream header) and is
//     passed directly to the wasm method as input. host_stream_read
//     in raw-wire mode reads any subsequent inbound frames the
//     server emits (the FILE_WRITE chunks, in particular).
//   - No outbound pump. Wasm calls host_stream_write which, in
//     raw-wire mode, emits length-prefixed frames straight to the
//     wire; the streamCtx's `wire` field is the destination.
//
// Holds one pooled instance for the wasm call's duration; other calls
// and streams on the same plugin use the pool's other instances.
func (r *Registry) DispatchLegacyWasmStream(
	ctx context.Context,
	t v2pb.StreamType,
	stream io.ReadWriteCloser,
	pluginID, method string,
	metadata []byte,
) error {
	defer func() { _ = stream.Close() }()
	// The host functions wait on the stream itself, not on ctx.
	defer context.AfterFunc(ctx, func() { link.EndStream(stream) })()
	if t == v2pb.StreamType_STREAM_TYPE_FILE_READ || t == v2pb.StreamType_STREAM_TYPE_FILE_ARCHIVE {
		go closeWithPeer(stream)
	}

	r.mu.RLock()
	l, ok := r.plugins[pluginID]
	r.mu.RUnlock()
	if !ok {
		return fmt.Errorf("plugin: legacy-wasm dispatch: plugin %q not installed", pluginID)
	}
	if !l.entry.Enabled {
		return fmt.Errorf("plugin: legacy-wasm dispatch: plugin %q disabled", pluginID)
	}

	// Each stream takes its own instance from the plugin's pool for
	// its whole duration (extism instances are not goroutine-safe).
	// The active stream slot is a wire-backed streamCtx (no
	// channels): host_stream_read / host_stream_write consult the
	// instance's activeStream() and operate on s.wire directly.
	s := &streamCtx{wire: stream, appendMode: isAppend(t, metadata)}
	callErr := l.pool.doStream(ctx, func(inst *instance) error {
		inst.pctx.setCorrelationID(agent.CorrelationIDFromContext(ctx))
		inst.pctx.setActiveStream(s)
		defer inst.pctx.clearActiveStream()
		_, err := inst.callStream(ctx, method, metadata)
		return err
	})
	if callErr != nil {
		log.L.Warn("plugin.legacy_wasm.invoke_failed",
			"plugin_id", pluginID,
			"method", method,
			"error", callErr.Error(),
		)
		return callErr
	}
	return nil
}

// isAppend reports whether a stream writes to the end of a file.
func isAppend(t v2pb.StreamType, metadata []byte) bool {
	if t != v2pb.StreamType_STREAM_TYPE_FILE_WRITE {
		return false
	}
	var req v2pb.FileWriteRequest
	return proto.Unmarshal(metadata, &req) == nil && req.GetAppend()
}

// closeWithPeer closes a stream the server sends nothing more on once the
// server closes its side. That alone does not end the plugin's write: it
// would wait for the server to read on, and hold its instance, until yamux
// gives up after minutes.
func closeWithPeer(stream io.ReadWriteCloser) {
	_, _ = io.Copy(io.Discard, stream)
	_ = stream.Close()
}
