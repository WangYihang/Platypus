package agent

import (
	"context"
	"io"
	"testing"
	"time"

	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/telemetry"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// With tracing on at the agent: an RPC from a server that sent no
// trace context still works and starts its own trace; a non-RPC
// stream joins the server's trace as agent.stream only when the
// header carried one.
func TestServeLinkSpans(t *testing.T) {
	exp := tracetest.NewInMemoryExporter()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSyncer(exp))
	prevTP, prevProp := otel.GetTracerProvider(), otel.GetTextMapPropagator()
	t.Cleanup(func() {
		otel.SetTracerProvider(prevTP)
		otel.SetTextMapPropagator(prevProp)
		_ = tp.Shutdown(context.Background())
	})
	telemetry.Install(tp)

	serverSess, agentSess := pairedAgentSessions(t)
	streams := make(chan struct{}, 2)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go func() {
		_ = ServeLink(ctx, agentSess, AgentHandlerDeps{
			RPC: AgentRPCHandlers{Stat: func(context.Context, *v2pb.StatRequest) *v2pb.StatResponse {
				return &v2pb.StatResponse{}
			}},
			PluginStream: func(_ context.Context, typ v2pb.StreamType, _ io.ReadWriteCloser, _ []byte) (bool, error) {
				if typ != v2pb.StreamType_STREAM_TYPE_FILE_SCAN {
					return false, nil
				}
				streams <- struct{}{}
				return true, nil
			},
		})
	}()

	// An RPC opened without trace context (server tracing off).
	callCtx, callCancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer callCancel()
	if _, err := link.CallRPC(callCtx, serverSess, &v2pb.RpcRequest{
		Payload: &v2pb.RpcRequest_Stat{Stat: &v2pb.StatRequest{Path: "/"}},
	}, "c1"); err != nil {
		t.Fatalf("CallRPC without trace context: %v", err)
	}

	// Two plugin streams: one untraced, one inside a server span.
	openStream := func(ctx context.Context) {
		s, err := serverSess.OpenContext(ctx, v2pb.StreamType_STREAM_TYPE_FILE_SCAN, nil, "c2")
		if err != nil {
			t.Fatal(err)
		}
		<-streams
		_ = s.Close()
	}
	openStream(context.Background())
	sctx, parent := tp.Tracer("server").Start(context.Background(), "server-op")
	openStream(sctx)
	parent.End()

	deadline := time.Now().Add(2 * time.Second)
	var serve, stream []tracetest.SpanStub
	for time.Now().Before(deadline) {
		serve, stream = nil, nil
		for _, s := range exp.GetSpans() {
			switch s.Name {
			case "rpc.serve stat":
				serve = append(serve, s)
			case "agent.stream STREAM_TYPE_FILE_SCAN":
				stream = append(stream, s)
			}
		}
		if len(serve) == 1 && len(stream) == 1 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if len(serve) != 1 || serve[0].Parent.IsValid() {
		t.Errorf("rpc.serve spans = %+v; want one root span", serve)
	}
	if len(stream) != 1 || stream[0].Parent.SpanID() != parent.SpanContext().SpanID() {
		t.Errorf("agent.stream spans = %d; want one, child of the server span", len(stream))
	}
}
