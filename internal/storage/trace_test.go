package storage

import (
	"context"
	"testing"

	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
)

// Queries are spans only inside an existing trace, and never carry
// the bound arguments.
func TestQuerySpansOnlyInsideATrace(t *testing.T) {
	exp := tracetest.NewInMemoryExporter()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSyncer(exp))
	t.Cleanup(func() { _ = tp.Shutdown(context.Background()) })
	otel.SetTracerProvider(tp)

	db, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	exp.Reset()

	var n int
	if err := db.QueryRowContext(context.Background(), "SELECT ?", 41).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if got := len(exp.GetSpans()); got != 0 {
		t.Fatalf("%d spans for a query outside any trace; want 0", got)
	}

	ctx, parent := tp.Tracer("test").Start(context.Background(), "request")
	if err := db.QueryRowContext(ctx, "SELECT ?", "secret-arg").Scan(new(string)); err != nil {
		t.Fatal(err)
	}
	parent.End()
	var found bool
	for _, s := range exp.GetSpans() {
		if s.Parent.SpanID() != parent.SpanContext().SpanID() {
			continue
		}
		found = true
		for _, kv := range s.Attributes {
			if kv.Value.String() == "secret-arg" {
				t.Errorf("span %s carries a bound argument (%s)", s.Name, kv.Key)
			}
			if kv.Key == "db.system.name" && kv.Value.AsString() != "sqlite" {
				t.Errorf("db.system.name = %s", kv.Value.AsString())
			}
		}
	}
	if !found {
		t.Errorf("no query span under the request span; got %d spans", len(exp.GetSpans()))
	}
}
