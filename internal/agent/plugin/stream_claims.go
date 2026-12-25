package plugin

import (
	"context"
	"fmt"
	"io"

	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// StreamClaim says which plugin serves a type of stream. A claim comes before
// the agent's own handlers (serve_link.go). HostHandler is "wasm:<method>", an
// export of the plugin.
type StreamClaim struct {
	PluginID    string // owner
	HostHandler string // "wasm:<method_name>" — see wasm_handler.go
	StreamName  string // plugin-author-facing label, for audit
}

// ClaimedStreamTypes returns the stream types that enabled plugins serve,
// named as in v2pb.StreamType ("STREAM_TYPE_FILE_READ"). The agent logs at its
// start which are missing.
func (r *Registry) ClaimedStreamTypes() map[string]struct{} {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make(map[string]struct{})
	for _, l := range r.plugins {
		if !l.entry.Enabled {
			continue
		}
		for _, s := range l.manifest.Streams {
			if s.StreamType != "" {
				out[s.StreamType] = struct{}{}
			}
		}
	}
	return out
}

// StreamClaim is the per-StreamType lookup the agent dispatcher
// uses. Returns the claim and whether one was found. ok=false means
// no enabled plugin owns this type (the dispatcher falls through to
// its built-in switch in serve_link.go).
func (r *Registry) StreamClaim(t v2pb.StreamType) (claim StreamClaim, ok bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, l := range r.plugins {
		if !l.entry.Enabled {
			continue
		}
		for _, s := range l.manifest.Streams {
			if s.StreamType != t.String() {
				continue
			}
			return StreamClaim{
				PluginID:    l.id,
				HostHandler: s.HostHandler,
				StreamName:  s.Name,
			}, true
		}
	}
	return StreamClaim{}, false
}

// HasTerminals reports whether a plugin gives this host terminals.
func (r *Registry) HasTerminals() bool {
	_, ok := r.StreamClaim(v2pb.StreamType_STREAM_TYPE_PROCESS_OPEN)
	return ok
}

// DispatchStream gives a stream to the plugin that claims its type. It returns
// false if there is none; with true, the error is that of the plugin or its
// dispatch.
//
// STREAM_TYPE_PLUGIN_STREAM names its plugin in the request
// (DispatchPluginStream). STREAM_TYPE_FILE_UPLOAD is served by the agent
// itself (upload.go), so no manifest can claim it.
func (r *Registry) DispatchStream(ctx context.Context, t v2pb.StreamType, stream io.ReadWriteCloser, metadata []byte) (handled bool, err error) {
	if t == v2pb.StreamType_STREAM_TYPE_PLUGIN_STREAM {
		return true, r.DispatchPluginStream(ctx, stream, metadata)
	}
	if t == v2pb.StreamType_STREAM_TYPE_FILE_UPLOAD {
		return true, r.serveFileUpload(ctx, stream, metadata)
	}
	claim, ok := r.StreamClaim(t)
	if !ok {
		return false, nil
	}
	method, isWasm := parseWasmHandler(claim.HostHandler)
	if !isWasm {
		// Manifest validation should have caught this at install time;
		// surfacing it loudly here defends against an out-of-band edit
		// or a future host_handler form we haven't taught the
		// dispatcher about yet.
		return true, fmt.Errorf("plugin: stream %s: claim by %s has unsupported host_handler %q",
			t.String(), claim.PluginID, claim.HostHandler)
	}
	return true, r.DispatchLegacyWasmStream(ctx, t, stream, claim.PluginID, method, metadata)
}
