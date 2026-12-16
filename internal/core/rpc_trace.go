package core

import (
	"context"
	"errors"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"

	"github.com/WangYihang/Platypus/internal/telemetry"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// errAgentOffline marks the RPC span of a call to an agent with no
// live link.
var errAgentOffline = errors.New("agent offline")

// startRPCSpan opens the client span of one agent RPC. Plugin calls
// are named after the plugin and method so a trace reads
// "agent.rpc plugin_call sys-files-read/list_dir"; the agent's
// rpc.serve and plugin.call spans become its children through the
// trace context link.CallRPC stamps on the stream header.
func startRPCSpan(ctx context.Context, agentID, method string, req *v2pb.RpcRequest) (context.Context, trace.Span) {
	name := "agent.rpc " + method
	attrs := []attribute.KeyValue{
		attribute.String("rpc.system", "platypus"),
		attribute.String("rpc.method", method),
		attribute.String("platypus.agent_id", agentID),
	}
	if pc := req.GetPluginCall(); pc != nil {
		name = "agent.rpc plugin_call " + pc.GetPluginId() + "/" + pc.GetMethod()
		attrs = append(attrs,
			attribute.String("platypus.plugin_id", pc.GetPluginId()),
			attribute.String("platypus.plugin_method", pc.GetMethod()),
		)
	}
	return telemetry.Tracer().Start(ctx, name,
		trace.WithSpanKind(trace.SpanKindClient), trace.WithAttributes(attrs...))
}

// endRPCSpan records the RPC outcome (result is the metrics label)
// on span; the caller ends it.
func endRPCSpan(span trace.Span, result string, resp *v2pb.RpcResponse, err error) {
	span.SetAttributes(attribute.String("platypus.rpc.result", result))
	switch {
	case err != nil:
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
	case resp.GetError() != "":
		span.SetStatus(codes.Error, resp.GetError())
	case resp.GetPluginCall().GetError() != "":
		span.SetStatus(codes.Error, resp.GetPluginCall().GetError())
	}
}
