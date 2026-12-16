package log

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"testing"

	"go.opentelemetry.io/otel/trace"
)

func decodeLine(t *testing.T, buf *bytes.Buffer) map[string]any {
	t.Helper()
	out := map[string]any{}
	if err := json.Unmarshal(buf.Bytes(), &out); err != nil {
		t.Fatalf("decode %q: %v", buf.String(), err)
	}
	buf.Reset()
	return out
}

func TestWithTraceAddsIDsWhenSpanActive(t *testing.T) {
	var buf bytes.Buffer
	l := slog.New(WithTrace(slog.NewJSONHandler(&buf, nil))).With("service", "test")
	sc := trace.NewSpanContext(trace.SpanContextConfig{
		TraceID:    trace.TraceID{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16},
		SpanID:     trace.SpanID{1, 2, 3, 4, 5, 6, 7, 8},
		TraceFlags: trace.FlagsSampled,
	})
	ctx := trace.ContextWithSpanContext(context.Background(), sc)

	l.InfoContext(ctx, "with_span")
	got := decodeLine(t, &buf)
	if got[KeyTraceID] != sc.TraceID().String() || got[KeySpanID] != sc.SpanID().String() {
		t.Errorf("line = %v; want trace_id %s span_id %s", got, sc.TraceID(), sc.SpanID())
	}
	if got["service"] != "test" {
		t.Errorf("base field lost through With: %v", got)
	}

	l.InfoContext(context.Background(), "no_span")
	if got := decodeLine(t, &buf); got[KeyTraceID] != nil || got[KeySpanID] != nil {
		t.Errorf("line without a span carries ids: %v", got)
	}
	l.Info("no_ctx")
	if got := decodeLine(t, &buf); got[KeyTraceID] != nil {
		t.Errorf("line without ctx carries ids: %v", got)
	}
}

func TestWithTraceIdempotent(t *testing.T) {
	h := WithTrace(slog.NewJSONHandler(&bytes.Buffer{}, nil))
	if WithTrace(h) != h {
		t.Error("WithTrace wrapped twice")
	}
}

func TestPackageLoggerCorrelates(t *testing.T) {
	if _, ok := L.Handler().(traceHandler); !ok {
		t.Errorf("L's handler is %T; want the trace-correlating wrapper", L.Handler())
	}
}
