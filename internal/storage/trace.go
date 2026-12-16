package storage

import (
	"context"
	"database/sql/driver"

	"github.com/XSAM/otelsql"
	semconv "go.opentelemetry.io/otel/semconv/v1.45.0"
	"go.opentelemetry.io/otel/trace"
)

// dbTraceOptions instruments the SQLite driver: one span per query,
// exec and transaction (statement text with placeholders, never the
// bound arguments). Spans are only made inside an existing trace (an
// HTTP request, an agent RPC, a resumable segment), so background
// sweeps and metric scrapes do not mint a root trace per query. With
// tracing off the global no-op provider makes every span free.
func dbTraceOptions() []otelsql.Option {
	return []otelsql.Option{
		otelsql.WithAttributes(semconv.DBSystemNameSQLite),
		otelsql.WithSpanOptions(otelsql.SpanOptions{
			DisableErrSkip:       true,
			OmitConnResetSession: true,
			OmitConnPrepare:      true,
			OmitRows:             true,
			OmitConnectorConnect: true,
			SpanFilter:           inTrace,
		}),
	}
}

// inTrace admits a span only under an existing span.
func inTrace(ctx context.Context, _ otelsql.Method, _ string, _ []driver.NamedValue) bool {
	return trace.SpanContextFromContext(ctx).IsValid()
}
