package operations

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// Agent sessions: the session history of a project and
// of a host, and the group dispatch of one command to every live
// session of a project that opted in.

// opts validates the page into storage options.
func (p ListPage) sessionOpts() (storage.SessionListOpts, error) {
	page, err := p.page()
	return storage.SessionListOpts{PageOpts: page}, err
}

// ListSessionsRequest lists a project's sessions, newest first.
type ListSessionsRequest struct {
	Project string `json:"project"`
	ListPage
	// Live is "true"/"1" for connected sessions only, "false"/"0" for
	// closed ones, empty for both.
	Live string `json:"live,omitempty" jsonschema:"true: only connected sessions; false: only closed ones."`
	// Since keeps sessions connected at or after this RFC 3339 time.
	Since string `json:"since,omitempty" jsonschema:"Only sessions connected at or after this RFC 3339 time."`
	// Query searches the session id, user, addresses and alias, and the
	// host's hostname and alias.
	Query string `json:"query,omitempty" jsonschema:"Case-insensitive substring of the session id, user, address or alias, or of the host's hostname or alias."`
	// HostID and User keep the sessions of one host and one user name.
	HostID string `json:"host_id,omitempty" jsonschema:"Only this host's sessions."`
	User   string `json:"user,omitempty" jsonschema:"Only sessions of this user name, exactly."`
	// Sort is "" (newest first) or connected_at.
	SortBy
}

func (r *ListSessionsRequest) scope() Scope { return Scope{Project: r.Project} }

// ListHostSessionsRequest lists one host's sessions, live and closed,
// newest first.
type ListHostSessionsRequest struct {
	HostTarget
	ListPage
}

func (r *ListHostSessionsRequest) scope() Scope { return Scope{Host: &r.HostTarget} }

// Sessions is a page of sessions; NextCursor is "" on the last page.
type Sessions struct {
	Sessions   []*storage.Session `json:"sessions"`
	NextCursor string             `json:"next_cursor"`
	// HostNames has the names of the sessions' hosts by id.
	HostNames map[string]string `json:"-"`
}

// SessionStatsHours is how many hourly buckets SessionStats covers: the
// current hour and the 23 before it.
const SessionStatsHours = 24

// sessionStatsTopHosts is how many hosts SessionStats names.
const sessionStatsTopHosts = 5

// sessionStatsRecent is how many events SessionStats lists.
const sessionStatsRecent = 5

// SessionStatsRequest summarises a project's sessions.
type SessionStatsRequest struct {
	Project string `json:"project"`
}

func (r *SessionStatsRequest) scope() Scope { return Scope{Project: r.Project} }

// SessionStats counts every session of a project opened since Since,
// however many there are.
type SessionStats struct {
	Since time.Time `json:"since"`
	// Total is the number of sessions opened since Since.
	Total int `json:"total"`
	// Live is the number of sessions connected now, whenever they were
	// opened, by the rule of a live session list.
	Live int `json:"live"`
	// Hourly has one entry per hour, oldest first.
	Hourly []storage.SessionHour `json:"hourly"`
	// TopHosts opened the most sessions since Since, most first.
	TopHosts []storage.SessionHost `json:"top_hosts"`
	// Recent are the last times one of those sessions was opened or
	// closed, newest first.
	Recent []storage.SessionEvent `json:"recent"`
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
		Name: "list_sessions", Action: authz.HostsRead, Reach: ReachFiltered,
	}, s.listSessions)
	s.ListHostSessions = define(s, Spec{
		Name: "list_host_sessions", Action: authz.HostsRead, Reach: ReachHost,
	}, s.listHostSessions)
	s.SessionStats = define(s, Spec{
		Name: "session_stats", Action: authz.HostsRead, Reach: ReachFiltered,
	}, s.sessionStats)
	s.Dispatch = define(s, Spec{
		Name: "dispatch", Action: authz.HostsExec, Reach: ReachFiltered, HostUser: HostUserRuns, SideEffect: Destructive,
		Audit: &AuditSpec{Category: storage.CategoryCommand, Action: "command.dispatch", Target: TargetProject},
	}, s.dispatch)
}

// liveOpts adds the live, since and search filters of req to opts.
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
		return Errorf(apierror.CodeInvalidArgument, "live must be true or false")
	}
	if req.Since != "" {
		t, err := time.Parse(time.RFC3339, req.Since)
		if err != nil {
			return Errorf(apierror.CodeInvalidArgument, "since must be RFC3339")
		}
		opts.Since = &t
	}
	opts.Query = strings.TrimSpace(req.Query)
	opts.HostID, opts.User, opts.SortOpts = req.HostID, strings.TrimSpace(req.User), req.opts()
	return nil
}

func (s *Service) listSessions(ctx context.Context, c *Call, req *ListSessionsRequest) (*Sessions, error) {
	opts, err := req.sessionOpts()
	if err != nil {
		return nil, err
	}
	if err := liveOpts(req, &opts); err != nil {
		return nil, err
	}
	pid := c.Resource.ProjectID
	sessions, next, err := s.db.Sessions().ListForProject(ctx, c.visible(), pid, opts)
	if err != nil {
		return nil, listError("list sessions", err)
	}
	// The DB's "live" (disconnected_at IS NULL) can hold rows a killed
	// server left open; the agent links are the source of truth, so a
	// live listing keeps only sessions whose host's agent is
	// registered now. next_cursor still follows the DB rows.
	if opts.Live != nil && *opts.Live {
		hostAgent, err := s.liveAgentByHost(ctx, c, pid)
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
	names, err := hostNames(ctx, s, sessions, func(x *storage.Session) string { return x.HostID })
	if err != nil {
		return nil, err
	}
	return &Sessions{Sessions: sessions, NextCursor: next, HostNames: names}, nil
}

func (s *Service) sessionStats(ctx context.Context, c *Call, _ *SessionStatsRequest) (*SessionStats, error) {
	pid := c.Resource.ProjectID
	since := time.Now().UTC().Truncate(time.Hour).Add(-(SessionStatsHours - 1) * time.Hour)
	out := &SessionStats{Since: since}
	repo := s.db.Sessions()
	var err error
	if out.Hourly, err = repo.HourlyCounts(ctx, c.visible(), pid, since, SessionStatsHours); err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "count sessions", Err: err}
	}
	for _, h := range out.Hourly {
		out.Total += h.Count
	}
	if out.TopHosts, err = repo.TopHosts(ctx, c.visible(), pid, since, sessionStatsTopHosts); err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "count sessions", Err: err}
	}
	if out.Recent, err = repo.RecentEvents(ctx, c.visible(), pid, since, sessionStatsRecent); err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "list session events", Err: err}
	}
	open, err := repo.OpenByHost(ctx, c.visible(), pid)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "count sessions", Err: err}
	}
	live, err := s.liveAgentByHost(ctx, c, pid)
	if err != nil {
		return nil, err
	}
	for hostID, n := range open {
		if _, ok := live[hostID]; ok {
			out.Live += n
		}
	}
	return out, nil
}

func (s *Service) listHostSessions(ctx context.Context, c *Call, req *ListHostSessionsRequest) (*Sessions, error) {
	opts, err := req.sessionOpts()
	if err != nil {
		return nil, err
	}
	sessions, next, err := s.db.Sessions().ListForHost(ctx, c.Host.ID, opts)
	if err != nil {
		return nil, listError("list sessions", err)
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
// whose agent is registered now: one host query for the whole page.
func (s *Service) liveAgentByHost(ctx context.Context, c *Call, projectID string) (map[string]string, error) {
	hosts, err := s.db.Hosts().ListByProject(ctx, c.visible(), projectID)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "list hosts", Err: err}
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
func (s *Service) dispatchTargets(ctx context.Context, c *Call, pid string) ([]dispatchTarget, error) {
	open, err := s.db.Sessions().ListLiveForProject(ctx, c.visible(), pid)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "list sessions", Err: err}
	}
	hostAgent, err := s.liveAgentByHost(ctx, c, pid)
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
	reach := c.visible()
	if req.Command == "" {
		return nil, Errorf(apierror.CodeInvalidArgument, "command is required")
	}
	if req.Timeout <= 0 {
		req.Timeout = 3
	}
	targets, err := s.dispatchTargets(ctx, c, c.Resource.ProjectID)
	if err != nil {
		return nil, err
	}
	agentIDs := make([]string, len(targets))
	for i, t := range targets {
		agentIDs[i] = t.agentID
	}
	if err := s.mayAct(ctx); err != nil {
		return nil, err
	}
	timeout := time.Duration(req.Timeout) * time.Second
	// Every host runs in parallel (capped), each with its own timeout,
	// so the batch takes as long as the slowest host.
	fanRes := core.FanOutRPC(ctx, agentIDs, &v2pb.RpcRequest{
		Payload: &v2pb.RpcRequest_Exec{Exec: &v2pb.ExecRequest{Command: req.Command}},
	}, core.FanOutOptions{}, func(fctx context.Context, agentID string, rq *v2pb.RpcRequest) (*v2pb.RpcResponse, error) {
		cctx, cancel := context.WithTimeout(fctx, timeout)
		defer cancel()
		if s.links == nil {
			return nil, &core.ErrAgentNotConnected{AgentID: agentID}
		}
		return core.CallAgentRPC(cctx, s.links, c.hostAs(), agentID, rq)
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
	c.setMeta("command", TruncateForAudit(req.Command, shortTextBytes))
	c.keepCommand(req.Command, nil)
	c.setMeta("timeout_s", req.Timeout)
	c.setMeta("dispatched", len(out.Results))
	c.setMeta("errors", errCount)
	if !reach.Limited() {
		c.setMeta("live_agents", len(s.liveAgents()))
	}
	return out, nil
}

// dispatchReply classifies one fan-out outcome and reports whether it
// is an error. An agent that dropped between the host query and the
// call reads as "session runtime missing".
func dispatchReply(t dispatchTarget, fr core.FanOutResult) (DispatchReply, bool) {
	r := DispatchReply{SessionHash: t.sessionID, HostID: t.hostID}
	switch {
	case fr.Err != nil:
		r.Error = fr.Err.Error()
		if _, ok := errors.AsType[*core.ErrAgentNotConnected](fr.Err); ok {
			r.Error = "session runtime missing"
		}
		return r, true
	case fr.Resp.Error != "":
		r.Error = fr.Resp.Error
		return r, true
	}
	e, err := execAnswerOf(fr.Resp)
	if err != nil {
		r.Error = err.Error()
		return r, true
	}
	r.Output = string(e.Stdout)
	return r, false
}
