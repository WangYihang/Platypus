package plugin

import (
	"context"
	"errors"
	"strings"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"

	"github.com/WangYihang/Platypus/internal/agent"
	"github.com/WangYihang/Platypus/internal/agent/lookonly"
	"github.com/WangYihang/Platypus/internal/pluginbundle"
	"github.com/WangYihang/Platypus/internal/telemetry"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// Invoke calls a method of a plugin, for AgentRPCHandlers.PluginCall. Calls
// may run at the same time: each takes an instance from the pool (pool.go) and
// waits only when all are busy.
func (r *Registry) Invoke(ctx context.Context, req *v2pb.PluginCallRequest) *v2pb.PluginCallResponse {
	ctx, span := telemetry.Tracer().Start(ctx, "plugin.call "+req.GetPluginId()+"/"+req.GetMethod(),
		trace.WithAttributes(
			attribute.String("platypus.plugin_id", req.GetPluginId()),
			attribute.String("platypus.plugin_method", req.GetMethod()),
			attribute.Int("platypus.plugin_request_bytes", len(req.GetPayload())),
		))
	defer span.End()
	resp := r.invoke(ctx, req)
	if resp.GetError() != "" {
		span.SetStatus(codes.Error, resp.GetError())
	}
	return resp
}

func (r *Registry) invoke(ctx context.Context, req *v2pb.PluginCallRequest) *v2pb.PluginCallResponse {
	start := time.Now()
	r.mu.RLock()
	l, ok := r.plugins[req.GetPluginId()]
	r.mu.RUnlock()

	resp := &v2pb.PluginCallResponse{}
	if !ok {
		resp.Error = "plugin_not_installed: " + req.GetPluginId()
		r.audit(req, resp, start, "")
		return resp
	}
	if !l.entry.Enabled {
		resp.Error = "plugin_disabled"
		r.audit(req, resp, start, "")
		return resp
	}
	if !exportDeclared(l.manifest, req.GetMethod()) {
		resp.Error = "method_not_declared: " + req.GetMethod()
		r.audit(req, resp, start, "")
		return resp
	}
	// On a look-only host, refuse a plugin older than the version its commands
	// were audited against (lookonly.versionFloors): its methods may run
	// commands the gate does not expect.
	if lookonly.Active() {
		if reason := lookonly.VersionFloorRefusal(req.GetPluginId(), l.manifest.Version); reason != "" {
			resp.Error = reason
			r.audit(req, resp, start, "")
			return resp
		}
	}

	cctx := ctx
	if req.GetTimeoutMs() > 0 {
		var cancel context.CancelFunc
		cctx, cancel = context.WithTimeout(ctx, time.Duration(req.GetTimeoutMs())*time.Millisecond)
		defer cancel()
	}

	corr := agent.CorrelationIDFromContext(ctx)
	var out []byte
	err := l.pool.do(cctx, func(inst *instance) error {
		inst.pctx.setCorrelationID(corr)
		inst.pctx.setMethod(req.GetMethod())
		var err error
		out, err = inst.call(cctx, req.GetMethod(), req.GetPayload())
		return err
	})
	if r.replaced(l, err) {
		return r.invoke(ctx, req)
	}
	if err != nil {
		resp.Error = callError(err)
		r.audit(req, resp, start, corr)
		return resp
	}
	resp.Payload = out
	compressPayload(req, resp)
	r.audit(req, resp, start, corr)
	return resp
}

// replaced reports whether a call did not begin because l gave way to another
// copy of the plugin, with new settings or of another version: the caller
// starts again with that one.
func (r *Registry) replaced(l *loaded, err error) bool {
	if !errors.Is(err, errPoolClosed) {
		return false
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	now := r.plugins[l.entry.ID]
	return now != nil && now != l
}

// audit composes the per-call AuditRecord and hands it to the
// configured Auditor. Centralised so every Invoke success / failure
// path emits the same shape.
func (r *Registry) audit(req *v2pb.PluginCallRequest, resp *v2pb.PluginCallResponse, start time.Time, corr string) {
	r.mu.RLock()
	l, ok := r.plugins[req.GetPluginId()]
	r.mu.RUnlock()
	rec := AuditRecord{
		PluginID:      req.GetPluginId(),
		Method:        req.GetMethod(),
		CorrelationID: corr,
		ElapsedMS:     time.Since(start).Milliseconds(),
		Error:         resp.GetError(),
	}
	if ok {
		rec.GrantedCapabilities = l.entry.GrantedCapabilities
	}
	r.auditor(rec)
}

// exportDeclared returns true when manifest.rpc[].name == method.
// Plugins MUST list every export they intend to be called from the
// server, even if the wasm binary technically exports more — this is
// part of the install-time disclosure ("here are the methods this
// plugin will respond to").
func exportDeclared(m *pluginbundle.Manifest, method string) bool {
	for _, r := range m.RPC {
		if r.Name == method {
			return true
		}
	}
	return false
}

// callError renders a pool / call failure for PluginCallResponse.error:
// "instantiate: ..." when no instance could be had, "call: ..." when
// the wasm call failed.
func callError(err error) string {
	if msg := err.Error(); strings.HasPrefix(msg, "instantiate: ") {
		return msg
	}
	return "call: " + err.Error()
}

// callWasm runs one wasm export inside the plugin's per-call scope:
// directory streams the call opens (host_fs_listdir_page with order
// "fs") are closed when it ends, however it ends (return, error,
// timeout, panic). Every dispatcher calls wasm through here.
func callWasm(ctx context.Context, pctx *pluginCtx, call func(context.Context) ([]byte, error)) ([]byte, error) {
	defer pctx.beginCall()()
	return call(ctx)
}
