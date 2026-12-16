package link

import (
	"context"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"

	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// injectTraceContext returns the W3C trace-context headers of the
// span in ctx (traceparent, tracestate, baggage) for
// StreamHeader.trace_context, or nil when tracing is off or ctx has
// no span: the global propagator is a no-op until tracing starts.
func injectTraceContext(ctx context.Context) map[string]string {
	carrier := propagation.MapCarrier{}
	otel.GetTextMapPropagator().Inject(ctx, carrier)
	if len(carrier) == 0 {
		return nil
	}
	return carrier
}

// ContextWithTraceContext returns ctx carrying the remote span
// context the peer put in hdr, so spans started from it join the
// peer's trace. A header without trace context (a peer with tracing
// off) or a receiver with tracing off returns ctx unchanged.
func ContextWithTraceContext(ctx context.Context, hdr *v2pb.StreamHeader) context.Context {
	tc := hdr.GetTraceContext()
	if len(tc) == 0 {
		return ctx
	}
	return otel.GetTextMapPropagator().Extract(ctx, propagation.MapCarrier(tc))
}
