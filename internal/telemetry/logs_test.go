package telemetry

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"go.opentelemetry.io/otel/attribute"
	otellog "go.opentelemetry.io/otel/log"
	sdklog "go.opentelemetry.io/otel/sdk/log"
)

var logsEnv = []string{EnvSDKDisabled, EnvLogsExporter, EnvEndpoint, EnvLogsEndpoint, EnvProtocol, EnvLogsProtocol}

func clearLogsEnv(t *testing.T) {
	t.Helper()
	for _, k := range logsEnv {
		t.Setenv(k, "")
	}
}

func TestLogsEnabled(t *testing.T) {
	cases := []struct {
		name string
		env  map[string]string
		on   bool
		err  bool
	}{
		{"off by default", nil, false, false},
		{"exporter otlp", map[string]string{EnvLogsExporter: "otlp"}, true, false},
		{"general endpoint", map[string]string{EnvEndpoint: "http://c:4318"}, true, false},
		{"logs endpoint", map[string]string{EnvLogsEndpoint: "http://c:4318/v1/logs"}, true, false},
		{"exporter none wins", map[string]string{EnvLogsExporter: "none", EnvEndpoint: "http://c:4318"}, false, false},
		{"sdk disabled", map[string]string{EnvSDKDisabled: "true", EnvLogsExporter: "otlp"}, false, false},
		{"unsupported exporter", map[string]string{EnvLogsExporter: "console"}, false, true},
		{"bad protocol", map[string]string{EnvLogsExporter: "otlp", EnvLogsProtocol: "http/json"}, false, true},
		{"grpc", map[string]string{EnvLogsExporter: "otlp", EnvProtocol: "grpc"}, true, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			clearLogsEnv(t)
			for k, v := range c.env {
				t.Setenv(k, v)
			}
			on, err := LogsEnabled()
			if on != c.on || (err != nil) != c.err {
				t.Fatalf("LogsEnabled = %v, %v", on, err)
			}
			if c.err && !errors.Is(err, ErrInvalidEnv) {
				t.Errorf("error %v is not ErrInvalidEnv", err)
			}
		})
	}
}

func TestSetupLogExportOff(t *testing.T) {
	clearLogsEnv(t)
	exp, err := SetupLogExport(context.Background(), ServiceServer, "test")
	if err != nil || exp.Enabled() || exp.Handler() != nil {
		t.Fatalf("export on without settings: %v %v", exp.Enabled(), err)
	}
	if err := exp.Shutdown(context.Background()); err != nil {
		t.Error(err)
	}
}

// memExporter keeps exported records.
type memExporter struct {
	mu   sync.Mutex
	recs []sdklog.Record
}

func (m *memExporter) Export(_ context.Context, recs []sdklog.Record) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, r := range recs {
		m.recs = append(m.recs, r.Clone())
	}
	return nil
}
func (m *memExporter) Shutdown(context.Context) error   { return nil }
func (m *memExporter) ForceFlush(context.Context) error { return nil }

func TestOTelHandlerConvertsRecords(t *testing.T) {
	exp := &memExporter{}
	lp := sdklog.NewLoggerProvider(sdklog.WithProcessor(sdklog.NewSimpleProcessor(exp)))
	logger := slog.New(NewOTelHandler(lp.Logger("test"))).With("project", "p1").WithGroup("g")
	logger.Warn("disk full", "n", 3, "attrs", map[string]string{"k": "v"})

	if len(exp.recs) != 1 {
		t.Fatalf("%d records exported", len(exp.recs))
	}
	r := exp.recs[0]
	if r.Body().AsString() != "disk full" || r.Severity() != otellog.SeverityWarn || r.SeverityText() != "warn" {
		t.Errorf("body/severity = %q %v %q", r.Body().AsString(), r.Severity(), r.SeverityText())
	}
	got := map[string]attribute.Value{}
	r.WalkAttributes(func(kv attribute.KeyValue) bool {
		got[string(kv.Key)] = kv.Value
		return true
	})
	if got["project"].AsString() != "p1" || got["g.n"].AsInt64() != 3 {
		t.Errorf("attributes = %v", got)
	}
	if got["g.attrs"].Type() != attribute.MAP {
		t.Errorf("map attribute type %v", got["g.attrs"].Type())
	}
}

// With OTEL_LOGS_EXPORTER=otlp the exporter posts to the collector.
func TestLogExportPostsOTLP(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/logs" {
			hits.Add(1)
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	clearLogsEnv(t)
	t.Setenv(EnvLogsExporter, "otlp")
	t.Setenv(EnvEndpoint, srv.URL)
	exp, err := SetupLogExport(context.Background(), ServiceServer, "test")
	if err != nil || !exp.Enabled() {
		t.Fatalf("setup: %v", err)
	}
	slog.New(exp.Handler()).Error("forwarded", "source", "agent")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := exp.Shutdown(ctx); err != nil {
		t.Fatal(err)
	}
	if hits.Load() == 0 {
		t.Fatal("no OTLP log export reached the collector")
	}
}
