package storage

import (
	"context"
	"database/sql/driver"

	"github.com/XSAM/otelsql"
	semconv "go.opentelemetry.io/otel/semconv/v1.45.0"
	"go.opentelemetry.io/otel/trace"
)

// dbTraceOptions adds a span per query, exec and transaction, with the
// statement but never the arguments. Only inside an existing trace, so that
// background work does not start one per query.
func dbTraceOptions(dialect Dialect) []otelsql.Option {
	system := semconv.DBSystemNameSQLite
	if dialect.Name() == dialectPostgres {
		system = semconv.DBSystemNamePostgreSQL
	}
	return []otelsql.Option{
		otelsql.WithAttributes(system),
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
