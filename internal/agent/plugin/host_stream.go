package plugin

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"io"
	"slices"
	"sync/atomic"

	extism "github.com/extism/go-sdk"
)

// How a plugin reads and writes the stream that it serves. The functions take
// no id: the dispatcher sets pctx.activeStream before the call and clears it
// after, and an instance runs one call at a time.

// streamCtx is the state of one stream. It has either wire or the channels,
// and host_stream_* go by that:
//
//   - PLUGIN_STREAM: pumpInboundFrames and pumpOutboundFrames carry the
//     channels, in PluginStreamFrame.
//   - A typed stream (DispatchLegacyWasmStream): host_stream_* read and
//     write frames with a length on wire, as link.ReadFrame and WriteFrame.
type streamCtx struct {
	id          uint32
	inbound     chan []byte // pump-mode: wire → wasm reader
	outbound    chan []byte // pump-mode: wasm writer → wire
	writeClosed atomic.Bool // host_stream_close → outbound closed; subsequent writes fail
	inboundEOF  atomic.Bool // wire EOF observed; subsequent reads return empty

	// wire is the agent's stream of a typed stream, for both directions; nil
	// otherwise. No lock: an instance runs one call at a time.
	wire io.ReadWriter

	// appendMode: the stream is a FILE_WRITE with append set, so
	// host_fs_write_range writes at the end of the file whatever offset
	// it is given. sys-files-write counts its offsets from 0 also then.
	appendMode bool

	// fileRead: the stream is a FILE_READ, which takes FileChunks.
	fileRead bool

	// lastResult is the memory block of the latest host function result
	// in typed-stream mode, 0 when there is none; see freeLastResult.
	lastResult uint64

	// clock limits how long the method computes; nil without a wasm call.
	clock *streamClock
}

// freeLastResult frees the block the previous host call of a typed stream
// returned. The Rust PDK copies a result and never frees it, and extism frees
// only when the plugin method returns: without this, a stream dies once the
// bytes it moved reach the plugin's max_memory_mb.
//
// So in a typed stream a result is valid until the next host call. args are
// that call's own blocks: a plugin that did free the result may have got the
// same block back for one of them.
func (s *streamCtx) freeLastResult(p *extism.CurrentPlugin, args []uint64) {
	if s.lastResult != 0 && !slices.Contains(args, s.lastResult) {
		_ = p.Free(s.lastResult)
	}
	s.lastResult = 0
}

// activeStream returns the instance's current active stream, or nil
// when no stream is in flight (the universal state today, and the
// resting state between calls).
func (pctx *pluginCtx) activeStream() *streamCtx {
	if pctx == nil {
		return nil
	}
	return pctx.activeStreamPtr.Load()
}

// setActiveStream stashes the per-stream state for the upcoming
// wasm method call. Called by the dispatcher on an instance it holds
// from the pool, so concurrent setters are not possible in
// production.
func (pctx *pluginCtx) setActiveStream(s *streamCtx) {
	pctx.activeStreamPtr.Store(s)
}

// clearActiveStream releases the slot when the wasm method returns.
// Idempotent — a double-clear is a no-op.
func (pctx *pluginCtx) clearActiveStream() {
	pctx.activeStreamPtr.Store(nil)
}

// hostStreamRead returns the next frame, as base64 in the envelope, or no data
// at the end: from wire in a typed stream, else from the channel of
// pumpInboundFrames.
//
// It does not look at s.inboundEOF: the pump may have put a last chunk into
// the channel before it closed it.
func (pctx *pluginCtx) hostStreamRead(ctx context.Context, p *extism.CurrentPlugin, stack []uint64) {
	s := pctx.activeStream()
	if s == nil {
		returnEnvelope(p, stack, failed("stream_not_active"))
		return
	}
	moved := false
	s.clock.pause()
	defer s.clock.resume(&moved)
	if s.wire != nil {
		var hdr [4]byte
		if _, err := io.ReadFull(s.wire, hdr[:]); err != nil {
			if err == io.EOF {
				returnEnvelope(p, stack, envelope{Ok: true, Data: rawJSONString("")})
				return
			}
			returnEnvelope(p, stack, failed("read_header: "+err.Error()))
			return
		}
		length := binary.BigEndian.Uint32(hdr[:])
		if length > linkFrameMaxBytes {
			returnEnvelope(p, stack, failed("frame_too_large"))
			return
		}
		body := make([]byte, length)
		if length > 0 {
			if _, err := io.ReadFull(s.wire, body); err != nil {
				returnEnvelope(p, stack, failed("read_body: "+err.Error()))
				return
			}
		}
		moved = true
		returnEnvelope(p, stack, envelope{Ok: true, Data: rawJSONString(base64.StdEncoding.EncodeToString(body))})
		return
	}
	select {
	case b, ok := <-s.inbound:
		if !ok {
			s.inboundEOF.Store(true)
			returnEnvelope(p, stack, envelope{Ok: true, Data: rawJSONString("")})
			return
		}
		moved = true
		returnEnvelope(p, stack, envelope{Ok: true, Data: rawJSONString(base64.StdEncoding.EncodeToString(b))})
	case <-ctx.Done():
		returnEnvelope(p, stack, failed("ctx_cancelled"))
	}
}

// hostStreamWrite sends one frame: to wire in a typed stream, as
// link.ReadFrame takes it, else to the channel of pumpOutboundFrames, where a
// full channel holds the plugin back.
func (pctx *pluginCtx) hostStreamWrite(ctx context.Context, p *extism.CurrentPlugin, stack []uint64) {
	s := pctx.activeStream()
	if s == nil {
		returnEnvelope(p, stack, failed("stream_not_active"))
		return
	}
	if s.writeClosed.Load() {
		returnEnvelope(p, stack, failed("stream_write_closed"))
		return
	}
	raw, err := p.ReadBytes(stack[0])
	if err != nil {
		returnEnvelope(p, stack, failed("read_bytes: "+err.Error()))
		return
	}
	moved := false
	s.clock.pause()
	defer s.clock.resume(&moved)
	if s.wire != nil {
		if len(raw) > linkFrameMaxBytes {
			returnEnvelope(p, stack, failed("frame_too_large"))
			return
		}
		var hdr [4]byte
		binary.BigEndian.PutUint32(hdr[:], uint32(len(raw)))
		if _, err := s.wire.Write(hdr[:]); err != nil {
			returnEnvelope(p, stack, failed("write_header: "+err.Error()))
			return
		}
		if len(raw) > 0 {
			if _, err := s.wire.Write(raw); err != nil {
				returnEnvelope(p, stack, failed("write_body: "+err.Error()))
				return
			}
		}
		moved = true
		returnEnvelope(p, stack, envelope{Ok: true})
		return
	}
	select {
	case s.outbound <- raw:
		moved = true
		returnEnvelope(p, stack, envelope{Ok: true})
	case <-ctx.Done():
		returnEnvelope(p, stack, failed("ctx_cancelled"))
	}
}

// hostStreamClose marks the outbound side EOF. Subsequent writes
// return stream_write_closed. The agent's bridge converts the
// channel close into a terminal KIND_EOF frame on the wire.
func (pctx *pluginCtx) hostStreamClose(_ context.Context, p *extism.CurrentPlugin, stack []uint64) {
	s := pctx.activeStream()
	if s == nil {
		returnEnvelope(p, stack, failed("stream_not_active"))
		return
	}
	// In legacy-wasm-bridge mode the wasm writes directly to the
	// wire and there's no channel to close — the underlying stream's
	// lifetime is owned by the dispatcher. The call still succeeds
	// so plugin code that calls host_stream_close defensively at end
	// of its method body keeps working in both modes.
	if s.wire != nil {
		s.writeClosed.Store(true)
		returnEnvelope(p, stack, envelope{Ok: true})
		return
	}
	if !s.writeClosed.Swap(true) {
		close(s.outbound)
	}
	returnEnvelope(p, stack, envelope{Ok: true})
}

// linkFrameMaxBytes mirrors internal/link.FrameMaxBytes to keep
// host_stream_*'s legacy-wire-mode bound aligned with the wire-side
// reader's check. Hard-coded rather than imported to avoid pulling
// internal/link into host_stream.go's import set just for the
// constant.
const linkFrameMaxBytes = 1 << 20 // 1 MiB
