package operations

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/forward"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/optoken"
	"github.com/WangYihang/Platypus/internal/plugincompat"
	"github.com/WangYihang/Platypus/internal/storage"
)

const (
	// tunnelCodeLife is how long a code waits for the CLI.
	tunnelCodeLife = time.Minute
	// maxTunnelTargetList bounds what a project may list.
	maxTunnelTargetList = 200
)

// Modes of a tunnel, for the activity log: fixed targets (-L) or SOCKS (-D).
const (
	TunnelModePorts = "ports"
	TunnelModeSOCKS = "socks"
)

// OpenTunnelRequest asks for a tunnel through a host.
type OpenTunnelRequest struct {
	HostTarget
	Mode string
}

func (r *OpenTunnelRequest) scope() Scope { return Scope{Host: &r.HostTarget} }

// NewTunnel is a tunnel to connect, once, with Code before ExpiresAt.
type NewTunnel struct {
	ID        string
	Code      string
	ExpiresAt time.Time
}

// ConnectTunnelRequest connects a tunnel. Bind is where the CLI says that it
// listens.
type ConnectTunnelRequest struct {
	ID   string
	Code string
	Bind string
}

func (*ConnectTunnelRequest) scope() Scope { return Scope{} }

// TunnelRequest names a tunnel of a project.
type TunnelRequest struct {
	Project string
	ID      string
}

func (r *TunnelRequest) scope() Scope {
	return Scope{Project: r.Project, Object: &ObjectRef{Kind: ObjectTunnel, ID: r.ID}}
}

// TunnelList are open tunnels, the oldest first.
type TunnelList struct{ Tunnels []*storage.Tunnel }

// TunnelTarget is an entry of a project's list. Metadata: it opens a cloud
// metadata service, and with it the machine's cloud credentials.
type TunnelTarget struct {
	Target   string `json:"target"`
	Metadata bool   `json:"metadata"`
}

// TunnelPolicyView is what a project says about port forwarding.
type TunnelPolicyView struct {
	// ServerEnabled is the switch of the server.
	ServerEnabled bool
	Enabled       bool
	Targets       []TunnelTarget
}

// SetTunnelPolicyRequest replaces both: neither may be left out.
type SetTunnelPolicyRequest struct {
	Project string
	Enabled *bool
	Targets *[]string
}

func (r *SetTunnelPolicyRequest) scope() Scope { return Scope{Project: r.Project} }

func tunnelAudit(action string, target AuditTarget) *AuditSpec {
	return &AuditSpec{Category: storage.CategoryTunnel, Action: action, Target: target}
}

func (s *Service) registerTunnels() {
	s.OpenTunnel = define(s, Spec{
		Name: "open_tunnel", Action: authz.TunnelsOpen, Reach: ReachHost, SideEffect: Destructive, Audit: tunnelAudit("tunnel.open", TargetAgent),
	}, s.openTunnel)
	// The code is the credential. It stands for whoever opened the tunnel,
	// whose access is checked here again.
	s.ConnectTunnel = define(s, Spec{
		Name: "connect_tunnel", Action: authz.Public, Reach: ReachNoHosts, SideEffect: Destructive, Audit: tunnelAudit("tunnel.connect", TargetAgent),
	}, s.connectTunnel)
	// Whoever is in the project sees and ends their own tunnels, with a token
	// that has tunnels:open; those of others take projects:settings.
	s.ListTunnels = define(s, Spec{Name: "list_tunnels", Action: authz.ProjectsRead, Reach: ReachFiltered}, s.listTunnels)
	s.EndTunnel = define(s, Spec{
		Name: "end_tunnel", Action: authz.ProjectsRead, Reach: ReachHost, SideEffect: Destructive, Audit: tunnelAudit("tunnel.end", TargetProject),
	}, s.endTunnel)
	s.GetTunnelPolicy = define(s, Spec{Name: "get_tunnel_policy", Action: authz.ProjectsRead, Reach: ReachNoHosts}, s.getTunnelPolicy)
	s.SetTunnelPolicy = define(s, Spec{
		Name: "set_tunnel_policy", Action: authz.ProjectsSettings, Reach: ReachRefused, SideEffect: Destructive, Audit: tunnelAudit("tunnel.policy.set", TargetProject),
	}, s.setTunnelPolicy)
}

func (s *Service) needTunnels() (*Tunnels, error) {
	if s.tunnels == nil {
		return nil, Errorf(apierror.CodeNotConfigured, "port forwarding is not configured")
	}
	return s.tunnels, nil
}

// scopeWritten refuses a token whose scopes do not name action. Older tokens
// may do elsewhere what their owner may: this action came after them.
func scopeWritten(p *authz.Principal, action authz.Action) error {
	if !p.Token || slices.Contains(p.Scopes, string(action)) {
		return nil
	}
	return fromAuthz(&authz.Denied{Kind: authz.ErrForbidden, Msg: "the token needs the scope " + string(action), Permission: action})
}

func (s *Service) openTunnel(ctx context.Context, c *Call, req *OpenTunnelRequest) (*NewTunnel, error) {
	ts, err := s.needTunnels()
	if err != nil {
		return nil, err
	}
	if err := scopeWritten(&c.Caller.Principal, authz.TunnelsOpen); err != nil {
		return nil, err
	}
	if req.Mode != TunnelModePorts && req.Mode != TunnelModeSOCKS {
		return nil, Errorf(apierror.CodeInvalidArgument, "mode must be %s or %s", TunnelModePorts, TunnelModeSOCKS)
	}
	c.setMeta("mode", req.Mode)
	if _, err := needAgent(c); err != nil {
		return nil, err
	}
	code, now := rand.Text(), time.Now()
	row := &storage.Tunnel{
		ID: uuid.NewString(), ProjectID: c.Resource.ProjectID, HostID: c.Host.ID,
		UserID: c.Caller.UserID, TokenID: c.Caller.TokenID, IsToken: c.Caller.Token, SecretID: c.Caller.Secret, Mode: req.Mode,
		CodeHash: tunnelCodeHash(code), CodeExpiresAtMs: now.Add(tunnelCodeLife).UnixMilli(), CreatedAtMs: now.UnixMilli(),
	}
	if err := ts.refuse(ctx, c, row); err != nil {
		return nil, err
	}
	if _, err := connectingLink(ts.links, c.Host); err != nil {
		return nil, err
	}
	if err := s.db.Tunnels().Create(ctx, row); err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "store tunnel", Err: err}
	}
	c.setMeta("tunnel", row.ID)
	return &NewTunnel{ID: row.ID, Code: code, ExpiresAt: time.UnixMilli(row.CodeExpiresAtMs).UTC()}, nil
}

// connectingLink is the link of a host whose agent connects to ports.
func connectingLink(links *core.AgentLinkService, host *storage.Host) (*link.Session, error) {
	if !plugincompat.Resolve(host.AgentSupport).HasFeature(plugincompat.FeatureTCPConnect) {
		return nil, Errorf(apierror.CodeUnsupported, "the agent of this host does not forward ports: it is too old, or it was started with --no-forwarding")
	}
	if links == nil {
		return nil, Errorf(apierror.CodeNotConfigured, "agent links not configured")
	}
	sess, ok := links.Get(host.AgentID)
	if !ok {
		return nil, Errorf(apierror.CodeOffline, "agent %s not connected", host.AgentID)
	}
	return sess, nil
}

// refuse says why the switches or the limits do not allow one more tunnel.
func (ts *Tunnels) refuse(ctx context.Context, c *Call, row *storage.Tunnel) error {
	rules, err := ts.rules(ctx, row.ProjectID)
	if err != nil {
		return &Error{Kind: apierror.CodeInternal, Msg: "read port forwarding settings", Err: err}
	}
	last := *row // whatever the clocks of the other replicas say
	last.CreatedAtMs = math.MaxInt64
	before, err := ts.db.Tunnels().Before(ctx, &last, time.Now())
	if err != nil {
		return &Error{Kind: apierror.CodeInternal, Msg: "count tunnels", Err: err}
	}
	why := rules.off()
	if why == "" {
		why = rules.full(before)
	}
	if why == "" {
		return nil
	}
	c.setOutcome(storage.OutcomeDenied, why)
	return Errorf(apierror.CodeConflict, "%s", why)
}

func tunnelCodeHash(code string) string {
	sum := sha256.Sum256([]byte(code))
	return hex.EncodeToString(sum[:])
}

func (s *Service) connectTunnel(ctx context.Context, c *Call, req *ConnectTunnelRequest) (*Tunnel, error) {
	c.skipAudit() // until it is known whose tunnel it is
	ts, err := s.needTunnels()
	if err != nil {
		return nil, err
	}
	if req.Code == "" {
		return nil, Errorf(apierror.CodeInvalidArgument, "send the code of the tunnel as a bearer token")
	}
	row, err := s.db.Tunnels().Connect(ctx, req.ID, tunnelCodeHash(req.Code), time.Now())
	if errors.Is(err, storage.ErrNotFound) {
		return nil, Errorf(apierror.CodeUnauthenticated, "the code is wrong, too old or was used before")
	}
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "connect tunnel", Err: err}
	}
	c.noAudit = false
	c.setProject(row.ProjectID)
	c.setMeta("tunnel", row.ID)
	c.setMeta("mode", row.Mode)
	c.setMeta("bind", TruncateForAudit(req.Bind, 256))
	c.Caller.Principal = authz.Principal{UserID: row.UserID, TokenID: row.TokenID, Token: row.IsToken, Secret: row.SecretID}
	var t *Tunnel
	if err = s.mayConnect(ctx, c.Caller); err == nil {
		t, err = s.startTunnel(ctx, c, ts, row)
	}
	if err != nil {
		if derr := s.db.Tunnels().Delete(context.WithoutCancel(ctx), row.ID); derr != nil && !errors.Is(derr, storage.ErrNotFound) {
			err = errors.Join(err, derr)
		}
		return nil, err
	}
	return t, nil
}

// mayConnect refuses the code of a tunnel at an address that the token it
// was opened with may not be used from.
func (s *Service) mayConnect(ctx context.Context, caller *Caller) error {
	if !caller.Token {
		return nil
	}
	pat, err := s.db.AuthTokens().GetPAT(ctx, caller.TokenID)
	switch {
	case errors.Is(err, storage.ErrNotFound):
		return Errorf(apierror.CodeUnauthenticated, "the access token of the tunnel is gone")
	case err != nil:
		return &Error{Kind: apierror.CodeInternal, Msg: "look up token", Err: err}
	case !pat.SecretWorks(caller.Secret, time.Now()):
		return Errorf(apierror.CodeUnauthenticated, "the secret that the tunnel was opened with has ended")
	case !optoken.AllowsFrom(pat.Addresses, caller.IP):
		return Errorf(apierror.CodeForbidden, "the access token of the tunnel may not be used from %s", caller.IP)
	}
	return nil
}

func (s *Service) startTunnel(ctx context.Context, c *Call, ts *Tunnels, row *storage.Tunnel) (*Tunnel, error) {
	host, err := s.db.Hosts().GetByID(ctx, row.HostID)
	if err != nil {
		return nil, lookupError(err, "host", "look up host")
	}
	c.Host = host
	sess, ok := ts.links.Get(host.AgentID)
	if !ok {
		return nil, Errorf(apierror.CodeOffline, "agent %s not connected", host.AgentID)
	}
	t := s.newTunnel(row, host, c.Caller, sess)
	var end *accessEnd
	var denied *authz.Denied
	switch err := t.checkOnce(ctx); {
	case errors.As(err, &end):
		why := "the tunnel ended: " + end.reason
		c.setOutcome(storage.OutcomeDenied, why)
		return nil, Errorf(apierror.CodeConflict, "%s", why)
	case errors.As(err, &denied):
		return nil, fromAuthz(err)
	case err != nil:
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "check tunnel", Err: err}
	}
	return t, nil
}

func (s *Service) listTunnels(ctx context.Context, c *Call, _ *ProjectRequest) (*TunnelList, error) {
	all, err := s.allowed(ctx, c, authz.ProjectsSettings)
	if err != nil {
		return nil, err
	}
	of := c.Caller.UserID
	if all {
		of = ""
	}
	list, err := s.db.Tunnels().List(ctx, c.visible(), c.Resource.ProjectID, of)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "list tunnels", Err: err}
	}
	return &TunnelList{Tunnels: list}, nil
}

func (s *Service) endTunnel(ctx context.Context, c *Call, _ *TunnelRequest) (*Done, error) {
	row := c.Object.(*storage.Tunnel)
	c.setTarget("tunnel", row.ID, row.ID)
	// In a browser everyone ends their own; a token needs a permission for it.
	own := row.UserID == c.Caller.UserID
	if !own || c.Caller.Token {
		all, err := s.allowed(ctx, c, authz.ProjectsSettings)
		if err != nil {
			return nil, err
		}
		if !all {
			needs := authz.ProjectsSettings
			if own {
				needs = authz.TunnelsOpen
			}
			if err := s.mayInProject(ctx, c.Caller, needs, c.Resource.ProjectID); err != nil {
				return nil, fromAuthz(err)
			}
		}
	}
	if err := s.db.Tunnels().Delete(ctx, row.ID); err != nil {
		return nil, lookupError(err, ObjectTunnel, "end tunnel")
	}
	s.tunnels.Recheck()
	return &Done{}, nil
}

func (s *Service) getTunnelPolicy(ctx context.Context, c *Call, _ *ProjectRequest) (*TunnelPolicyView, error) {
	ts, err := s.needTunnels()
	if err != nil {
		return nil, err
	}
	rules, err := ts.rules(ctx, c.Resource.ProjectID)
	if err != nil {
		return nil, lookupError(err, "project", "read port forwarding settings")
	}
	v := &TunnelPolicyView{ServerEnabled: rules.Enabled, Enabled: rules.project.Enabled, Targets: []TunnelTarget{}}
	for _, target := range rules.project.Targets {
		t, err := forward.ParseTarget(target)
		v.Targets = append(v.Targets, TunnelTarget{Target: target, Metadata: err == nil && t.CoversMetadata()})
	}
	return v, nil
}

func (s *Service) setTunnelPolicy(ctx context.Context, c *Call, req *SetTunnelPolicyRequest) (*TunnelPolicyView, error) {
	if req.Enabled == nil || req.Targets == nil {
		return nil, Errorf(apierror.CodeInvalidArgument, "send enabled and targets")
	}
	if len(*req.Targets) > maxTunnelTargetList {
		return nil, Errorf(apierror.CodeInvalidArgument, "a project may list %d targets", maxTunnelTargetList)
	}
	var targets []string
	for _, target := range *req.Targets {
		target = strings.TrimSpace(target)
		if _, err := forward.ParseTarget(target); err != nil {
			return nil, Errorf(apierror.CodeInvalidArgument, "%s", err.Error())
		}
		targets = append(targets, target)
	}
	c.setMeta("enabled", *req.Enabled)
	c.setMeta("targets", targets)
	pid := c.Resource.ProjectID
	if err := projectUpdated(s.db.Tunnels().SetPolicy(ctx, pid, &storage.TunnelPolicy{Enabled: *req.Enabled, Targets: targets})); err != nil {
		return nil, err
	}
	s.tunnels.Recheck()
	return s.getTunnelPolicy(ctx, c, nil)
}
