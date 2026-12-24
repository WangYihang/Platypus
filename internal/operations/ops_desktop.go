package operations

import (
	"context"
	"time"

	"github.com/WangYihang/Platypus/internal/activity"
	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/forward"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/storage"
)

// PROTOTYPE of docs/design/remote-desktop.md (#645), not to be merged. It has
// the check, the watch over the access and the activity rows of a terminal. It
// has no permission, no switches and no limits of its own.

// DesktopRequest names the host and the protocol of its desktop.
type DesktopRequest struct {
	HostTarget
	Protocol string `json:"protocol"`
	Port     uint16 `json:"port,omitempty"`
}

func (r *DesktopRequest) scope() Scope { return Scope{Host: &r.HostTarget} }

// Desktop is an authorized way to one port of the host itself.
type Desktop struct {
	Host   *storage.Host
	port   uint16
	sess   *link.Session
	caller Caller
	opened time.Time
	*hostAccess
}

// Dial has the agent connect to the desktop's port on the host's loopback.
// The connection ends with ctx.
func (d *Desktop) Dial(ctx context.Context) (*forward.Conn, string, error) {
	return forward.Open(ctx, d.sess, "127.0.0.1", d.port, forward.Grant{ThisHost: true}, "desktop-"+d.Host.AgentID)
}

// Closed writes the desktop.close row.
func (d *Desktop) Closed(ctx context.Context, sent, received int64, err error) {
	dur, pid := time.Since(d.opened).Milliseconds(), d.Host.ProjectID
	in := activity.Input{
		ProjectID: &pid, Category: storage.CategorySession, Action: "desktop.close", TargetType: "agent", TargetID: d.Host.AgentID,
		TargetLabel: d.Host.Hostname, Outcome: storage.OutcomeSuccess, DurationMs: &dur, At: time.Now().UTC(),
		Meta: map[string]any{"bytes_sent": sent, "bytes_received": received, "reason": AccessEndReason(ctx)},
	}
	setActor(&in, &d.caller)
	if err != nil {
		in.Outcome, in.Error = storage.OutcomeError, err.Error()
	}
	activity.Record(in)
}

func (s *Service) registerDesktop() {
	s.OpenDesktop = define(s, Spec{
		Name: "open_desktop", Action: authz.HostsExec, SideEffect: Destructive,
		Audit: &AuditSpec{Category: storage.CategorySession, Action: "desktop.open"},
	}, s.openDesktop)
}

func (s *Service) openDesktop(_ context.Context, c *Call, req *DesktopRequest) (*Desktop, error) {
	agentID, err := needAgent(c)
	if err != nil {
		return nil, err
	}
	port, known := map[string]uint16{"vnc": 5900, "rdp": 3389}[req.Protocol]
	if !known {
		return nil, Errorf(apierror.CodeInvalidArgument, "protocol must be vnc or rdp")
	}
	if req.Port != 0 {
		port = req.Port
	}
	sess, ok := s.links.Get(agentID)
	if !ok {
		return nil, Errorf(apierror.CodeOffline, "agent %s not connected", agentID)
	}
	c.setMeta("protocol", req.Protocol)
	c.setMeta("port", port)
	return &Desktop{Host: c.Host, port: port, sess: sess, caller: *c.Caller, opened: time.Now(), hostAccess: s.newHostAccess(c)}, nil
}
