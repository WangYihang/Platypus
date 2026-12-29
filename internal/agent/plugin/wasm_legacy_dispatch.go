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

// DispatchLegacyWasmStream serves a typed stream (FILE_READ, PROCESS_OPEN, …).
// Unlike in DispatchPluginStream there is no PluginStreamFrame and no pump:
// metadata, the typed request, is the input of the method, and host_stream_*
// read and write frames with a length on the wire (streamCtx.wire), as the
// server expects them.
//
// It holds one instance of the pool until the method returns.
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
	s := &streamCtx{wire: stream, appendMode: isAppend(t, metadata), fileRead: t == v2pb.StreamType_STREAM_TYPE_FILE_READ}
	callErr := l.pool.doStream(ctx, func(inst *instance) error {
		inst.pctx.setCorrelationID(agent.CorrelationIDFromContext(ctx))
		inst.pctx.setMethod(method)
		inst.pctx.setActiveStream(s)
		defer inst.pctx.clearActiveStream()
		_, err := inst.callStream(ctx, method, metadata)
		return err
	})
	if r.replaced(l, callErr) {
		return r.DispatchLegacyWasmStream(ctx, t, stream, pluginID, method, metadata)
	}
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
