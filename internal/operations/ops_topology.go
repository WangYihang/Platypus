package operations

import (
	"context"
	"maps"
	"slices"
	"time"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/storage"
)

// Topology: a project's hosts with their live sessions and which
// agents hold a link now, plus the traffic of those links.

// TopologyResult is what the topology view is built from.
type TopologyResult struct {
	Hosts []*storage.Host
	// LiveSessions are the project's open sessions by host id.
	LiveSessions map[string][]*storage.Session
	// Linked holds the agent ids of the hosts that are online.
	Linked map[string]bool
	// Through is the agent id of the host that a host's link goes through, or
	// went when it was last online, by agent id. Without it: directly.
	Through map[string]string
	// ThroughAnother holds the hosts, by agent id, whose link goes or went through
	// one that the caller does not see.
	ThroughAnother map[string]bool
	// Waiting holds the hosts, by id, that have not connected again since the
	// server stopped, and still may: they are not offline for that.
	Waiting map[string]bool
	// Usage is what those hosts use now, by host id: see currentUsage.
	Usage map[string]*HostUsageNow
}

// busyBytesPerSecond is from where a link is worth telling about: the
// heartbeats and samples of a quiet one are below it.
const busyBytesPerSecond = 1024

// LinkTrafficResult is the traffic of a project's links just now.
type LinkTrafficResult struct {
	// Known is false while it cannot be told: see AgentLinkService.Rates.
	Known bool
	// Busy holds the links that are not quiet, by agent id.
	Busy map[string]core.LinkRate
}

func (s *Service) registerTopology() {
	s.LinkTraffic = define(s, Spec{Name: "link_traffic", Action: authz.HostsRead, Reach: ReachFiltered}, s.linkTraffic)
	s.TopologyHistory = define(s, Spec{Name: "topology_history", Action: authz.HostsRead, Reach: ReachFiltered}, s.topologyHistory)
	s.Topology = define(s, Spec{Name: "topology", Action: authz.HostsRead, Reach: ReachFiltered}, s.topology)
}

func (s *Service) topology(ctx context.Context, c *Call, req *ProjectRequest) (*TopologyResult, error) {
	reach := c.visible()
	hosts, err := s.db.Hosts().ListByProject(ctx, reach, req.Project)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "list hosts", Err: err}
	}
	out := &TopologyResult{Hosts: hosts, LiveSessions: map[string][]*storage.Session{}, Linked: map[string]bool{}}
	// Best effort: a failed session read leaves the hosts without
	// sessions rather than failing the view.
	live, _ := s.db.Sessions().ListLiveForProject(ctx, reach, req.Project)
	for _, sess := range live {
		out.LiveSessions[sess.HostID] = append(out.LiveSessions[sess.HostID], sess)
	}
	now := s.now()
	var online []string
	for _, h := range hosts {
		if h.AgentID != "" && HostOnline(h, now) {
			out.Linked[h.AgentID] = true
			online = append(online, h.ID)
		}
	}
	if out.Usage, err = s.currentUsage(ctx, online, now); err != nil {
		return nil, err
	}
	if out.Waiting, err = s.waitingHosts(ctx, reach, req.Project, now); err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "read who waits for the server", Err: err}
	}
	ways, err := s.db.Relay().Ways(ctx, req.Project)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "read how hosts are connected", Err: err}
	}
	known := func(agent string) bool {
		return slices.ContainsFunc(hosts, func(h *storage.Host) bool { return h.AgentID == agent })
	}
	out.Through, out.ThroughAnother = map[string]string{}, map[string]bool{}
	for _, w := range ways {
		switch {
		case w.Next == "" || reach.Limited() && !known(w.AgentID):
		case reach.Limited() && !known(w.Next):
			out.ThroughAnother[w.AgentID] = true
		default:
			out.Through[w.AgentID] = w.Next
		}
	}
	return out, nil
}

// backWithin is how long a host may take to connect again after a stop, from
// when the first one is back, or from the start of the server if none is. The
// web has the same time for the past (past/stops.ts).
const backWithin = time.Minute

func (s *Service) waitingHosts(ctx context.Context, reach storage.HostReach, project string, now time.Time) (map[string]bool, error) {
	since, err := s.db.Sessions().WaitingSince(ctx, reach, project)
	if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	for id, back := range since {
		if back == nil {
			back = &s.started
		}
		if now.Sub(*back) < backWithin {
			out[id] = true
		}
	}
	return out, nil
}

func (s *Service) linkTraffic(ctx context.Context, c *Call, req *ProjectRequest) (*LinkTrafficResult, error) {
	reach := c.visible()
	if s.links == nil {
		return &LinkTrafficResult{}, nil
	}
	rates, known := s.links.Rates(req.Project, time.Now())
	maps.DeleteFunc(rates, func(_ string, r core.LinkRate) bool { return r.ToAgent+r.FromAgent < busyBytesPerSecond })
	if reach.Limited() {
		hosts, err := s.db.Hosts().ListByProject(ctx, reach, req.Project)
		if err != nil {
			return nil, &Error{Kind: apierror.CodeInternal, Msg: "list hosts", Err: err}
		}
		maps.DeleteFunc(rates, func(agent string, _ core.LinkRate) bool {
			return !slices.ContainsFunc(hosts, func(h *storage.Host) bool { return h.AgentID == agent })
		})
	}
	return &LinkTrafficResult{Known: known, Busy: rates}, nil
}
