package agent

import (
	"context"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"

	"github.com/WangYihang/Platypus/internal/telemetry"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// startServeSpan opens the server span of one RPC the agent serves.
// Its parent is the server's agent.rpc span when the stream header
// carried trace context, else it starts a new trace (only exported
// when the agent has tracing on).
func startServeSpan(ctx context.Context, method, correlationID string) (context.Context, trace.Span) {
	return telemetry.Tracer().Start(ctx, "rpc.serve "+method,
		trace.WithSpanKind(trace.SpanKindServer),
		trace.WithAttributes(
			attribute.String("rpc.system", "platypus"),
			attribute.String("rpc.method", method),
			attribute.String("platypus.correlation_id", correlationID),
		))
}

// endServeSpan marks span failed when the handler reported an error.
func endServeSpan(span trace.Span, resp *v2pb.RpcResponse) {
	switch {
	case resp == nil:
		span.SetStatus(codes.Error, "empty response")
	case resp.GetError() != "":
		span.SetStatus(codes.Error, resp.GetError())
	}
}

// startStreamSpan opens an agent.stream span for a non-RPC stream
// (file scan, plugin management, ...) whose header carried the
// server's trace context; RPC streams get rpc.serve instead, and a
// stream without a remote parent (terminals, untraced servers) gets
// no span, so long-lived streams never start their own traces. The
// returned function ends the span.
func startStreamSpan(ctx context.Context, hdr *v2pb.StreamHeader) (context.Context, func()) {
	if hdr.GetType() == v2pb.StreamType_STREAM_TYPE_RPC || !trace.SpanContextFromContext(ctx).IsRemote() {
		return ctx, func() {}
	}
	ctx, span := telemetry.Tracer().Start(ctx, "agent.stream "+hdr.GetType().String(),
		trace.WithSpanKind(trace.SpanKindServer),
		trace.WithAttributes(attribute.String("platypus.correlation_id", hdr.GetCorrelationId())))
	return ctx, func() { span.End() }
}
