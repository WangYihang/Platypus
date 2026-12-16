package link

import (
	"context"
	"testing"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"

	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// openAndAccept opens one stream from a to b with ctx and returns the
// header b received.
func openAndAccept(t *testing.T, ctx context.Context) *v2pb.StreamHeader {
	t.Helper()
	a, b := pairedSessions(t)
	got := make(chan *v2pb.StreamHeader, 1)
	go func() {
		hdr, stream, err := b.Accept()
		if err != nil {
			got <- nil
			return
		}
		_ = stream.Close()
		got <- hdr
	}()
	stream, err := a.OpenContext(ctx, v2pb.StreamType_STREAM_TYPE_RPC, nil, "corr")
	if err != nil {
		t.Fatalf("OpenContext: %v", err)
	}
	defer stream.Close()
	hdr := <-got
	if hdr == nil {
		t.Fatal("Accept failed")
	}
	return hdr
}

var remoteParent = trace.NewSpanContext(trace.SpanContextConfig{
	TraceID:    trace.TraceID{0xa, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15},
	SpanID:     trace.SpanID{0xb, 1, 2, 3, 4, 5, 6, 7},
	TraceFlags: trace.FlagsSampled,
})

// The sender's span context crosses the link in the StreamHeader and
// becomes the remote parent on the receiver; without a span (or with
// tracing off on either end) the header carries nothing and the
// receiver's context is unchanged.
func TestTraceContextCrossesTheLink(t *testing.T) {
	// Tracing off (no propagator): nothing is sent even with a span.
	ctx := trace.ContextWithSpanContext(context.Background(), remoteParent)
	if hdr := openAndAccept(t, ctx); len(hdr.GetTraceContext()) != 0 {
		t.Fatalf("trace context sent with tracing off: %v", hdr.GetTraceContext())
	}

	otel.SetTextMapPropagator(propagation.TraceContext{})
	t.Cleanup(func() { otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator()) })

	// No span in ctx: nothing sent; receiver ctx unchanged.
	hdr := openAndAccept(t, context.Background())
	if len(hdr.GetTraceContext()) != 0 {
		t.Fatalf("trace context sent without a span: %v", hdr.GetTraceContext())
	}
	if sc := trace.SpanContextFromContext(ContextWithTraceContext(context.Background(), hdr)); sc.IsValid() {
		t.Errorf("receiver got span context %v from an empty header", sc)
	}

	// A span in ctx: traceparent sent and extracted as remote parent.
	hdr = openAndAccept(t, ctx)
	if hdr.GetTraceContext()["traceparent"] == "" {
		t.Fatalf("no traceparent in header: %v", hdr.GetTraceContext())
	}
	sc := trace.SpanContextFromContext(ContextWithTraceContext(context.Background(), hdr))
	if sc.TraceID() != remoteParent.TraceID() || sc.SpanID() != remoteParent.SpanID() || !sc.IsRemote() {
		t.Errorf("extracted %v; want remote %v", sc, remoteParent)
	}
}
