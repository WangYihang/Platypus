package plugin

import "context"

// invokerFn is the wasm-call seam runActiveStream injects. Production
// wraps extism.Plugin.CallWithContext on a *loaded; tests substitute a
// closure that fakes wasm by reading + writing through pctx.activeStream.
// Splitting the seam keeps runActiveStream pure-state-machine and lets
// the unit tests run without an extism runtime.
type invokerFn func(ctx context.Context, method string, input []byte) ([]byte, error)

// invokerResult bundles what an invoker returns so runActiveStream can
// hand both fields back through a single channel.
type invokerResult struct {
	output []byte
	err    error
}

// runActiveStream calls a method that serves a stream. It returns at once with
// the stream's state and a channel for the method's result; when the method
// returns, it clears activeStream and closes s.outbound.
//
// The caller moves the bytes: from the wire to s.inbound, which it closes at
// the end, and from s.outbound to the wire.
func runActiveStream(ctx context.Context, pctx *pluginCtx, method string, payload []byte, invoker invokerFn) (*streamCtx, <-chan invokerResult) {
	s := &streamCtx{
		inbound:  make(chan []byte, 1),
		outbound: make(chan []byte, 1),
	}
	pctx.setActiveStream(s)

	resultCh := make(chan invokerResult, 1)
	go func() {
		// Report only after the slot is cleared and outbound closed:
		// once the result is in, the dispatcher may hand the instance
		// (and so pctx) to the next call.
		var res invokerResult
		defer func() { resultCh <- res }()
		defer pctx.clearActiveStream()
		defer func() {
			// Idempotent close so the dispatcher's outbound drain
			// goroutine unblocks even when a plugin returned without
			// calling host_stream_close (e.g. early-error path).
			if !s.writeClosed.Swap(true) {
				close(s.outbound)
			}
		}()
		res.output, res.err = invoker(ctx, method, payload)
	}()
	return s, resultCh
}
