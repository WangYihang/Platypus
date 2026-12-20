package operations

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// Agent sessions (#441 batch 6): the session history of a project and
// of a host, and the group dispatch of one command to every live
// session of a project that opted in.

// SessionPage is the keyset pagination of a session list, as the query
// string gives it: Limit a non-negative integer (0 or empty: the
// default page), Cursor an opaque next_cursor of a previous page.
type SessionPage struct {
	Limit  string `json:"limit,omitempty" jsonschema:"Page size, a non-negative integer (default 50, max 200)."`
	Cursor string `json:"cursor,omitempty" jsonschema:"next_cursor of the previous page."`
}

// opts validates the page into storage options.
func (p SessionPage) opts() (storage.SessionListOpts, error) {
	opts := storage.SessionListOpts{Cursor: p.Cursor}
	if p.Limit != "" {
		n, err := strconv.Atoi(p.Limit)
		if err != nil || n < 0 {
			return opts, Errorf(KindInvalidArgument, "limit must be a non-negative integer")
		}
		opts.Limit = n
	}
	return opts, nil
}

// ListSessionsRequest lists a project's sessions, newest first.
type ListSessionsRequest struct {
	Project string `json:"project"`
	SessionPage
	// Live is "true"/"1" for connected sessions only, "false"/"0" for
	// closed ones, empty for both.
	Live string `json:"live,omitempty" jsonschema:"true: only connected sessions; false: only closed ones."`
	// Since keeps sessions connected at or after this RFC 3339 time.
	Since string `json:"since,omitempty" jsonschema:"Only sessions connected at or after this RFC 3339 time."`
}

func (r *ListSessionsRequest) scope() Scope { return Scope{Project: r.Project} }

// ListHostSessionsRequest lists one host's sessions, live and closed,
// newest first.
type ListHostSessionsRequest struct {
	HostTarget
	SessionPage
}

func (r *ListHostSessionsRequest) scope() Scope { return Scope{Host: &r.HostTarget} }

// Sessions is a page of sessions; NextCursor is "" on the last page.
type Sessions struct {
	Sessions   []*storage.Session `json:"sessions"`
	NextCursor string             `json:"next_cursor"`
}

// DispatchRequest runs one command on every live session of a project
// whose group dispatch is on.
type DispatchRequest struct {
	Project string `json:"project"`
	Command string `json:"command"`
	// Timeout is the per-session timeout in seconds (default 3).
	Timeout int `json:"timeout,omitempty"`
}

func (r *DispatchRequest) scope() Scope { return Scope{Project: r.Project} }

// DispatchReply is one session's outcome, in session order.
type DispatchReply struct {
	SessionHash string `json:"session_hash"`
	HostID      string `json:"host_id"`
	Output      string `json:"output"`
	Error       string `json:"error,omitempty"`
}

// DispatchResult is every dispatched session's outcome.
type DispatchResult struct {
	Results []DispatchReply
}

func (s *Service) registerSessions() {
	s.ListSessions = define(s, Spec{
		Name: "list_sessions", Action: authz.HostsRead,
	}, s.listSessions)
	s.ListHostSessions = define(s, Spec{
		Name: "list_host_sessions", Action: authz.HostsRead,
	}, s.listHostSessions)
	s.Dispatch = define(s, Spec{
		Name: "dispatch", Action: authz.HostsExec, SideEffect: Destructive,
		Audit: &AuditSpec{Category: storage.CategoryCommand, Action: "command.dispatch", Target: TargetProject},
	}, s.dispatch)
}

// liveOpts adds the live and since filters of req to opts.
func liveOpts(req *ListSessionsRequest, opts *storage.SessionListOpts) error {
	switch req.Live {
	case "":
	case "true", "1":
		t := true
		opts.Live = &t
	case "false", "0":
		f := false
		opts.Live = &f
	default:
		return Errorf(KindInvalidArgument, "live must be true or false")
	}
	if req.Since != "" {
		t, err := time.Parse(time.RFC3339, req.Since)
		if err != nil {
			return Errorf(KindInvalidArgument, "since must be RFC3339")
		}
		opts.Since = &t
	}
	return nil
}

func (s *Service) listSessions(ctx context.Context, c *Call, req *ListSessionsRequest) (*Sessions, error) {
	opts, err := req.opts()
	if err != nil {
		return nil, err
	}
	if err := liveOpts(req, &opts); err != nil {
		return nil, err
	}
	pid := c.Resource.ProjectID
	sessions, next, err := s.db.Sessions().ListForProject(ctx, pid, opts)
	if err != nil {
		return nil, &Error{Kind: KindInternal, Msg: "list sessions", Err: err}
	}
	// The DB's "live" (disconnected_at IS NULL) can hold rows a killed
	// server left open; the agent links are the source of truth, so a
	// live listing keeps only sessions whose host's agent is
	// registered now. next_cursor still follows the DB rows.
	if opts.Live != nil && *opts.Live {
		hostAgent, err := s.liveAgentByHost(ctx, pid)
		if err != nil {
			return nil, err
		}
		filtered := sessions[:0]
		for _, sess := range sessions {
			if _, ok := hostAgent[sess.HostID]; ok {
				filtered = append(filtered, sess)
			}
		}
		sessions = filtered
	}
	return &Sessions{Sessions: sessions, NextCursor: next}, nil
}

func (s *Service) listHostSessions(ctx context.Context, c *Call, req *ListHostSessionsRequest) (*Sessions, error) {
	opts, err := req.opts()
	if err != nil {
		return nil, err
	}
	sessions, next, err := s.db.Sessions().ListForHost(ctx, c.Host.ID, opts)
	if err != nil {
		return nil, &Error{Kind: KindInternal, Msg: "list sessions", Err: err}
	}
	return &Sessions{Sessions: sessions, NextCursor: next}, nil
}

// liveAgents is the set of agents registered now.
func (s *Service) liveAgents() map[string]struct{} {
	out := map[string]struct{}{}
	if s.links == nil {
		return out
	}
	for _, id := range s.links.IDs() {
		out[id] = struct{}{}
	}
	return out
}

// liveAgentByHost maps hostID to agentID for every host of the project
// whose agent is registered now: one host query for the whole page
// (#431).
func (s *Service) liveAgentByHost(ctx context.Context, projectID string) (map[string]string, error) {
	hosts, err := s.db.Hosts().ListByProject(ctx, projectID)
	if err != nil {
		return nil, &Error{Kind: KindInternal, Msg: "list hosts", Err: err}
	}
	live := s.liveAgents()
	out := make(map[string]string, len(hosts))
	for _, h := range hosts {
		if _, ok := live[h.AgentID]; ok && h.AgentID != "" {
			out[h.ID] = h.AgentID
		}
	}
	return out, nil
}

// dispatchTarget is one session a dispatch runs on.
type dispatchTarget struct{ sessionID, hostID, agentID string }

// dispatchTargets lists the live, group-dispatch sessions of the
// project in session order. Rows whose agent is not registered are a
// stale audit window (a crash before the next sweep) and are dropped
// silently rather than reported as errors.
func (s *Service) dispatchTargets(ctx context.Context, pid string) ([]dispatchTarget, error) {
	open, err := s.db.Sessions().ListLiveForProject(ctx, pid)
	if err != nil {
		return nil, &Error{Kind: KindInternal, Msg: "list sessions", Err: err}
	}
	hostAgent, err := s.liveAgentByHost(ctx, pid)
	if err != nil {
		return nil, err
	}
	var out []dispatchTarget
	for _, sess := range open {
		if !sess.GroupDispatch {
			continue
		}
		if agentID, ok := hostAgent[sess.HostID]; ok {
			out = append(out, dispatchTarget{sessionID: sess.ID, hostID: sess.HostID, agentID: agentID})
		}
	}
	return out, nil
}

func (s *Service) dispatch(ctx context.Context, c *Call, req *DispatchRequest) (*DispatchResult, error) {
	if req.Command == "" {
		return nil, Errorf(KindInvalidArgument, "command is required")
	}
	if req.Timeout <= 0 {
		req.Timeout = 3
	}
	targets, err := s.dispatchTargets(ctx, c.Resource.ProjectID)
	if err != nil {
		return nil, err
	}
	agentIDs := make([]string, len(targets))
	for i, t := range targets {
		agentIDs[i] = t.agentID
	}
	timeout := time.Duration(req.Timeout) * time.Second
	// Every host runs in parallel (capped), each with its own timeout,
	// so the batch takes as long as the slowest host (#431).
	fanRes := core.FanOutRPC(ctx, agentIDs, &v2pb.RpcRequest{
		Payload: &v2pb.RpcRequest_Exec{Exec: &v2pb.ExecRequest{Command: req.Command}},
	}, core.FanOutOptions{}, func(fctx context.Context, agentID string, rq *v2pb.RpcRequest) (*v2pb.RpcResponse, error) {
		cctx, cancel := context.WithTimeout(fctx, timeout)
		defer cancel()
		if s.links == nil {
			return nil, &core.ErrAgentNotConnected{AgentID: agentID}
		}
		return core.CallAgentRPC(cctx, s.links, agentID, rq)
	})
	out := &DispatchResult{Results: make([]DispatchReply, 0, len(fanRes))}
	errCount := 0
	for i, fr := range fanRes {
		reply, isErr := dispatchReply(targets[i], fr)
		out.Results = append(out.Results, reply)
		if isErr {
			errCount++
		}
	}
	// One activity row covers the whole fan-out; per-session errors are
	// in the result. It fails when every session failed.
	if len(out.Results) > 0 && errCount == len(out.Results) {
		c.setFailed()
	}
	c.setMeta("command", TruncateForAudit(req.Command, 256))
	c.setMeta("timeout_s", req.Timeout)
	c.setMeta("dispatched", len(out.Results))
	c.setMeta("errors", errCount)
	c.setMeta("live_agents", len(s.liveAgents()))
	return out, nil
}

// dispatchReply classifies one fan-out outcome and reports whether it
// is an error. An agent that dropped between the host query and the
// call reads as "session runtime missing".
func dispatchReply(t dispatchTarget, fr core.FanOutResult) (DispatchReply, bool) {
	r := DispatchReply{SessionHash: t.sessionID, HostID: t.hostID}
	switch {
	case fr.Err != nil:
		var notConnected *core.ErrAgentNotConnected
		r.Error = fr.Err.Error()
		if errors.As(fr.Err, &notConnected) {
			r.Error = "session runtime missing"
		}
		return r, true
	case fr.Resp.Error != "":
		r.Error = fr.Resp.Error
		return r, true
	}
	if e := fr.Resp.GetExec(); e != nil {
		r.Output = string(e.Stdout)
	}
	return r, false
}
