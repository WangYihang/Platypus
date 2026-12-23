// Package telemetry wires OpenTelemetry tracing and continuous
// profiling (Pyroscope push) into the server and the agent. Both are
// off by default: with no OTEL_* / Pyroscope settings nothing here
// starts an exporter, a goroutine or a network connection, and the
// global tracer provider stays the OpenTelemetry no-op.
//
// Tracing follows the standard OTEL_* environment variables; see
// docs/observability.md for the ones most people need.
package telemetry

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracegrpc"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	semconv "go.opentelemetry.io/otel/semconv/v1.45.0"
	"go.opentelemetry.io/otel/trace"

	"github.com/WangYihang/Platypus/internal/log"
)

// InstrumentationName is the tracer name every Platypus span uses.
const InstrumentationName = "github.com/WangYihang/Platypus"

// Default service names (OTEL_SERVICE_NAME overrides them).
const (
	ServiceServer = "platypus-server"
	ServiceAgent  = "platypus-agent"
)

// Standard OpenTelemetry environment variables read here. The OTLP
// exporters and the SDK read the rest (headers, timeouts, TLS,
// sampler, batch processor) themselves.
const (
	EnvSDKDisabled       = "OTEL_SDK_DISABLED"
	EnvTracesExporter    = "OTEL_TRACES_EXPORTER"
	EnvEndpoint          = "OTEL_EXPORTER_OTLP_ENDPOINT"
	EnvTracesEndpoint    = "OTEL_EXPORTER_OTLP_TRACES_ENDPOINT"
	EnvProtocol          = "OTEL_EXPORTER_OTLP_PROTOCOL"
	EnvTracesProtocol    = "OTEL_EXPORTER_OTLP_TRACES_PROTOCOL"
	EnvTracesSampler     = "OTEL_TRACES_SAMPLER"
	protocolGRPC         = "grpc"
	protocolHTTPProtobuf = "http/protobuf"
)

// ErrInvalidEnv wraps every rejected OTEL_* value.
var ErrInvalidEnv = errors.New("invalid OpenTelemetry setting")

// Tracer returns the Platypus tracer from the current global
// provider. Resolved per call so a provider installed after package
// init (or by a test) is picked up.
func Tracer() trace.Tracer {
	return otel.Tracer(InstrumentationName)
}

// TracingEnabled reports whether the environment asks for tracing:
// OTEL_TRACES_EXPORTER=otlp, or an OTLP endpoint is set and
// OTEL_TRACES_EXPORTER is unset. OTEL_SDK_DISABLED=true and
// OTEL_TRACES_EXPORTER=none always turn it off. It returns an error
// for settings this build cannot honour.
func TracingEnabled() (bool, error) {
	if strings.EqualFold(os.Getenv(EnvSDKDisabled), "true") {
		return false, nil
	}
	switch exp := strings.ToLower(strings.TrimSpace(os.Getenv(EnvTracesExporter))); exp {
	case "none":
		return false, nil
	case "otlp":
	case "":
		if os.Getenv(EnvEndpoint) == "" && os.Getenv(EnvTracesEndpoint) == "" {
			return false, nil
		}
	default:
		return false, fmt.Errorf("%w: %s=%q: only otlp or none are supported", ErrInvalidEnv, EnvTracesExporter, exp)
	}
	if _, err := protocol(); err != nil {
		return false, err
	}
	if err := checkSampler(); err != nil {
		return false, err
	}
	return true, nil
}

// protocol returns the OTLP protocol for traces: the traces-specific
// variable, else the general one, else http/protobuf (the spec
// default).
func protocol() (string, error) {
	p := os.Getenv(EnvTracesProtocol)
	if p == "" {
		p = os.Getenv(EnvProtocol)
	}
	switch p {
	case "", protocolHTTPProtobuf:
		return protocolHTTPProtobuf, nil
	case protocolGRPC:
		return protocolGRPC, nil
	}
	return "", fmt.Errorf("%w: %s / %s %q: use grpc or http/protobuf", ErrInvalidEnv, EnvTracesProtocol, EnvProtocol, p)
}

// mustProtocol is protocol for logging, after it was validated.
func mustProtocol() string {
	p, _ := protocol()
	return p
}

// samplers are the OTEL_TRACES_SAMPLER values the SDK understands.
var samplers = map[string]bool{
	"": true, "always_on": true, "always_off": true, "traceidratio": true,
	"parentbased_always_on": true, "parentbased_always_off": true, "parentbased_traceidratio": true,
}

// checkSampler rejects an OTEL_TRACES_SAMPLER the SDK would silently
// replace with its default.
func checkSampler() error {
	if s := os.Getenv(EnvTracesSampler); !samplers[s] {
		return fmt.Errorf("%w: %s=%q: use always_on, always_off, traceidratio or a parentbased_ variant", ErrInvalidEnv, EnvTracesSampler, s)
	}
	return nil
}

// Tracing is a started (or disabled) tracing pipeline.
type Tracing struct {
	provider *sdktrace.TracerProvider
}

// Enabled reports whether spans are exported.
func (t *Tracing) Enabled() bool { return t != nil && t.provider != nil }

// Shutdown flushes buffered spans and stops the exporter. Safe on a
// disabled or nil Tracing.
func (t *Tracing) Shutdown(ctx context.Context) error {
	if !t.Enabled() {
		return nil
	}
	return t.provider.Shutdown(ctx)
}

// SetupTracing starts tracing when the environment asks for it (see
// TracingEnabled) and installs the provider and the W3C trace-context
// + baggage propagator globally. When tracing is off it changes no
// global state and starts nothing. serviceName is the default
// service.name (OTEL_SERVICE_NAME and OTEL_RESOURCE_ATTRIBUTES win).
func SetupTracing(ctx context.Context, serviceName, version string) (*Tracing, error) {
	on, err := TracingEnabled()
	if err != nil || !on {
		return &Tracing{}, err
	}
	exp, err := newExporter(ctx)
	if err != nil {
		return &Tracing{}, fmt.Errorf("otlp trace exporter: %w", err)
	}
	res, err := newResource(ctx, serviceName, version)
	if err != nil {
		return &Tracing{}, err
	}
	tp := sdktrace.NewTracerProvider(sdktrace.WithBatcher(exp), sdktrace.WithResource(res))
	otel.SetErrorHandler(otel.ErrorHandlerFunc(func(err error) {
		log.L.Warn("otel_error", "error", err.Error())
	}))
	Install(tp)
	log.L.Info("tracing_started", "service", serviceName, "protocol", mustProtocol())
	return &Tracing{provider: tp}, nil
}

// Install makes tp the global tracer provider and installs the W3C
// propagators. Tests use it with an in-memory exporter.
func Install(tp trace.TracerProvider) {
	otel.SetTracerProvider(tp)
	otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator(
		propagation.TraceContext{}, propagation.Baggage{},
	))
}

func newExporter(ctx context.Context) (sdktrace.SpanExporter, error) {
	p, err := protocol()
	if err != nil {
		return nil, err
	}
	if p == protocolGRPC {
		return otlptracegrpc.New(ctx)
	}
	return otlptracehttp.New(ctx)
}

// newResource describes this process: the default service name and
// version, overridable from OTEL_SERVICE_NAME /
// OTEL_RESOURCE_ATTRIBUTES, plus the SDK and host attributes.
func newResource(ctx context.Context, serviceName, version string) (*resource.Resource, error) {
	res, err := resource.New(ctx,
		resource.WithAttributes(semconv.ServiceName(serviceName), semconv.ServiceVersion(version)),
		resource.WithFromEnv(),
		resource.WithTelemetrySDK(),
		resource.WithHost(),
	)
	if err != nil && res == nil {
		return nil, fmt.Errorf("otel resource: %w", err)
	}
	// A partial resource (e.g. no hostname) is still usable.
	return res, nil
}
