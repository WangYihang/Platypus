package operations

import (
	"context"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/storage"
)

// Topology: a project's hosts with their live sessions and which
// agents hold a link now, plus the link and machine statistics the
// topology stream records.

// TopologyResult is what the topology view is built from.
type TopologyResult struct {
	Hosts []*storage.Host
	// LiveSessions are the project's open sessions by host id.
	LiveSessions map[string][]*storage.Session
	// Linked holds the agent ids with a live link here.
	Linked map[string]bool
}

// LinkHistoryRequest names a link between two mesh nodes of a project.
type LinkHistoryRequest struct {
	Project string
	A, B    string
	Opts    storage.LinkHistoryOpts
}

func (r *LinkHistoryRequest) scope() Scope { return Scope{Project: r.Project} }

// LinkHistoryResult is the link's samples.
type LinkHistoryResult struct {
	Points []storage.MeshLinkStat
}

// MachineHistoryRequest names a host of a project.
type MachineHistoryRequest struct {
	HostTarget
	Opts storage.MachineHistoryOpts
}

func (r *MachineHistoryRequest) scope() Scope { return Scope{Host: &r.HostTarget} }

// MachineHistoryResult is the host's samples.
type MachineHistoryResult struct {
	Points []storage.MachineStat
}

func (s *Service) registerTopology() {
	s.Topology = define(s, Spec{Name: "topology", Action: authz.HostsRead}, s.topology)
	s.LinkHistory = define(s, Spec{Name: "link_history", Action: authz.HostsRead}, s.linkHistory)
	s.MachineHistory = define(s, Spec{Name: "machine_history", Action: authz.HostsRead}, s.machineHistory)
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
	if s.links != nil {
		for _, h := range hosts {
			if h.AgentID == "" {
				continue
			}
			if _, ok := s.links.Get(h.AgentID); ok {
				out.Linked[h.AgentID] = true
			}
		}
	}
	return out, nil
}

// historyPoints bounds a link or machine history, for every caller:
// a wide window is thinned server-side to this many samples (#518).
var historyPoints = pageBounds{def: 500, max: 2000}

// boundedHistory applies historyPoints to the requested max points.
func boundedHistory(o storage.LinkHistoryOpts) storage.LinkHistoryOpts {
	o.MaxPoints = boundedLimit(o.MaxPoints, historyPoints)
	return o
}

func (s *Service) linkHistory(ctx context.Context, _ *Call, req *LinkHistoryRequest) (*LinkHistoryResult, error) {
	rows, err := s.db.MeshStats().ListLinkHistory(ctx, req.Project, req.A, req.B, boundedHistory(req.Opts))
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "list link history", Err: err}
	}
	return &LinkHistoryResult{Points: rows}, nil
}

func (s *Service) machineHistory(ctx context.Context, c *Call, req *MachineHistoryRequest) (*MachineHistoryResult, error) {
	rows, err := s.db.MeshStats().ListMachineHistory(ctx, c.Host.ID, boundedHistory(req.Opts))
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "list machine history", Err: err}
	}
	return &MachineHistoryResult{Points: rows}, nil
}
