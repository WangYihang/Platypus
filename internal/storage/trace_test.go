package storage

import (
	"context"
	"strings"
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

	db := openTestDB(t, ":memory:")
	exp.Reset()
	wantSystem := "sqlite"
	if onPostgres() {
		wantSystem = "postgresql"
	}

	var n int
	if err := db.QueryRowContext(context.Background(), "SELECT CAST(? AS INTEGER)", 41).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if got := len(exp.GetSpans()); got != 0 {
		t.Fatalf("%d spans for a query outside any trace; want 0", got)
	}

	ctx, parent := tp.Tracer("test").Start(context.Background(), "request")
	if err := db.QueryRowContext(ctx, "SELECT CAST(? AS TEXT)", "secret-arg").Scan(new(string)); err != nil {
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
			if kv.Key == "db.system.name" && kv.Value.AsString() != wantSystem {
				t.Errorf("db.system.name = %s", kv.Value.AsString())
			}
		}
	}
	if !found {
		t.Errorf("no query span under the request span; got %d spans", len(exp.GetSpans()))
	}
}

// What somebody searches for in the activity log may be a password.
func TestActivitySearch_WordsAreNotInTheStatement(t *testing.T) {
	exp := tracetest.NewInMemoryExporter()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSyncer(exp))
	t.Cleanup(func() { _ = tp.Shutdown(context.Background()) })
	otel.SetTracerProvider(tp)
	db := openTestDB(t, ":memory:")
	if err := db.Activities().Record(t.Context(), &Activity{
		ActorType: "user", Category: CategoryCommand, Action: "command.exec", Outcome: OutcomeSuccess, FullCommand: "login s3cretword",
	}); err != nil {
		t.Fatal(err)
	}
	ctx, parent := tp.Tracer("test").Start(t.Context(), "request")
	defer parent.End()
	for _, full := range []bool{false, true} {
		exp.Reset()
		want := map[bool]int{true: 1}[full]
		f := ActivityFilter{Search: "s3cretword", FullCommands: full}
		rows, _, err := db.Activities().List(ctx, AllHosts(), f)
		if err != nil || len(rows) != want {
			t.Errorf("complete commands %v: %d rows, %v", full, len(rows), err)
		}
		if n, _, err := db.Activities().Count(ctx, AllHosts(), f); err != nil || n != int64(want) {
			t.Errorf("complete commands %v: count %d, %v", full, n, err)
		}
		searches := 0
		for _, s := range exp.GetSpans() {
			for _, kv := range s.Attributes {
				if strings.Contains(kv.Value.String(), "s3cretword") {
					t.Errorf("span %s has the word in %s: %s", s.Name, kv.Key, kv.Value.String())
				}
				if strings.Contains(kv.Value.String(), "FROM activities") {
					searches++
				}
			}
		}
		if searches < 2 {
			t.Errorf("the spans have %d searches, want 2", searches)
		}
	}
}
