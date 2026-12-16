package log

import (
	"context"
	"log/slog"

	"go.opentelemetry.io/otel/trace"
)

// Log-line keys that tie a line to its trace.
const (
	KeyTraceID = "trace_id"
	KeySpanID  = "span_id"
)

// traceHandler adds trace_id / span_id to every record logged with a
// context that carries a valid span (L.InfoContext(ctx, ...)), so a
// log line links to its trace in Tempo / Jaeger. Lines logged without
// a context, or with tracing off, are unchanged.
type traceHandler struct {
	slog.Handler
}

// WithTrace wraps h with trace correlation. Idempotent.
func WithTrace(h slog.Handler) slog.Handler {
	if _, ok := h.(traceHandler); ok {
		return h
	}
	return traceHandler{Handler: h}
}

func (h traceHandler) Handle(ctx context.Context, r slog.Record) error {
	if sc := trace.SpanContextFromContext(ctx); sc.IsValid() {
		r = r.Clone()
		r.AddAttrs(
			slog.String(KeyTraceID, sc.TraceID().String()),
			slog.String(KeySpanID, sc.SpanID().String()),
		)
	}
	return h.Handler.Handle(ctx, r)
}

func (h traceHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return traceHandler{Handler: h.Handler.WithAttrs(attrs)}
}

func (h traceHandler) WithGroup(name string) slog.Handler {
	return traceHandler{Handler: h.Handler.WithGroup(name)}
}
