package api

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"

	"github.com/WangYihang/Platypus/internal/ops"
	"github.com/WangYihang/Platypus/internal/telemetry"
)

// TracingMiddleware opens one server span per HTTP request, named
// "METHOD /route/:template" after the gin route (never the raw path,
// so ids in URLs do not explode span names), and continues an
// incoming W3C traceparent. WebSocket upgrades (agent links,
// terminals, event streams live for hours) and the probes are not
// traced. With tracing off the global no-op provider makes this
// nearly free.
func TracingMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		if !traceable(c.Request) {
			c.Next()
			return
		}
		route := c.FullPath()
		ctx := otel.GetTextMapPropagator().Extract(c.Request.Context(), propagation.HeaderCarrier(c.Request.Header))
		ctx, span := telemetry.Tracer().Start(ctx, spanName(c.Request.Method, route),
			trace.WithSpanKind(trace.SpanKindServer),
			trace.WithAttributes(
				attribute.String("http.request.method", c.Request.Method),
				attribute.String("http.route", route),
			))
		defer span.End()
		c.Request = c.Request.WithContext(ctx)
		c.Next()
		status := c.Writer.Status()
		span.SetAttributes(attribute.Int("http.response.status_code", status))
		if status >= http.StatusInternalServerError {
			span.SetStatus(codes.Error, http.StatusText(status))
		}
	}
}

// spanName is "METHOD route", or just the method when no route
// matched (the SPA fallback, scanners).
func spanName(method, route string) string {
	if route == "" {
		return method
	}
	return method + " " + route
}

// traceable excludes WebSocket upgrades and the probes.
func traceable(r *http.Request) bool {
	if strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
		return false
	}
	switch r.URL.Path {
	case ops.PathLivez, ops.PathReadyz, ops.PathHealthz:
		return false
	}
	return true
}
