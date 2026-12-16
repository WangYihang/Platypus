package resumable

import (
	"context"
	"strings"
	"testing"

	"go.opentelemetry.io/otel/attribute"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"

	"github.com/WangYihang/Platypus/internal/telemetry"
)

// spanRecordingInvoker records the span context each segment's
// InvokeSegment was called with.
type spanRecordingInvoker struct {
	*fakeInvoker
	seen []trace.SpanContext
}

func (s *spanRecordingInvoker) InvokeSegment(ctx context.Context, seg Segment) (*SegmentResult, error) {
	s.seen = append(s.seen, trace.SpanContextFromContext(ctx))
	return s.fakeInvoker.InvokeSegment(ctx, seg)
}

// Each segment is one resumable.segment span carrying the job, plugin
// and outcome; the agent RPC runs inside it, and the storage layer's
// queries for the segment are its children.
func TestRunner_SegmentSpans(t *testing.T) {
	exp := tracetest.NewInMemoryExporter()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSyncer(exp))
	t.Cleanup(func() { _ = tp.Shutdown(context.Background()) })
	telemetry.Install(tp)

	f := newFixture(t, 1)
	inv := &spanRecordingInvoker{fakeInvoker: f.inv}
	f.r.inv = inv
	j := f.start(t)
	exp.Reset()
	f.step()

	var seg tracetest.SpanStub
	var dbChildren int
	for _, s := range exp.GetSpans() {
		if s.Name == "resumable.segment" {
			seg = s
		}
	}
	if seg.Name == "" {
		t.Fatal("no resumable.segment span")
	}
	attrs := map[attribute.Key]string{}
	for _, kv := range seg.Attributes {
		attrs[kv.Key] = kv.Value.String()
	}
	if attrs["platypus.job_id"] != j.ID || attrs["platypus.plugin_id"] != "com.example.scan" ||
		attrs["platypus.segment_outcome"] != "ok" || attrs["platypus.job_state"] != "done" {
		t.Errorf("segment attributes = %v", attrs)
	}
	if len(inv.seen) != 1 || inv.seen[0].SpanID() != seg.SpanContext.SpanID() {
		t.Errorf("InvokeSegment ran outside the segment span: %v", inv.seen)
	}
	for _, s := range exp.GetSpans() {
		if strings.HasPrefix(s.Name, "sql.") && s.Parent.SpanID() == seg.SpanContext.SpanID() {
			dbChildren++
		}
	}
	if dbChildren == 0 {
		t.Errorf("no sql.* child spans under the segment; spans: %d", len(exp.GetSpans()))
	}
}
