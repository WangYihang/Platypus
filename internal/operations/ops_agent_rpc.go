package operations

import (
	"context"
	"errors"
	"strings"
	"time"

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

// Bulk bounds, for every origin (#502).
const (
	// MaxBulkAgents caps the agents one bulk call (RPC fan-out or
	// upgrade batch) may name.
	MaxBulkAgents = 500
	// MaxBulkExecOutputBytes caps each host's stdout and stderr in a
	// bulk exec reply.
	MaxBulkExecOutputBytes = 16 * 1024
)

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

// BulkExecRequest runs one command on every agent.
type BulkExecRequest struct {
	BulkRequest
	Command   string            `json:"command"`
	Args      []string          `json:"args,omitempty"`
	Cwd       string            `json:"cwd,omitempty"`
	Env       map[string]string `json:"env,omitempty"`
	TimeoutMs uint32            `json:"timeout_ms,omitempty"`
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

// BulkExecOutput records how one host's exec output was clipped to
// MaxBulkExecOutputBytes per stream.
type BulkExecOutput struct {
	StdoutTruncated bool
	StderrTruncated bool
	// StdoutBytes / StderrBytes are the sizes of the full output.
	StdoutBytes int
	StderrBytes int
}

// BulkResult is every agent's outcome.
type BulkResult struct {
	Replies []BulkReply
}

func (s *Service) registerAgentRPCs() {
	// GET /agents/:agent_id/sys has always written an activity row.
	s.AgentSysInfo = define(s, Spec{
		Name: "agent_sysinfo", Action: authz.HostsRead,
		Audit: &AuditSpec{Category: storage.CategoryAgent, Action: "agent.sysinfo"},
	}, s.sysInfo(true))
	s.HostSysInfo = define(s, Spec{
		Name: "host_sysinfo", Action: authz.HostsRead,
		Audit: &AuditSpec{Category: storage.CategoryAgent, Action: "agent.sysinfo", Reads: true},
	}, s.sysInfo(false))
	s.BulkExec = define(s, Spec{
		Name: "bulk_exec", Action: authz.HostsExec, SideEffect: Destructive, RateLimited: true,
		Audit: &AuditSpec{Category: storage.CategoryCommand, Action: "command.exec.bulk", Target: TargetProject},
	}, s.bulkExec)
	s.BulkSysInfo = define(s, Spec{
		Name: "bulk_sysinfo", Action: authz.RPCInvoke, RateLimited: true,
		Audit: &AuditSpec{Category: storage.CategoryAgent, Action: "agent.sysinfo.bulk", Target: TargetProject, Reads: true},
	}, s.bulkSysInfo)
	s.BulkPluginCall = define(s, Spec{
		Name: "bulk_plugin_call", Action: authz.RPCInvoke, SideEffect: Destructive, RateLimited: true,
		Audit: &AuditSpec{Category: storage.CategoryAgent, Action: "plugin.call.bulk", Target: TargetProject},
	}, s.bulkPluginCall)
}

// sysInfo is the system info RPC. The agent route classifies "not
// supported" replies (501); the host route has always answered 502.
func (s *Service) sysInfo(classifyUnsupported bool) RunFunc[SysInfoRequest, SysInfoResult] {
	return func(ctx context.Context, c *Call, _ *SysInfoRequest) (*SysInfoResult, error) {
		if s.links == nil {
			return nil, Errorf(KindUnsupported, "live sys info not configured")
		}
		agentID, err := needAgent(c)
		if err != nil {
			return nil, err
		}
		resp, err := s.callAgent(ctx, agentID, &v2pb.RpcRequest{
			Payload: &v2pb.RpcRequest_SysInfo{SysInfo: &v2pb.SysInfoRequest{}},
		}, classifyUnsupported)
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
		return Errorf(KindInvalidArgument, "agent_ids must be non-empty")
	}
	if len(req.Agents) > MaxBulkAgents {
		return tooManyAgents(len(req.Agents))
	}
	setSelectorMeta(c, req.Selector)
	return nil
}

func tooManyAgents(n int) error {
	return Errorf(KindInvalidArgument, "%d agents named; at most %d per bulk call", n, MaxBulkAgents)
}

// setSelectorMeta records how the caller chose a bulk call's agents.
func setSelectorMeta(c *Call, selector string) {
	if selector != "" {
		c.setMeta("selector", TruncateForAudit(selector, 256))
	}
}

func (s *Service) bulkExec(ctx context.Context, c *Call, req *BulkExecRequest) (*BulkResult, error) {
	if err := needAgents(c, &req.BulkRequest); err != nil {
		return nil, err
	}
	if req.Command == "" {
		return nil, Errorf(KindInvalidArgument, "command is required")
	}
	// Every origin is bounded: one bulk call may hold up to
	// MaxBulkAgents replies in memory.
	timeout, d := clampExecTimeout(req.TimeoutMs)
	c.setMeta("command", TruncateForAudit(req.Command, 256))
	c.setMeta("args", truncateArgsForAudit(req.Args, 16, 64))
	c.setMeta("cwd", req.Cwd)
	c.setMeta("agents", len(req.Agents))
	c.setMeta("timeout_ms", timeout)
	res, err := s.fanOut(ctx, &req.BulkRequest, &v2pb.RpcRequest{
		Payload: &v2pb.RpcRequest_Exec{Exec: &v2pb.ExecRequest{
			Command: req.Command, Args: req.Args, Cwd: req.Cwd, Env: req.Env, TimeoutMs: timeout,
		}},
	}, d+execReplyGrace)
	if err != nil {
		return nil, err
	}
	var ok, nonzero, failed, offline int
	for i := range res.Replies {
		r := &res.Replies[i]
		ex := r.Resp.GetExec()
		if r.Err == "" && ex != nil {
			r.Exec = clipBulkExec(ex)
		}
		switch {
		case isOfflineReply(r.Err):
			offline++
		case r.Err != "" || ex == nil || ex.GetError() != "":
			failed++
		case ex.GetExitCode() == 0:
			ok++
		default:
			nonzero++
		}
	}
	c.setMeta("ok", ok)
	c.setMeta("nonzero", nonzero)
	c.setMeta("failed", failed)
	c.setMeta("offline", offline)
	return res, nil
}

// offlineReplyPrefix starts BulkReply.Err for an agent that was not
// connected.
const offlineReplyPrefix = "agent_offline: "

func isOfflineReply(err string) bool {
	return strings.HasPrefix(err, offlineReplyPrefix)
}

// clipBulkExec clips ex's output in place to MaxBulkExecOutputBytes
// per stream and reports what it cut.
func clipBulkExec(ex *v2pb.ExecResponse) *BulkExecOutput {
	out := &BulkExecOutput{StdoutBytes: len(ex.Stdout), StderrBytes: len(ex.Stderr)}
	stdout := clipUTF8(ex.Stdout, MaxBulkExecOutputBytes)
	stderr := clipUTF8(ex.Stderr, MaxBulkExecOutputBytes)
	out.StdoutTruncated = len(stdout) < len(ex.Stdout)
	out.StderrTruncated = len(stderr) < len(ex.Stderr)
	ex.Stdout, ex.Stderr = stdout, stderr
	return out
}

func (s *Service) bulkSysInfo(ctx context.Context, c *Call, req *BulkSysInfoRequest) (*BulkResult, error) {
	if err := needAgents(c, &req.BulkRequest); err != nil {
		return nil, err
	}
	c.setMeta("agents", len(req.Agents))
	return s.fanOut(ctx, &req.BulkRequest, &v2pb.RpcRequest{
		Payload: &v2pb.RpcRequest_SysInfo{SysInfo: &v2pb.SysInfoRequest{}},
	}, 0)
}

func (s *Service) bulkPluginCall(ctx context.Context, c *Call, req *BulkPluginCallRequest) (*BulkResult, error) {
	if err := needAgents(c, &req.BulkRequest); err != nil {
		return nil, err
	}
	if req.PluginID == "" {
		return nil, Errorf(KindInvalidArgument, "plugin_id is required")
	}
	if req.Method == "" {
		return nil, Errorf(KindInvalidArgument, "method is required")
	}
	c.setMeta("plugin_id", req.PluginID)
	c.setMeta("method", req.Method)
	c.setMeta("agents", len(req.Agents))
	return s.fanOut(ctx, &req.BulkRequest, &v2pb.RpcRequest{
		Payload: &v2pb.RpcRequest_PluginCall{PluginCall: &v2pb.PluginCallRequest{
			PluginId: req.PluginID, Method: req.Method, Payload: req.Payload, TimeoutMs: req.TimeoutMs,
		}},
	}, 0)
}

// fanOut sends rpc to every agent of req, at most MaxConcurrency at a
// time, and classifies each outcome. Per-agent failures never fail
// the call. A positive callTimeout bounds each agent's call.
func (s *Service) fanOut(ctx context.Context, req *BulkRequest, rpc *v2pb.RpcRequest, callTimeout time.Duration) (*BulkResult, error) {
	if s.links == nil {
		return nil, Errorf(KindUnsupported, "agent links not configured")
	}
	dispatch := func(dctx context.Context, agentID string, r *v2pb.RpcRequest) (*v2pb.RpcResponse, error) {
		if callTimeout > 0 {
			var cancel context.CancelFunc
			dctx, cancel = context.WithTimeout(dctx, callTimeout)
			defer cancel()
		}
		return core.CallAgentRPC(dctx, s.links, agentID, r)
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
