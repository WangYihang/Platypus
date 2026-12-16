package telemetry

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"sort"
	"strings"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/exporters/otlp/otlplog/otlploggrpc"
	"go.opentelemetry.io/otel/exporters/otlp/otlplog/otlploghttp"
	otellog "go.opentelemetry.io/otel/log"
	sdklog "go.opentelemetry.io/otel/sdk/log"
)

// Standard OpenTelemetry environment variables for log export. The
// exporter reads the rest (headers, timeouts, TLS) itself.
const (
	EnvLogsExporter = "OTEL_LOGS_EXPORTER"
	EnvLogsEndpoint = "OTEL_EXPORTER_OTLP_LOGS_ENDPOINT"
	EnvLogsProtocol = "OTEL_EXPORTER_OTLP_LOGS_PROTOCOL"
)

// LogsEnabled reports whether the environment asks for OTLP log
// export, by the same rule as TracingEnabled: OTEL_LOGS_EXPORTER=otlp,
// or an OTLP endpoint (logs-specific or general) is set and
// OTEL_LOGS_EXPORTER is unset. OTEL_SDK_DISABLED=true and
// OTEL_LOGS_EXPORTER=none always turn it off.
func LogsEnabled() (bool, error) {
	if strings.EqualFold(os.Getenv(EnvSDKDisabled), "true") {
		return false, nil
	}
	switch exp := strings.ToLower(strings.TrimSpace(os.Getenv(EnvLogsExporter))); exp {
	case "none":
		return false, nil
	case "otlp":
	case "":
		if os.Getenv(EnvEndpoint) == "" && os.Getenv(EnvLogsEndpoint) == "" {
			return false, nil
		}
	default:
		return false, fmt.Errorf("%w: %s=%q: only otlp or none are supported", ErrInvalidEnv, EnvLogsExporter, exp)
	}
	_, err := logsProtocol()
	return err == nil, err
}

// logsProtocol is protocol for the logs signal.
func logsProtocol() (string, error) {
	p := os.Getenv(EnvLogsProtocol)
	if p == "" {
		p = os.Getenv(EnvProtocol)
	}
	switch p {
	case "", protocolHTTPProtobuf:
		return protocolHTTPProtobuf, nil
	case protocolGRPC:
		return protocolGRPC, nil
	}
	return "", fmt.Errorf("%w: %s / %s %q: use grpc or http/protobuf", ErrInvalidEnv, EnvLogsProtocol, EnvProtocol, p)
}

// LogExport is a started (or disabled) OTLP log pipeline.
type LogExport struct {
	provider *sdklog.LoggerProvider
}

// Enabled reports whether log records are exported.
func (l *LogExport) Enabled() bool { return l != nil && l.provider != nil }

// Handler is a slog handler exporting every record it is given.
// Nil when export is off.
func (l *LogExport) Handler() slog.Handler {
	if !l.Enabled() {
		return nil
	}
	return NewOTelHandler(l.provider.Logger(InstrumentationName))
}

// Shutdown flushes buffered records and stops the exporter. Safe on a
// disabled or nil LogExport.
func (l *LogExport) Shutdown(ctx context.Context) error {
	if !l.Enabled() {
		return nil
	}
	return l.provider.Shutdown(ctx)
}

// SetupLogExport starts OTLP log export when the environment asks for
// it (see LogsEnabled). Off, it starts nothing.
func SetupLogExport(ctx context.Context, serviceName, version string) (*LogExport, error) {
	on, err := LogsEnabled()
	if err != nil || !on {
		return &LogExport{}, err
	}
	exp, err := newLogExporter(ctx)
	if err != nil {
		return &LogExport{}, fmt.Errorf("otlp log exporter: %w", err)
	}
	res, err := newResource(ctx, serviceName, version)
	if err != nil {
		return &LogExport{}, err
	}
	lp := sdklog.NewLoggerProvider(sdklog.WithProcessor(sdklog.NewBatchProcessor(exp)), sdklog.WithResource(res))
	return &LogExport{provider: lp}, nil
}

func newLogExporter(ctx context.Context) (sdklog.Exporter, error) {
	p, err := logsProtocol()
	if err != nil {
		return nil, err
	}
	if p == protocolGRPC {
		return otlploggrpc.New(ctx)
	}
	return otlploghttp.New(ctx)
}

// NewOTelHandler is a slog handler emitting to an OpenTelemetry
// logger: the message is the body, the level the severity, and every
// attribute (groups flattened to dotted keys) a log attribute. The
// span in the context, if any, correlates the record with its trace.
func NewOTelHandler(l otellog.Logger) slog.Handler {
	return &otelHandler{logger: l}
}

type otelHandler struct {
	logger otellog.Logger
	attrs  []attribute.KeyValue
	group  string
}

func (h *otelHandler) Enabled(context.Context, slog.Level) bool { return true }

func (h *otelHandler) Handle(ctx context.Context, r slog.Record) error {
	var rec otellog.Record
	rec.SetTimestamp(r.Time)
	rec.SetObservedTimestamp(time.Now())
	rec.SetBody(attribute.StringValue(r.Message))
	rec.SetSeverity(severity(r.Level))
	rec.SetSeverityText(strings.ToLower(r.Level.String()))
	rec.AddAttributes(h.attrs...)
	r.Attrs(func(a slog.Attr) bool {
		rec.AddAttributes(toKeyValues(h.group, a)...)
		return true
	})
	h.logger.Emit(ctx, rec)
	return nil
}

func (h *otelHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	c := *h
	c.attrs = append([]attribute.KeyValue(nil), h.attrs...)
	for _, a := range attrs {
		c.attrs = append(c.attrs, toKeyValues(h.group, a)...)
	}
	return &c
}

func (h *otelHandler) WithGroup(name string) slog.Handler {
	c := *h
	c.group = dotted(h.group, name)
	return &c
}

func severity(l slog.Level) otellog.Severity {
	switch {
	case l >= slog.LevelError:
		return otellog.SeverityError
	case l >= slog.LevelWarn:
		return otellog.SeverityWarn
	case l >= slog.LevelInfo:
		return otellog.SeverityInfo
	}
	return otellog.SeverityDebug
}

func dotted(group, key string) string {
	if group == "" {
		return key
	}
	return group + "." + key
}

// toKeyValues converts one slog attribute; a group becomes one
// attribute per member.
func toKeyValues(group string, a slog.Attr) []attribute.KeyValue {
	v := a.Value.Resolve()
	key := dotted(group, a.Key)
	if v.Kind() == slog.KindGroup {
		var out []attribute.KeyValue
		for _, m := range v.Group() {
			out = append(out, toKeyValues(key, m)...)
		}
		return out
	}
	if a.Key == "" {
		return nil
	}
	return []attribute.KeyValue{{Key: attribute.Key(key), Value: toValue(v)}}
}

func toValue(v slog.Value) attribute.Value {
	switch v.Kind() {
	case slog.KindString:
		return attribute.StringValue(v.String())
	case slog.KindInt64:
		return attribute.Int64Value(v.Int64())
	case slog.KindBool:
		return attribute.BoolValue(v.Bool())
	case slog.KindFloat64:
		return attribute.Float64Value(v.Float64())
	case slog.KindAny:
		if m, ok := v.Any().(map[string]string); ok {
			return mapValue(m)
		}
	}
	return attribute.StringValue(v.String())
}

func mapValue(m map[string]string) attribute.Value {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	kvs := make([]attribute.KeyValue, 0, len(keys))
	for _, k := range keys {
		kvs = append(kvs, attribute.String(k, m[k]))
	}
	return attribute.MapValue(kvs...)
}
