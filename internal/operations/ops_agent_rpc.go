package operations

import (
	"context"
	"errors"
	"time"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// Live agent RPCs beyond files and exec: one host's system info, and
// the bulk fan-outs (exec, sysinfo, plugin call) over a list of agents
// of one project.

// SysInfoRequest asks a host's agent for its live system info.
type SysInfoRequest struct {
	HostTarget
}

func (r *SysInfoRequest) scope() Scope { return Scope{Host: &r.HostTarget} }

// SysInfoResult is the agent's reply as it sent it.
type SysInfoResult struct {
	Raw *v2pb.SysInfoResponse `json:"-"`
}

// MaxBulkAgents caps the agents one bulk call (RPC fan-out or upgrade
// batch) may name, for every origin.
const MaxBulkAgents = 500

// BulkRequest names the agents of one project a bulk RPC goes to.
// They are authorized in order: every one must belong to Project.
type BulkRequest struct {
	Project string   `json:"project"`
	Agents  []string `json:"agent_ids"`
	// MaxConcurrency caps the calls in flight (0: the fan-out default).
	MaxConcurrency int `json:"max_concurrency,omitempty"`
	// Selector is how the caller chose the agents, such as
	// "tag:env=prod,tag:role=db". It is recorded in the activity log
	// only: the call goes to Agents, never to what Selector matches now.
	Selector string `json:"selector,omitempty"`
}

func (r *BulkRequest) scope() Scope {
	return Scope{Project: r.Project, Agents: r.Agents, Bulk: true}
}

// BulkSysInfoRequest asks every agent for its system info.
type BulkSysInfoRequest struct {
	BulkRequest
}

// BulkPluginCallRequest calls one plugin method on every agent.
type BulkPluginCallRequest struct {
	BulkRequest
	PluginID  string `json:"plugin_id"`
	Method    string `json:"method"`
	Payload   []byte `json:"payload,omitempty"`
	TimeoutMs uint32 `json:"timeout_ms,omitempty"`
}

// pluginRef is the call r makes; nil while it does not name one, which the
// operation refuses.
func (r *BulkPluginCallRequest) pluginRef() *PluginRef {
	if r.PluginID == "" || r.Method == "" {
		return nil
	}
	return &PluginRef{PluginID: r.PluginID, Method: r.Method, Payload: r.Payload}
}

func (r *BulkPluginCallRequest) scope() Scope {
	sc := r.BulkRequest.scope()
	sc.Plugin = r.pluginRef()
	return sc
}

// BulkReply is one agent's outcome, in request order. Err is set when
// the call did not complete (offline, transport, no response, or an
// error the agent reported for the whole RPC); otherwise Resp holds
// the reply and its payload may still carry an application error.
type BulkReply struct {
	AgentID string
	Err     string
	Resp    *v2pb.RpcResponse
	// Exec is set for bulk exec replies that carry an exec result:
	// how much of the output was clipped from Resp.
	Exec *BulkExecOutput
}

// BulkResult is every agent's outcome.
type BulkResult struct {
	Replies []BulkReply
	// Task is the stored task of an async bulk command, which has no
	// replies yet.
	Task *BulkTaskView
}

func (s *Service) registerAgentRPCs() {
	// GET /agents/:agent_id/sys has always written an activity row.
	s.AgentSysInfo = define(s, Spec{
		Name: "agent_sysinfo", Action: authz.HostsRead, Reach: ReachHost,
		Audit: &AuditSpec{Category: storage.CategoryAgent, Action: "agent.sysinfo"},
	}, s.sysInfo(true))
	s.HostSysInfo = define(s, Spec{
		Name: "host_sysinfo", Action: authz.HostsRead, Reach: ReachHost,
		Audit: &AuditSpec{Category: storage.CategoryAgent, Action: "agent.sysinfo", Reads: true},
	}, s.sysInfo(false))
	s.BulkExec = define(s, Spec{
		Name: "bulk_exec", Action: authz.HostsExec, Reach: ReachHost, HostUser: HostUserRuns, SideEffect: Destructive, RateLimited: true,
		Audit: &AuditSpec{Category: storage.CategoryCommand, Action: "command.exec.bulk", Target: TargetProject},
	}, s.bulkExec)
	s.BulkConnect = define(s, Spec{
		Name: "bulk_connect", Action: authz.HostsExec, Reach: ReachHost, HostUser: HostUserReport, SideEffect: Additive, RateLimited: true,
		Audit: &AuditSpec{Category: storage.CategoryCommand, Action: "connection.check", Target: TargetProject},
	}, s.bulkConnect)
	s.BulkSysInfo = define(s, Spec{
		Name: "bulk_sysinfo", Action: authz.RPCInvoke, Reach: ReachHost, HostUser: HostUserReport, RateLimited: true,
		Audit: &AuditSpec{Category: storage.CategoryAgent, Action: "agent.sysinfo.bulk", Target: TargetProject, Reads: true},
	}, s.bulkSysInfo)
	s.BulkPluginCall = define(s, Spec{
		Name: "bulk_plugin_call", Action: authz.RPCInvoke, Reach: ReachHost, HostUser: HostUserReport, SideEffect: Destructive, RateLimited: true,
		Audit: &AuditSpec{Category: storage.CategoryAgent, Action: "plugin.call.bulk", Target: TargetProject},
	}, s.bulkPluginCall)
}

// sysInfo is the system info RPC. The agent route classifies "not
// supported" replies (501); the host route has always answered 502.
func (s *Service) sysInfo(classifyUnsupported bool) RunFunc[SysInfoRequest, SysInfoResult] {
	return func(ctx context.Context, c *Call, _ *SysInfoRequest) (*SysInfoResult, error) {
		if s.links == nil {
			return nil, Errorf(apierror.CodeNotConfigured, "live sys info not configured")
		}
		agentID, err := needAgent(c)
		if err != nil {
			return nil, err
		}
		resp, err := s.callAgent(ctx, c, agentID, s.sysInfoRequest(ctx, nil), classifyUnsupported)
		if err != nil {
			return nil, err
		}
		return &SysInfoResult{Raw: resp.GetSysInfo()}, nil
	}
}

// needAgents checks a bulk request names between one and MaxBulkAgents
// agents, and records its selector, if any, in the activity row.
func needAgents(c *Call, req *BulkRequest) error {
	if len(req.Agents) == 0 {
		return Errorf(apierror.CodeInvalidArgument, "agent_ids must be non-empty")
	}
	if len(req.Agents) > MaxBulkAgents {
		return tooManyAgents(len(req.Agents))
	}
	setSelectorMeta(c, req.Selector)
	return nil
}

func tooManyAgents(n int) error {
	return Errorf(apierror.CodeInvalidArgument, "%d agents named; at most %d per bulk call", n, MaxBulkAgents)
}

// setSelectorMeta records how the caller chose a bulk call's agents.
func setSelectorMeta(c *Call, selector string) {
	if selector != "" {
		c.setMeta("selector", TruncateForAudit(selector, 256))
	}
}

func (s *Service) bulkSysInfo(ctx context.Context, c *Call, req *BulkSysInfoRequest) (*BulkResult, error) {
	if err := needAgents(c, &req.BulkRequest); err != nil {
		return nil, err
	}
	c.setMeta("agents", len(req.Agents))
	return s.fanOut(ctx, c, &req.BulkRequest, s.sysInfoRequest(ctx, nil))
}

func (s *Service) bulkPluginCall(ctx context.Context, c *Call, req *BulkPluginCallRequest) (*BulkResult, error) {
	if err := needAgents(c, &req.BulkRequest); err != nil {
		return nil, err
	}
	if req.PluginID == "" {
		return nil, Errorf(apierror.CodeInvalidArgument, "plugin_id is required")
	}
	if req.Method == "" {
		return nil, Errorf(apierror.CodeInvalidArgument, "method is required")
	}
	c.setMeta("agents", len(req.Agents))
	res, err := s.callPlugins(ctx, c, req)
	if err != nil {
		return nil, err
	}
	if err := s.maskPluginReplies(ctx, c, req.pluginRef(), res.Replies); err != nil {
		return nil, err
	}
	return res, nil
}

// serviceActionTimeout is more than any plugin gives a service.
const serviceActionTimeout = 2 * time.Minute

// callPlugins is to do something to a service on the hosts, or any other call.
func (s *Service) callPlugins(ctx context.Context, c *Call, req *BulkPluginCallRequest) (res *BulkResult, err error) {
	call := func(ctx context.Context) error {
		res, err = s.fanOut(ctx, c, &req.BulkRequest, &v2pb.RpcRequest{
			Payload: &v2pb.RpcRequest_PluginCall{PluginCall: &v2pb.PluginCallRequest{
				PluginId: req.PluginID, Method: req.Method, Payload: req.Payload, TimeoutMs: req.TimeoutMs,
			}},
		})
		return err
	}
	a := serviceActionOf(req)
	if !a.noted() {
		err = call(ctx)
		return res, err
	}
	limit := max(serviceActionTimeout, time.Duration(req.TimeoutMs)*time.Millisecond+execReplyGrace)
	err = s.act(ctx, c, c.Hosts, acted{actOnService, a.Name, a.Name, a.Action, limit}, func(ctx context.Context) (map[string]error, error) {
		ctx, cancel := context.WithTimeout(ctx, limit)
		defer cancel()
		var told toldWorkers
		if act := a.act(); act != "" {
			told = s.tellWorkers(ctx, c, act, a.Name)
		}
		if err := call(ctx); err != nil {
			return nil, err
		}
		s.awaitServices(ctx, c, req, a, res.Replies)
		failed := map[string]error{}
		for _, h := range c.Hosts {
			for i := range res.Replies {
				if res.Replies[i].AgentID == h.AgentID {
					told.ended(h.ID, endOfService(&res.Replies[i]))
					failed[h.ID] = whyServiceFailed(&res.Replies[i])
				}
			}
		}
		return failed, nil
	})
	return res, err
}

// fanOut sends rpc for c to every agent of req, at most MaxConcurrency at a
// time, and classifies each outcome. Per-agent failures never fail
// the call.
func (s *Service) fanOut(ctx context.Context, c *Call, req *BulkRequest, rpc *v2pb.RpcRequest) (*BulkResult, error) {
	if s.links == nil {
		return nil, Errorf(apierror.CodeNotConfigured, "agent links not configured")
	}
	if err := s.mayAct(ctx); err != nil {
		return nil, err
	}
	dispatch := func(dctx context.Context, agentID string, r *v2pb.RpcRequest) (*v2pb.RpcResponse, error) {
		return core.CallAgentRPC(dctx, s.links, c.hostAs(), agentID, r)
	}
	results := core.FanOutRPC(ctx, req.Agents, rpc, core.FanOutOptions{MaxConcurrency: req.MaxConcurrency}, dispatch)
	out := &BulkResult{Replies: make([]BulkReply, len(results))}
	for i, r := range results {
		reply := BulkReply{AgentID: r.AgentID, Resp: r.Resp}
		var notConnected *core.ErrAgentNotConnected
		switch {
		case errors.As(r.Err, &notConnected):
			reply.Err = offlineReplyPrefix + notConnected.AgentID
		case r.Err != nil:
			reply.Err = r.Err.Error()
		case r.Resp == nil:
			reply.Err = "no response"
		case r.Resp.GetError() != "":
			reply.Err = r.Resp.GetError()
		}
		out.Replies[i] = reply
	}
	return out, nil
}
