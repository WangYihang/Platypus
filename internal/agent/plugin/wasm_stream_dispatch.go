package plugin

import (
	"context"
	"fmt"
	"io"

	"google.golang.org/protobuf/proto"

	"github.com/WangYihang/Platypus/internal/agent"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/pluginbundle"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// DispatchPluginStream is the agent dispatcher's entry point for
// STREAM_TYPE_PLUGIN_STREAM. The wire metadata is a marshalled
// PluginStreamRequest identifying which plugin + which named
// streams[] entry to invoke; the inner request bytes (e.g.
// FileReadRequest) ride along in PluginStreamRequest.payload.
//
// The function:
//  1. Parses the metadata + looks up the plugin in the registry.
//  2. Verifies the plugin is enabled + declares the requested
//     stream name + the manifest's host_handler is the wasm:
//     marker. The legacy claim path (host_handler="agent.X") is
//     explicitly NOT accepted — it has its own dispatcher.
//  3. Allocates per-stream channels via runActiveStream + spawns
//     pumpInboundFrames + pumpOutboundFrames around the wasm
//     method invocation.
//  4. After the wasm method returns, joins the pumps + writes the
//     terminal frame so the wire peer sees a clean close.
//
// Error returns are surfaced to the caller AND emitted as KIND_ERROR
// frames on the wire so the operator's UI sees a structured failure
// rather than an unexplained connection drop.
func (r *Registry) DispatchPluginStream(ctx context.Context, stream io.ReadWriteCloser, metadata []byte) error {
	defer func() { _ = stream.Close() }()

	var req v2pb.PluginStreamRequest
	if err := proto.Unmarshal(metadata, &req); err != nil {
		return wireError(stream, "parse_metadata", err.Error())
	}

	r.mu.RLock()
	l, ok := r.plugins[req.GetPluginId()]
	r.mu.RUnlock()
	if !ok {
		return wireError(stream, "plugin_not_installed", req.GetPluginId())
	}
	if !l.entry.Enabled {
		return wireError(stream, "plugin_disabled", req.GetPluginId())
	}

	var manifestEntry *pluginbundle.ManifestStream
	for i := range l.manifest.Streams {
		if l.manifest.Streams[i].Name == req.GetStreamName() {
			manifestEntry = &l.manifest.Streams[i]
			break
		}
	}
	if manifestEntry == nil {
		return wireError(stream, "stream_not_declared",
			fmt.Sprintf("plugin %s has no streams[].name=%q",
				req.GetPluginId(), req.GetStreamName()))
	}
	method, isWasm := parseWasmHandler(manifestEntry.HostHandler)
	if !isWasm {
		return wireError(stream, "non_wasm_handler",
			fmt.Sprintf("plugin %s stream %q host_handler=%q is not a wasm: marker; this dispatcher is wasm-only",
				req.GetPluginId(), req.GetStreamName(), manifestEntry.HostHandler))
	}

	// Take one pooled instance for the stream's whole duration
	// (extism instances are not goroutine-safe); other calls and
	// streams on this plugin use the pool's other instances.
	inst, err := l.pool.acquire(ctx)
	if err != nil {
		return wireError(stream, "instantiate", err.Error())
	}
	res := runStreamOnInstance(ctx, stream, inst, method, req.GetPayload())
	l.pool.release(inst, res.err != nil)

	if res.err != nil {
		log.L.Warn("plugin.stream.invoke_failed",
			"plugin_id", req.GetPluginId(),
			"stream_name", req.GetStreamName(),
			"method", method,
			"error", res.err.Error(),
		)
		return res.err
	}
	return nil
}

// runStreamOnInstance runs the wasm stream method on inst with the
// inbound / outbound pumps around it and returns once the method and
// both pumps are done.
func runStreamOnInstance(ctx context.Context, stream io.ReadWriter, inst *instance, method string, payload []byte) invokerResult {
	inst.pctx.setCorrelationID(agent.CorrelationIDFromContext(ctx))
	// runActiveStream sets the instance's active stream before the
	// invoker runs so the host_stream_* primitives find a valid
	// streamCtx.
	invoker := func(ctx context.Context, methodName string, input []byte) ([]byte, error) {
		return inst.call(ctx, methodName, input)
	}
	s, doneCh := runActiveStream(ctx, inst.pctx, method, payload, invoker)

	// Spawn pumps. Use a derived context so we can cancel the
	// inbound pump (which may be blocked on link.ReadFrame) once
	// the wasm method returns.
	pumpCtx, cancelPumps := context.WithCancel(ctx)
	defer cancelPumps()

	inboundDone := make(chan struct{})
	go func() {
		defer close(inboundDone)
		pumpInboundFrames(pumpCtx, stream, s)
	}()
	outboundDone := make(chan struct{})
	go func() {
		defer close(outboundDone)
		pumpOutboundFrames(pumpCtx, stream, s)
	}()

	// Wait for the wasm method to return.
	res := <-doneCh

	// runActiveStream closes s.outbound before reporting, which lets
	// the outbound pump emit its terminal EOF + return.
	<-outboundDone

	// Inbound pump may still be blocked on link.ReadFrame. Cancel
	// the derived context so it exits.
	cancelPumps()
	<-inboundDone
	return res
}

// wireError emits a terminal KIND_ERROR PluginStreamFrame so the
// peer sees a structured failure, then returns the error wrapped
// with the same code so the caller's logs share the vocabulary.
// The write is best-effort — a failure means the wire is already
// broken and there's nothing useful to do.
func wireError(w io.Writer, code, message string) error {
	_ = link.WriteFrame(w, &v2pb.PluginStreamFrame{
		Source:       v2pb.PluginStreamFrame_SOURCE_OUTBOUND,
		Kind:         v2pb.PluginStreamFrame_KIND_ERROR,
		ErrorCode:    code,
		ErrorMessage: message,
	})
	return fmt.Errorf("plugin: %s: %s", code, message)
}
