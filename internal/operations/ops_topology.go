package operations

import (
	"context"
	"maps"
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
	s.LinkTraffic = define(s, Spec{Name: "link_traffic", Action: authz.HostsRead, Reach: ReachRefused}, s.linkTraffic)
	s.Topology = define(s, Spec{Name: "topology", Action: authz.HostsRead, Reach: ReachRefused}, s.topology)
}

func (s *Service) topology(ctx context.Context, _ *Call, req *ProjectRequest) (*TopologyResult, error) {
	hosts, err := s.db.Hosts().ListByProject(ctx, req.Project)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "list hosts", Err: err}
	}
	out := &TopologyResult{Hosts: hosts, LiveSessions: map[string][]*storage.Session{}, Linked: map[string]bool{}}
	// Best effort: a failed session read leaves the hosts without
	// sessions rather than failing the view.
	live, _ := s.db.Sessions().ListLiveForProject(ctx, req.Project)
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
	ways, err := s.db.Relay().Ways(ctx, req.Project)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "read how hosts are connected", Err: err}
	}
	out.Through = map[string]string{}
	for _, w := range ways {
		if w.Next != "" {
			out.Through[w.AgentID] = w.Next
		}
	}
	return out, nil
}

func (s *Service) linkTraffic(_ context.Context, _ *Call, req *ProjectRequest) (*LinkTrafficResult, error) {
	if s.links == nil {
		return &LinkTrafficResult{}, nil
	}
	rates, known := s.links.Rates(req.Project, time.Now())
	maps.DeleteFunc(rates, func(_ string, r core.LinkRate) bool { return r.ToAgent+r.FromAgent < busyBytesPerSecond })
	return &LinkTrafficResult{Known: known, Busy: rates}, nil
}
