package telemetry

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	collectortrace "go.opentelemetry.io/proto/otlp/collector/trace/v1"
	tracepb "go.opentelemetry.io/proto/otlp/trace/v1"
	"google.golang.org/grpc"
	"google.golang.org/protobuf/proto"
)

// receiver collects OTLP trace export requests.
type receiver struct {
	collectortrace.UnimplementedTraceServiceServer
	mu      sync.Mutex
	reqs    []*collectortrace.ExportTraceServiceRequest
	headers []http.Header
}

func (r *receiver) add(req *collectortrace.ExportTraceServiceRequest, h http.Header) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.reqs = append(r.reqs, req)
	r.headers = append(r.headers, h)
}

func (r *receiver) Export(_ context.Context, req *collectortrace.ExportTraceServiceRequest) (*collectortrace.ExportTraceServiceResponse, error) {
	r.add(req, nil)
	return &collectortrace.ExportTraceServiceResponse{}, nil
}

func (r *receiver) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	body, _ := io.ReadAll(req.Body)
	var msg collectortrace.ExportTraceServiceRequest
	if req.URL.Path != "/v1/traces" || proto.Unmarshal(body, &msg) != nil {
		http.Error(w, "bad export", http.StatusBadRequest)
		return
	}
	r.add(&msg, req.Header.Clone())
	out, _ := proto.Marshal(&collectortrace.ExportTraceServiceResponse{})
	w.Header().Set("Content-Type", "application/x-protobuf")
	_, _ = w.Write(out)
}

// spans flattens the received spans with their resource's
// service.name / service.version.
func (r *receiver) spans() (names []string, service, version string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, req := range r.reqs {
		for _, rs := range req.GetResourceSpans() {
			for _, kv := range rs.GetResource().GetAttributes() {
				switch kv.GetKey() {
				case "service.name":
					service = kv.GetValue().GetStringValue()
				case "service.version":
					version = kv.GetValue().GetStringValue()
				}
			}
			names = append(names, spanNamesOf(rs.GetScopeSpans())...)
		}
	}
	return names, service, version
}

func spanNamesOf(scopes []*tracepb.ScopeSpans) []string {
	var out []string
	for _, ss := range scopes {
		for _, s := range ss.GetSpans() {
			out = append(out, s.GetName())
		}
	}
	return out
}

// exportOneSpan sets tracing up from the current environment, ends
// one span and flushes.
func exportOneSpan(t *testing.T) {
	t.Helper()
	tr, err := SetupTracing(context.Background(), ServiceAgent, "v9.9.9")
	if err != nil || !tr.Enabled() {
		t.Fatalf("SetupTracing = %v, enabled %v", err, tr.Enabled())
	}
	_, span := Tracer().Start(context.Background(), "export-probe")
	span.End()
	if err := tr.Shutdown(context.Background()); err != nil {
		t.Fatalf("Shutdown: %v", err)
	}
}

func checkReceived(t *testing.T, r *receiver) {
	t.Helper()
	names, service, version := r.spans()
	if len(names) != 1 || names[0] != "export-probe" {
		t.Errorf("received spans %v; want [export-probe]", names)
	}
	if service != "platypus-agent-under-test" || version != "v9.9.9" {
		t.Errorf("resource service.name=%q service.version=%q", service, version)
	}
}

// A real OTLP/HTTP export: endpoint, headers and service name come
// from the standard variables.
func TestOTLPHTTPExport(t *testing.T) {
	clearOTelEnv(t)
	r := &receiver{}
	srv := httptest.NewServer(r)
	t.Cleanup(srv.Close)
	t.Setenv(EnvEndpoint, srv.URL)
	t.Setenv("OTEL_EXPORTER_OTLP_HEADERS", "x-scope-orgid=tenant-a")
	t.Setenv("OTEL_SERVICE_NAME", "platypus-agent-under-test")

	exportOneSpan(t)
	checkReceived(t, r)
	if len(r.headers) == 0 || r.headers[0].Get("X-Scope-Orgid") != "tenant-a" {
		t.Errorf("OTEL_EXPORTER_OTLP_HEADERS not sent: %v", r.headers)
	}
}

// A real OTLP/gRPC export.
func TestOTLPGRPCExport(t *testing.T) {
	clearOTelEnv(t)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	r := &receiver{}
	gs := grpc.NewServer()
	collectortrace.RegisterTraceServiceServer(gs, r)
	go func() { _ = gs.Serve(ln) }()
	t.Cleanup(gs.Stop)
	t.Setenv(EnvEndpoint, "http://"+ln.Addr().String())
	t.Setenv(EnvProtocol, "grpc")
	t.Setenv("OTEL_SERVICE_NAME", "platypus-agent-under-test")

	exportOneSpan(t)
	checkReceived(t, r)
}
