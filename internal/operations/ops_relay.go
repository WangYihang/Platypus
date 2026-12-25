package operations

import (
	"context"
	"slices"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/storage"
)

// RelayPolicy is what a project says about hosts that carry the connections
// of others to the server (#595).
type RelayPolicy struct {
	// ServerEnabled is the switch of the server.
	ServerEnabled bool `json:"server_enabled"`
	Enabled       bool `json:"enabled"`
	// NeverHosts are the ids of the hosts marked to carry nobody.
	NeverHosts []string `json:"never_hosts"`
	// RefusingHosts are those whose agent was started with --no-relay.
	RefusingHosts []string `json:"refusing_hosts"`
}

// SetRelayPolicyRequest sets the project's switch.
type SetRelayPolicyRequest struct {
	Project string
	Enabled *bool
}

func (r *SetRelayPolicyRequest) scope() Scope { return Scope{Project: r.Project} }

// SetHostRelayRequest says whether a host carries nobody.
type SetHostRelayRequest struct {
	HostTarget
	Never *bool
}

func (r *SetHostRelayRequest) scope() Scope { return Scope{Host: &r.HostTarget} }

func (s *Service) registerRelay() {
	s.GetRelayPolicy = define(s, Spec{Name: "get_relay_policy", Action: authz.ProjectsRead, Reach: ReachFiltered}, s.getRelayPolicy)
	s.SetRelayPolicy = define(s, Spec{
		Name: "set_relay_policy", Action: authz.ProjectsSettings, Reach: ReachRefused, SideEffect: Destructive,
		Audit: projectAudit("project.relay.set"),
	}, s.setRelayPolicy)
	s.SetHostRelay = define(s, Spec{
		Name: "set_host_relay", Action: authz.ProjectsSettings, Reach: ReachRefused, SideEffect: Destructive,
		Audit: &AuditSpec{Category: storage.CategoryAgent, Action: "host.relay.set"},
	}, s.setHostRelay)
}

func (s *Service) getRelayPolicy(ctx context.Context, c *Call, _ *ProjectRequest) (*RelayPolicy, error) {
	v, reach := &RelayPolicy{}, c.visible()
	var err error
	if v.Enabled, err = s.db.Relay().Enabled(ctx, c.Resource.ProjectID); err != nil {
		return nil, lookupError(err, "project", "read relay settings")
	}
	if s.settings != nil {
		if v.ServerEnabled, err = s.settings.Relay(ctx); err != nil {
			return nil, lookupError(err, "setting", "read relay settings")
		}
	}
	marked, refusing, err := s.db.Relay().NeverHosts(ctx, c.Resource.ProjectID)
	if err != nil {
		return nil, lookupError(err, "project", "read relay settings")
	}
	seen, err := s.db.Hosts().Reached(ctx, reach, slices.Concat(marked, refusing)...)
	if err != nil {
		return nil, lookupError(err, "project", "read relay settings")
	}
	hidden := func(id string) bool { return !seen[id] }
	v.NeverHosts = slices.DeleteFunc(append([]string{}, marked...), hidden)
	v.RefusingHosts = slices.DeleteFunc(append([]string{}, refusing...), hidden)
	return v, nil
}

func (s *Service) setRelayPolicy(ctx context.Context, c *Call, req *SetRelayPolicyRequest) (*RelayPolicy, error) {
	if req.Enabled == nil {
		return nil, Errorf(apierror.CodeInvalidArgument, "send enabled")
	}
	pid := c.Resource.ProjectID
	c.setTarget("project", pid, pid)
	c.setMeta("enabled", *req.Enabled)
	if err := projectUpdated(s.db.Relay().SetEnabled(ctx, pid, *req.Enabled)); err != nil {
		return nil, err
	}
	return s.getRelayPolicy(ctx, c, nil)
}

func (s *Service) setHostRelay(ctx context.Context, c *Call, req *SetHostRelayRequest) (*Done, error) {
	if req.Never == nil {
		return nil, Errorf(apierror.CodeInvalidArgument, "send never")
	}
	c.setMeta("never", *req.Never)
	if err := s.db.Relay().SetNever(ctx, c.Host.ID, *req.Never); err != nil {
		return nil, lookupError(err, "host", "save the host's relay setting")
	}
	return &Done{}, nil
}
