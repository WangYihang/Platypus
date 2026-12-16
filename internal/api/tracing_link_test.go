package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"

	"github.com/WangYihang/Platypus/internal/agent"
	pluginrt "github.com/WangYihang/Platypus/internal/agent/plugin"
	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/telemetry"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// TestTraceSpansServerAndAgentOverLink drives one HTTP request on the
// server through a real agent link (WebSocket + Noise + yamux, the
// production AgentLinkHandler and agent.ServeLink with the real
// plugin registry) and checks that the server's HTTP and agent.rpc
// spans and the agent's rpc.serve and plugin.call spans form one
// trace. Server and agent share the in-memory exporter here; in
// production each exports to its own OTLP endpoint and the backend
// joins them by trace id.
func TestTraceSpansServerAndAgentOverLink(t *testing.T) {
	exp := tracetest.NewInMemoryExporter()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSyncer(exp))
	t.Cleanup(func() { _ = tp.Shutdown(context.Background()) })
	telemetry.Install(tp)

	const agentID = "agent-traced"
	pki := mintAgentLinkPKI(t, agentID, "proj-1")
	svc := core.NewAgentLinkService()
	srv := pki.startLinkServer(t, pki.handler(svc))

	sess, err := link.Dial(dialCtx(t), pki.dialOptions(t, srv.URL))
	if err != nil {
		t.Fatalf("Dial: %v", err)
	}
	t.Cleanup(func() { _ = sess.Close() })
	if !waitRegistered(svc, agentID) {
		t.Fatal("agent not registered")
	}

	reg, err := pluginrt.New(pluginrt.Options{Paths: pluginrt.NewPaths(t.TempDir())})
	if err != nil {
		t.Fatalf("plugin registry: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go func() {
		_ = agent.ServeLink(ctx, sess, agent.AgentHandlerDeps{
			RPC: agent.AgentRPCHandlers{PluginCall: reg.Invoke},
		})
	}()

	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(TracingMiddleware())
	r.GET("/hosts/:id/call", func(c *gin.Context) {
		resp, err := core.CallAgentRPC(c.Request.Context(), svc, c.Param("id"), &v2pb.RpcRequest{
			Payload: &v2pb.RpcRequest_PluginCall{PluginCall: &v2pb.PluginCallRequest{PluginId: "sys-demo", Method: "ping"}},
		})
		if err != nil {
			c.String(http.StatusBadGateway, err.Error())
			return
		}
		c.String(http.StatusOK, resp.GetPluginCall().GetError())
	})
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/hosts/"+agentID+"/call", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("call = %d %s", rec.Code, rec.Body.String())
	}

	spans := waitSpans(t, exp, 4)
	byName := map[string]tracetest.SpanStub{}
	for _, s := range spans {
		byName[s.Name] = s
	}
	httpSpan, ok := byName["GET /hosts/:id/call"]
	if !ok {
		t.Fatalf("no HTTP span; got %v", spanNames(spans))
	}
	rpc := byName["agent.rpc plugin_call sys-demo/ping"]
	serve := byName["rpc.serve plugin_call"]
	plugin := byName["plugin.call sys-demo/ping"]
	want := httpSpan.SpanContext.TraceID()
	for name, s := range map[string]tracetest.SpanStub{"agent.rpc": rpc, "rpc.serve": serve, "plugin.call": plugin} {
		if s.SpanContext.TraceID() != want {
			t.Errorf("%s trace id = %s; want %s (spans: %v)", name, s.SpanContext.TraceID(), want, spanNames(spans))
		}
	}
	if rpc.SpanKind != trace.SpanKindClient || serve.SpanKind != trace.SpanKindServer {
		t.Errorf("kinds: agent.rpc=%v rpc.serve=%v", rpc.SpanKind, serve.SpanKind)
	}
	// The agent side is parented on the server's client span: the
	// context crossed the link in the stream header.
	if serve.Parent.SpanID() != rpc.SpanContext.SpanID() || !serve.Parent.IsRemote() {
		t.Errorf("rpc.serve parent = %v; want remote %v", serve.Parent.SpanID(), rpc.SpanContext.SpanID())
	}
	if plugin.Parent.SpanID() != serve.SpanContext.SpanID() {
		t.Errorf("plugin.call parent = %v; want rpc.serve %v", plugin.Parent.SpanID(), serve.SpanContext.SpanID())
	}
	if rpc.Parent.SpanID() != httpSpan.SpanContext.SpanID() {
		t.Errorf("agent.rpc parent = %v; want the HTTP span", rpc.Parent.SpanID())
	}
}

// waitSpans waits until exp holds at least n ended spans (the agent
// side ends its spans on its own goroutine).
func waitSpans(t *testing.T, exp *tracetest.InMemoryExporter, n int) tracetest.SpanStubs {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		spans := exp.GetSpans()
		if len(spans) >= n || time.Now().After(deadline) {
			return spans
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func spanNames(spans tracetest.SpanStubs) []string {
	out := make([]string, 0, len(spans))
	for _, s := range spans {
		out = append(out, s.Name)
	}
	return out
}
