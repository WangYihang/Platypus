package operations

import (
	"context"
	"errors"
	"time"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/plugincompat"
	"github.com/WangYihang/Platypus/internal/recording"
	"github.com/WangYihang/Platypus/internal/storage"
)

// SSHHosts is what the SSH connections of a server share.
type SSHHosts struct {
	links   *core.AgentLinkService
	tunnels *Tunnels // tells them too when to check
	recs    *recording.Manager
}

// NewSSHHosts returns them; recs may be nil.
func NewSSHHosts(links *core.AgentLinkService, tunnels *Tunnels, recs *recording.Manager) *SSHHosts {
	return &SSHHosts{links: links, tunnels: tunnels, recs: recs}
}

// records says whether a terminal of SSH that begins now is recorded.
func (h *SSHHosts) records() bool { return h.recs != nil && h.recs.Enabled() }

const (
	sshTurnedOff = "ssh is turned off in this project: a project admin can turn it on in its settings"
	sshTooOld    = "the agent of this host is too old for ssh: upgrade the agent"
)

// SSHRequest names the host of an SSH connection.
type SSHRequest struct {
	HostTarget
	// User is the one that the person gave to ssh, or empty.
	User string
}

func (r *SSHRequest) scope() Scope { return Scope{Host: &r.HostTarget} }

// SSHPolicyView is what a project says about ssh.
type SSHPolicyView struct {
	Enabled bool
	// Recorded: a terminal of ssh that is opened now is recorded.
	Recorded bool
}

// SetSSHPolicyRequest turns ssh on or off in a project.
type SetSSHPolicyRequest struct {
	Project string
	Enabled *bool
}

func (r *SetSSHPolicyRequest) scope() Scope { return Scope{Project: r.Project} }

func (s *Service) registerSSH() {
	s.OpenSSH = define(s, Spec{
		Name: "open_ssh", Action: authz.HostsExec, Reach: ReachHost, HostUser: HostUserRuns, SideEffect: Destructive,
		Audit: &AuditSpec{Category: storage.CategorySession, Action: "ssh.open"},
	}, s.openSSH)
	s.GetSSHPolicy = define(s, Spec{Name: "get_ssh_policy", Action: authz.ProjectsRead, Reach: ReachNoHosts}, s.getSSHPolicy)
	s.SetSSHPolicy = define(s, Spec{
		Name: "set_ssh_policy", Action: authz.ProjectsSettings, Reach: ReachRefused, SideEffect: Destructive,
		Audit: &AuditSpec{Category: storage.CategorySession, Action: "ssh.policy.set", Target: TargetProject},
	}, s.setSSHPolicy)
}

func (s *Service) needSSH() (*SSHHosts, error) {
	if s.ssh == nil {
		return nil, Errorf(apierror.CodeNotConfigured, "ssh is not configured")
	}
	return s.ssh, nil
}

// openSSH returns once the agent speaks SSH. So the activity log has a
// connection only if there is one, and else the reason, as a code for the page.
func (s *Service) openSSH(ctx context.Context, c *Call, req *SSHRequest) (*SSH, error) {
	conn, err := s.newSSH(ctx, c)
	if err == nil {
		err = conn.connect(ctx, req.User)
	}
	if err != nil {
		if e, ok := errors.AsType[*Error](err); ok {
			c.setMeta("refused", string(e.Kind))
		}
		return nil, err
	}
	return conn, nil
}

func (s *Service) newSSH(ctx context.Context, c *Call) (*SSH, error) {
	hosts, err := s.needSSH()
	if err != nil {
		return nil, err
	}
	agentID, err := needAgent(c)
	if err != nil {
		return nil, err
	}
	on, err := s.db.Projects().SSHEnabled(ctx, c.Host.ProjectID)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "read the ssh setting", Err: err}
	}
	if !on {
		c.setOutcome(storage.OutcomeDenied, sshTurnedOff)
		return nil, Errorf(apierror.CodeConflict, "%s", sshTurnedOff)
	}
	if hosts.links == nil {
		return nil, Errorf(apierror.CodeNotConfigured, "agent links not configured")
	}
	sess, ok := hosts.links.Get(agentID)
	if !ok {
		return nil, Errorf(apierror.CodeOffline, "agent %s not connected", agentID)
	}
	if !plugincompat.Resolve(c.Host.AgentSupport).HasFeature(plugincompat.FeatureSSH) {
		return nil, Errorf(apierror.CodeNeedsAgentUpgrade, "%s", sshTooOld)
	}
	if err := s.mayAct(ctx); err != nil {
		return nil, err
	}
	conn := &SSH{
		hostLink: hostLink{hosts.links, sess, agentID}, Host: c.Host, hosts: hosts, caller: *c.Caller, as: c.hostAs(),
		opened: time.Now(), poke: newPoke(), recordings: map[uint32]*recording.Session{},
	}
	access := s.newUsedAccess(c, storage.WorkSSH)
	allowed := access.check
	access.check = func(ctx context.Context) error {
		if err := allowed(ctx); err != nil {
			return err
		}
		if on, err := s.db.Projects().SSHEnabled(ctx, conn.Host.ProjectID); err != nil || on {
			return err
		}
		return &accessEnd{TunnelTurnedOff}
	}
	access.now = conn.poke
	conn.hostAccess = access
	return conn, nil
}

func (s *Service) getSSHPolicy(ctx context.Context, c *Call, _ *ProjectRequest) (*SSHPolicyView, error) {
	hosts, err := s.needSSH()
	if err != nil {
		return nil, err
	}
	on, err := s.db.Projects().SSHEnabled(ctx, c.Resource.ProjectID)
	if err != nil {
		return nil, lookupError(err, "project", "read the ssh setting")
	}
	return &SSHPolicyView{Enabled: on, Recorded: hosts.records()}, nil
}

func (s *Service) setSSHPolicy(ctx context.Context, c *Call, req *SetSSHPolicyRequest) (*SSHPolicyView, error) {
	hosts, err := s.needSSH()
	if err != nil {
		return nil, err
	}
	if req.Enabled == nil {
		return nil, Errorf(apierror.CodeInvalidArgument, "send enabled")
	}
	c.setMeta("enabled", *req.Enabled)
	if err := projectUpdated(s.db.Projects().SetSSHEnabled(ctx, c.Resource.ProjectID, *req.Enabled)); err != nil {
		return nil, err
	}
	hosts.tunnels.Recheck()
	return s.getSSHPolicy(ctx, c, nil)
}
