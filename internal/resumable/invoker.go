package resumable

import (
	"context"
	"errors"
	"fmt"

	"google.golang.org/protobuf/encoding/protojson"

	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/inventory"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// Segment is one invocation the runner asks an Invoker to perform.
type Segment struct {
	JobID    string
	AgentID  string
	PluginID string
	Method   string
	// Request is the stored operator request (a JSON object, never
	// carrying a continuation).
	Request []byte
	// Token is the continuation token of the previous segment; "" for
	// the first segment of a round.
	Token string
}

// SegmentResult is what one segment returned.
type SegmentResult struct {
	// Result is the cumulative result so far, stored verbatim as the
	// job's latest result.
	Result []byte
	// Continuation is nil (or has an empty token) when the job is done.
	Continuation *Continuation
}

// ErrAgentOffline means the agent has no live link. The runner pauses
// the job and retries from the same token once the agent is back.
var ErrAgentOffline = errors.New("resumable: agent offline")

// PluginError is a non-retryable failure reported by the plugin (or
// the agent framework on its behalf). The runner fails the job.
type PluginError struct{ Msg string }

func (e *PluginError) Error() string { return e.Msg }

// Invoker performs one segment. Errors are classified as
// ErrAgentOffline (pause, wait for the agent), *PluginError (fail the
// job) or anything else (transient: retry with backoff, fail after
// Config.MaxConsecutiveFailures).
type Invoker interface {
	InvokeSegment(ctx context.Context, seg Segment) (*SegmentResult, error)
}

// RequestValidator is optionally implemented by an Invoker to reject a
// request at start time instead of failing the first segment.
type RequestValidator interface {
	ValidateRequest(pluginID, method string, req []byte) error
}

// Presence reports whether an agent currently has a live link. Used to
// avoid dialling offline agents on every tick.
type Presence interface {
	Online(agentID string) bool
}

// TypedAdapter maps a (plugin, method) pair onto a typed RPC arm
// instead of the generic plugin_call arm, so typed handlers such as
// ConfigAudit can opt into the protocol through optional proto fields.
type TypedAdapter interface {
	// BuildRequest turns the stored JSON request plus the continuation
	// token into the RPC request. It is also used to validate requests.
	BuildRequest(req []byte, token string) (*v2pb.RpcRequest, error)
	// ParseResponse extracts the cumulative result and the
	// continuation from the agent's response.
	ParseResponse(resp *v2pb.RpcResponse) (*SegmentResult, error)
}

// AdapterKey identifies a TypedAdapter.
type AdapterKey struct{ PluginID, Method string }

// RPCInvoker is the production Invoker: it dials the agent through the
// AgentLinkService. Pairs registered in Typed use their adapter; every
// other pair goes through RpcRequest.plugin_call with the continuation
// injected into the JSON payload.
type RPCInvoker struct {
	Svc   *core.AgentLinkService
	Typed map[AdapterKey]TypedAdapter
}

// NewRPCInvoker returns an RPCInvoker with the built-in typed adapters
// (currently ConfigAudit) registered.
func NewRPCInvoker(svc *core.AgentLinkService) *RPCInvoker {
	return &RPCInvoker{
		Svc: svc,
		Typed: map[AdapterKey]TypedAdapter{
			{PluginID: ConfigAuditPluginID, Method: ConfigAuditMethod}: ConfigAuditAdapter{},
		},
	}
}

// Online implements Presence.
func (i *RPCInvoker) Online(agentID string) bool {
	if i.Svc == nil {
		return false
	}
	_, ok := i.Svc.Get(agentID)
	return ok
}

// ValidateRequest implements RequestValidator.
func (i *RPCInvoker) ValidateRequest(pluginID, method string, req []byte) error {
	if a, ok := i.Typed[AdapterKey{pluginID, method}]; ok {
		_, err := a.BuildRequest(req, "")
		return err
	}
	_, err := NormalizeRequest(req)
	return err
}

// InvokeSegment implements Invoker.
func (i *RPCInvoker) InvokeSegment(ctx context.Context, seg Segment) (*SegmentResult, error) {
	adapter, typed := i.Typed[AdapterKey{seg.PluginID, seg.Method}]
	var rpc *v2pb.RpcRequest
	if typed {
		r, err := adapter.BuildRequest(seg.Request, seg.Token)
		if err != nil {
			return nil, &PluginError{Msg: err.Error()}
		}
		rpc = r
	} else {
		payload, err := WithToken(seg.Request, seg.Token)
		if err != nil {
			return nil, &PluginError{Msg: err.Error()}
		}
		rpc = &v2pb.RpcRequest{Payload: &v2pb.RpcRequest_PluginCall{PluginCall: &v2pb.PluginCallRequest{
			PluginId: seg.PluginID, Method: seg.Method, Payload: payload,
		}}}
	}
	resp, err := core.CallAgentRPC(ctx, i.Svc, seg.AgentID, rpc)
	if err != nil {
		var nc *core.ErrAgentNotConnected
		if errors.As(err, &nc) {
			return nil, ErrAgentOffline
		}
		return nil, err
	}
	if resp == nil {
		return nil, errors.New("resumable: empty rpc response")
	}
	if resp.GetError() != "" {
		return nil, &PluginError{Msg: resp.GetError()}
	}
	if typed {
		return adapter.ParseResponse(resp)
	}
	return parsePluginCallResponse(resp)
}

func parsePluginCallResponse(resp *v2pb.RpcResponse) (*SegmentResult, error) {
	pc := resp.GetPluginCall()
	if pc == nil {
		return nil, &PluginError{Msg: "unexpected_response_type"}
	}
	if pc.GetError() != "" {
		return nil, &PluginError{Msg: pc.GetError()}
	}
	cont, err := ParseContinuation(pc.GetPayload())
	if err != nil {
		return nil, &PluginError{Msg: err.Error()}
	}
	return &SegmentResult{Result: pc.GetPayload(), Continuation: cont}, nil
}

// --- ConfigAudit typed adapter ---

// ConfigAuditPluginID / ConfigAuditMethod identify the sys-config-audit
// plugin's audit entry point, the first consumer of the protocol (#405).
const (
	ConfigAuditPluginID = "com.platypus.sys-config-audit"
	ConfigAuditMethod   = "config_audit"
)

// resultMarshal emits snake_case keys, the same spelling the REST
// API and the plugins use.
var resultMarshal = protojson.MarshalOptions{UseProtoNames: true}

// ConfigAuditAdapter routes config_audit segments through the typed
// RpcRequest.config_audit arm. The stored request is the protojson
// form of ConfigAuditRequest (e.g. {"auditor_ids": ["shell.history"]});
// the continuation rides in ConfigAuditRequest.continuation and comes
// back in ConfigAuditResponse.continuation. The agent bridge already
// round-trips both through protojson, so no agent change is needed.
type ConfigAuditAdapter struct{}

// MaskConfigAudit masks the secrets in what an audit found. The plugin does
// that on the host; earlier versions of it left some command lines as they
// were.
func MaskConfigAudit(ca *v2pb.ConfigAuditResponse) {
	red := inventory.NewRedactor(inventory.StrictPolicy(nil), true)
	for _, l := range ca.GetLeaks() {
		l.Match, l.Location = red.Command(l.GetMatch()), red.Command(l.GetLocation())
	}
}

// BuildRequest implements TypedAdapter.
func (ConfigAuditAdapter) BuildRequest(req []byte, token string) (*v2pb.RpcRequest, error) {
	var ca v2pb.ConfigAuditRequest
	if len(req) > 0 {
		if err := protojson.Unmarshal(req, &ca); err != nil {
			return nil, fmt.Errorf("config_audit request: %w", err)
		}
	}
	// Always set (even with an empty token on the first segment): its
	// presence tells the plugin the server drives continuation, so it
	// may stop early. One-shot callers leave it unset.
	ca.Continuation = &v2pb.PluginContinuation{Token: token}
	return &v2pb.RpcRequest{Payload: &v2pb.RpcRequest_ConfigAudit{ConfigAudit: &ca}}, nil
}

// ParseResponse implements TypedAdapter.
func (ConfigAuditAdapter) ParseResponse(resp *v2pb.RpcResponse) (*SegmentResult, error) {
	ca := resp.GetConfigAudit()
	if ca == nil {
		return nil, &PluginError{Msg: "agent returned empty audit response"}
	}
	// A bridge-level failure (plugin not installed, bad JSON) comes
	// back as an error with nothing else; an auditor-level error
	// travels alongside results and is kept in the result.
	if ca.GetError() != "" && len(ca.GetAuditors()) == 0 && len(ca.GetLeaks()) == 0 && ca.GetContinuation() == nil {
		return nil, &PluginError{Msg: ca.GetError()}
	}
	MaskConfigAudit(ca)
	b, err := resultMarshal.Marshal(ca)
	if err != nil {
		return nil, fmt.Errorf("config_audit: marshal result: %w", err)
	}
	return &SegmentResult{Result: b, Continuation: fromProto(ca.GetContinuation())}, nil
}

func fromProto(c *v2pb.PluginContinuation) *Continuation {
	if c == nil {
		return nil
	}
	out := &Continuation{Token: c.GetToken()}
	if p := c.GetProgress(); p != nil {
		out.Progress = &Progress{Done: p.GetDone(), Total: p.GetTotal(), Note: p.GetNote()}
	}
	return out
}
