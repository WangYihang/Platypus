package telemetry

import (
	"context"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"testing"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
)

// otelEnv lists every variable that can switch tracing on.
var otelEnv = []string{
	EnvSDKDisabled, EnvTracesExporter, EnvEndpoint, EnvTracesEndpoint,
	EnvProtocol, EnvTracesProtocol, EnvTracesSampler,
}

func clearOTelEnv(t *testing.T) {
	t.Helper()
	for _, k := range otelEnv {
		t.Setenv(k, "")
	}
}

// settledGoroutines samples the goroutine count after letting
// short-lived goroutines exit.
func settledGoroutines() int {
	n := runtime.NumGoroutine()
	for range 20 {
		time.Sleep(10 * time.Millisecond)
		m := runtime.NumGoroutine()
		if m == n {
			break
		}
		n = m
	}
	return n
}

// childEnv marks the re-executed test process.
const childEnv = "PLATYPUS_TELEMETRY_OFF_CHILD"

// With no OTEL_* settings, tracing changes no global state, starts no
// exporter and no goroutine, and spans are non-recording no-ops. The
// checks run in a fresh test process so no other test's provider is
// installed.
func TestTracingOffByDefault(t *testing.T) {
	if os.Getenv(childEnv) == "1" {
		checkTracingOff(t)
		return
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestTracingOffByDefault$", "-test.count=1", "-test.v")
	cmd.Env = append(os.Environ(), childEnv+"=1")
	for _, k := range otelEnv {
		cmd.Env = append(cmd.Env, k+"=")
	}
	out, err := cmd.CombinedOutput()
	if err != nil || !strings.Contains(string(out), "--- PASS: TestTracingOffByDefault") {
		t.Fatalf("child test failed: %v\n%s", err, out)
	}
}

func checkTracingOff(t *testing.T) {
	before := settledGoroutines()
	tp := otel.GetTracerProvider()

	tr, err := SetupTracing(context.Background(), ServiceServer, "test")
	if err != nil {
		t.Fatal(err)
	}
	if tr.Enabled() || tr.provider != nil {
		t.Fatal("tracing enabled (a provider and exporter built) without any OTEL_* setting")
	}
	if otel.GetTracerProvider() != tp {
		t.Error("SetupTracing changed the global provider while off")
	}
	if _, ok := otel.GetTracerProvider().(*sdktrace.TracerProvider); ok {
		t.Error("global provider is an SDK provider; want the OpenTelemetry no-op default")
	}
	_, span := Tracer().Start(context.Background(), "probe")
	if span.IsRecording() || span.SpanContext().IsValid() {
		t.Error("span is recording / valid with tracing off")
	}
	span.End()
	carrier := propagation.MapCarrier{}
	otel.GetTextMapPropagator().Inject(context.Background(), carrier)
	if len(carrier) != 0 {
		t.Errorf("propagator injected %v with tracing off", carrier)
	}
	if err := tr.Shutdown(context.Background()); err != nil {
		t.Errorf("Shutdown of disabled tracing: %v", err)
	}
	if after := settledGoroutines(); after > before {
		t.Errorf("goroutines %d -> %d with tracing off", before, after)
	}
}

// The zero Profiling starts nothing.
func TestProfilingOffByDefault(t *testing.T) {
	before := settledGoroutines()
	stop, err := StartProfiling(Profiling{Service: ServiceAgent, Version: "test"})
	if err != nil {
		t.Fatal(err)
	}
	if runtime.SetMutexProfileFraction(-1) != 0 {
		t.Error("mutex profiling turned on while the push is off")
	}
	if err := stop(); err != nil {
		t.Fatal(err)
	}
	if after := settledGoroutines(); after > before {
		t.Errorf("goroutines %d -> %d with profiling off", before, after)
	}
}

func TestTracingEnabledFromEnv(t *testing.T) {
	cases := []struct {
		name    string
		env     map[string]string
		on      bool
		wantErr bool
	}{
		{"nothing set", nil, false, false},
		{"endpoint", map[string]string{EnvEndpoint: "http://collector:4318"}, true, false},
		{"traces endpoint", map[string]string{EnvTracesEndpoint: "http://collector:4318/v1/traces"}, true, false},
		{"exporter otlp", map[string]string{EnvTracesExporter: "otlp"}, true, false},
		{"exporter none wins", map[string]string{EnvTracesExporter: "none", EnvEndpoint: "http://c:4318"}, false, false},
		{"sdk disabled wins", map[string]string{EnvSDKDisabled: "true", EnvEndpoint: "http://c:4318"}, false, false},
		{"grpc", map[string]string{EnvEndpoint: "http://c:4317", EnvProtocol: "grpc"}, true, false},
		{"traces protocol overrides", map[string]string{EnvEndpoint: "http://c:4317", EnvProtocol: "bogus", EnvTracesProtocol: "grpc"}, true, false},
		{"sampler", map[string]string{EnvEndpoint: "http://c:4318", EnvTracesSampler: "parentbased_traceidratio"}, true, false},
		{"unsupported exporter", map[string]string{EnvTracesExporter: "zipkin"}, false, true},
		{"http/json unsupported", map[string]string{EnvEndpoint: "http://c:4318", EnvProtocol: "http/json"}, false, true},
		{"bad sampler", map[string]string{EnvEndpoint: "http://c:4318", EnvTracesSampler: "sometimes"}, false, true},
		{"off ignores bad protocol", map[string]string{EnvProtocol: "bogus"}, false, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			clearOTelEnv(t)
			for k, v := range c.env {
				t.Setenv(k, v)
			}
			on, err := TracingEnabled()
			if (err != nil) != c.wantErr || on != c.on {
				t.Errorf("TracingEnabled() = %v, %v; want %v, err=%v", on, err, c.on, c.wantErr)
			}
		})
	}
}

func TestProfilingValidate(t *testing.T) {
	base := Profiling{URLSetting: "--pyroscope-url", UserSetting: "--pyroscope-user", AuthSetting: "--pyroscope-password"}
	with := func(f func(*Profiling)) Profiling { p := base; f(&p); return p }
	cases := map[string]struct {
		p       Profiling
		wantErr bool
	}{
		"off":               {base, false},
		"url":               {with(func(p *Profiling) { p.URL = "http://pyroscope:4040" }), false},
		"https + auth":      {with(func(p *Profiling) { p.URL = "https://p.example"; p.User, p.Password = "u", "pw" }), false},
		"tenant":            {with(func(p *Profiling) { p.URL = "http://p:4040"; p.Tenant = "t1" }), false},
		"bad scheme":        {with(func(p *Profiling) { p.URL = "ftp://p" }), true},
		"no host":           {with(func(p *Profiling) { p.URL = "http://" }), true},
		"creds in url":      {with(func(p *Profiling) { p.URL = "http://u:pw@p:4040" }), true},
		"user only":         {with(func(p *Profiling) { p.URL = "http://p:4040"; p.User = "u" }), true},
		"password only":     {with(func(p *Profiling) { p.URL = "http://p:4040"; p.Password = "pw" }), true},
		"creds without url": {with(func(p *Profiling) { p.User, p.Password = "u", "pw" }), true},
	}
	for name, c := range cases {
		if err := c.p.Validate(); (err != nil) != c.wantErr {
			t.Errorf("%s: Validate() = %v; wantErr %v", name, err, c.wantErr)
		}
	}
}
