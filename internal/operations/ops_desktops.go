package operations

import (
	"context"
	"crypto/rand"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/rdp"
	"github.com/WangYihang/Platypus/internal/storage"
)

// maxDesktopPorts bounds what a project may list.
const maxDesktopPorts = 20

// DesktopRequest names a desktop by the host and its port.
type DesktopRequest struct {
	HostTarget
	Protocol string
	Port     string
	// Recorded is what the user was told, or "".
	Recorded string
	// Certificate is the SHA-256 of the one that the user accepts, or "".
	Certificate string
}

func (r *DesktopRequest) scope() Scope { return Scope{Host: &r.HostTarget} }

// DesktopPolicyView is what a project says about remote desktops.
type DesktopPolicyView struct {
	// ServerEnabled is the switch of the server.
	ServerEnabled bool
	Enabled       bool
	Clipboard     bool
	// Recorded: a desktop that is opened now is recorded, as recording is on for
	// the server.
	Recorded bool
	Ports    []string // protocol:port
}

// SetDesktopPolicyRequest replaces all three: none may be left out.
type SetDesktopPolicyRequest struct {
	Project            string
	Enabled, Clipboard *bool
	Ports              *[]string
}

func (r *SetDesktopPolicyRequest) scope() Scope { return Scope{Project: r.Project} }

func (s *Service) registerDesktops() {
	s.OpenDesktop = define(s, Spec{
		Name: "open_desktop", Action: authz.DesktopsOpen, Reach: ReachHost, SideEffect: Destructive,
		Audit: &AuditSpec{Category: storage.CategorySession, Action: "desktop.open"},
	}, s.openDesktop)
	s.GetDesktopPolicy = define(s, Spec{Name: "get_desktop_policy", Action: authz.ProjectsRead, Reach: ReachNoHosts}, s.getDesktopPolicy)
	s.SetDesktopPolicy = define(s, Spec{
		Name: "set_desktop_policy", Action: authz.ProjectsSettings, Reach: ReachRefused, SideEffect: Destructive,
		Audit: &AuditSpec{Category: storage.CategorySession, Action: "desktop.policy.set", Target: TargetProject},
	}, s.setDesktopPolicy)
}

func (s *Service) needDesktops() (*Desktops, error) {
	if s.desktops == nil {
		return nil, Errorf(apierror.CodeNotConfigured, "remote desktop is not configured")
	}
	return s.desktops, nil
}

// records says whether a desktop that is opened now is recorded.
func (ds *Desktops) records() bool { return ds.recs != nil && ds.recs.Enabled() }

// parseDesktopPort reads protocol:port.
func parseDesktopPort(text string) (protocol string, port uint16, err error) {
	protocol, digits, _ := strings.Cut(text, ":")
	n, perr := strconv.ParseUint(digits, 10, 16)
	if protocol != DesktopVNC && protocol != DesktopRDP || perr != nil || n == 0 {
		return "", 0, Errorf(apierror.CodeInvalidArgument, "a desktop is named like vnc:5900 or rdp:3389, not %q", TruncateForAudit(text, 64))
	}
	return protocol, uint16(n), nil
}

func (s *Service) openDesktop(ctx context.Context, c *Call, req *DesktopRequest) (*Desktop, error) {
	ds, err := s.needDesktops()
	if err != nil {
		return nil, err
	}
	if err := scopeWritten(&c.Caller.Principal, authz.DesktopsOpen); err != nil {
		return nil, err
	}
	protocol, port, err := parseDesktopPort(req.Protocol + ":" + req.Port)
	if err != nil {
		return nil, err
	}
	c.setMeta("protocol", protocol)
	c.setMeta("port", port)
	agentID, err := needAgent(c)
	if err != nil {
		return nil, err
	}
	rules, err := ds.rules(ctx, c.Resource.ProjectID)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "read remote desktop settings", Err: err}
	}
	if why := rules.refuse(protocol, port); why != "" {
		c.setOutcome(storage.OutcomeDenied, why)
		return nil, Errorf(apierror.CodeConflict, "%s", why)
	}
	recorded := ds.records()
	c.setMeta("recorded", recorded)
	sess, err := connectingLink(ds.links, c.Host)
	if err != nil {
		return nil, err
	}
	if err := s.mayAct(ctx); err != nil {
		return nil, err
	}
	if !ds.take(c.Caller.UserID) {
		why := "you have " + strconv.Itoa(maxUserDesktops) + " open desktops, as many as a user may have"
		c.setOutcome(storage.OutcomeDenied, why)
		return nil, Errorf(apierror.CodeConflict, "%s", why)
	}
	d := &Desktop{
		hostLink: hostLink{ds.links, sess, agentID}, Host: c.Host, ds: ds, protocol: protocol, port: port,
		clipboard: rules.project.Clipboard, caller: *c.Caller, opened: time.Now(), poke: newPoke(), recorded: recorded, told: req.Recorded,
		accepts: req.Certificate, client: desktopClient(),
	}
	d.hostAccess = d.watched(s.newUsedAccess(c, storage.WorkDesktop))
	return d, nil
}

// desktopClient names one connection. The agent finds the session of Windows by
// it, so nobody may guess it.
func desktopClient() string {
	return "platypus-" + strings.ToLower(rand.Text()[:rdp.MaxClientName-len("platypus-")])
}

func (s *Service) getDesktopPolicy(ctx context.Context, c *Call, _ *ProjectRequest) (*DesktopPolicyView, error) {
	ds, err := s.needDesktops()
	if err != nil {
		return nil, err
	}
	rules, err := ds.rules(ctx, c.Resource.ProjectID)
	if err != nil {
		return nil, lookupError(err, "project", "read remote desktop settings")
	}
	p := rules.project
	return &DesktopPolicyView{ServerEnabled: rules.server, Enabled: p.Enabled, Clipboard: p.Clipboard, Recorded: ds.records(), Ports: append([]string{}, p.Ports...)}, nil
}

func (s *Service) setDesktopPolicy(ctx context.Context, c *Call, req *SetDesktopPolicyRequest) (*DesktopPolicyView, error) {
	ds, err := s.needDesktops()
	if err != nil {
		return nil, err
	}
	if req.Enabled == nil || req.Clipboard == nil || req.Ports == nil {
		return nil, Errorf(apierror.CodeInvalidArgument, "send enabled, clipboard and ports")
	}
	if len(*req.Ports) > maxDesktopPorts {
		return nil, Errorf(apierror.CodeInvalidArgument, "a project may list %d desktops", maxDesktopPorts)
	}
	p := &storage.DesktopPolicy{Enabled: *req.Enabled, Clipboard: *req.Clipboard}
	for _, text := range *req.Ports {
		protocol, port, err := parseDesktopPort(strings.TrimSpace(text))
		if err != nil {
			return nil, err
		}
		if name := desktopPort(protocol, port); !slices.Contains(p.Ports, name) {
			p.Ports = append(p.Ports, name)
		}
	}
	c.setMeta("enabled", p.Enabled)
	c.setMeta("clipboard", p.Clipboard)
	c.setMeta("ports", p.Ports)
	if err := projectUpdated(s.db.Projects().SetDesktopPolicy(ctx, c.Resource.ProjectID, p)); err != nil {
		return nil, err
	}
	ds.tunnels.Recheck()
	return s.getDesktopPolicy(ctx, c, nil)
}
