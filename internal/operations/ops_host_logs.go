package operations

import (
	"context"
	"time"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/logfwd"
	"github.com/WangYihang/Platypus/internal/logingest"
	"github.com/WangYihang/Platypus/internal/plugincompat"
	"github.com/WangYihang/Platypus/internal/storage"
)

// The recent log lines a host's agent forwarded, out of the
// server's in-memory window, and the project's forwarding level. Host
// and plugin logs can carry operational detail the rest of the host
// view does not show, so they need hosts:logs.

// HostLogSource is the server's window of forwarded log lines
// (*logingest.Hub).
type HostLogSource interface {
	Recent(agentID string, q logingest.Query) []logingest.Entry
	Status(agentID string) logingest.Status
	Counts(agentID string) map[string]int
	Since() time.Time
}

// HostLogsRequest reads a host's newest forwarded lines, oldest
// first: at most Limit (0, or more than the window holds: the whole
// window), only Plugin's when set, only Source's ("agent" or
// "plugin") when set.
type HostLogsRequest struct {
	HostTarget
	Limit  int    `json:"limit,omitempty"`
	Plugin string `json:"plugin,omitempty"`
	Source string `json:"source,omitempty"`
	// Relay, when set, is offered the host's agent once the caller is
	// authorized: it returns true when it served the request from the
	// replica that holds the agent's link, whose window has the lines.
	Relay func(agentID string) bool `json:"-"`
}

func (r *HostLogsRequest) scope() Scope { return Scope{Host: &r.HostTarget} }

// HostLogs is a host's recent lines and its forwarding state.
type HostLogs struct {
	// Relayed: Relay served the request; nothing else is set.
	Relayed bool
	Entries []logingest.Entry
	// Counts is how many lines are kept from each plugin, and from the
	// agent as "", whatever was asked for.
	Counts map[string]int
	// Since is when the server that has the lines started.
	Since time.Time
	// Supported is false for an agent that does not advertise log
	// forwarding: its window stays empty.
	Supported bool
	// Streaming is true while the agent has its log stream open.
	Streaming bool
	// Level is the project's forwarding level.
	Level logfwd.Level
}

func (s *Service) registerHostLogs() {
	s.HostLogs = define(s, Spec{Name: "host_logs", Action: authz.HostsLogs, Reach: ReachHost}, s.hostLogs)
}

func (s *Service) hostLogs(ctx context.Context, c *Call, req *HostLogsRequest) (*HostLogs, error) {
	if s.logs == nil {
		return nil, Errorf(apierror.CodeNotConfigured, "host logs not configured")
	}
	host := c.Host
	if req.Relay != nil && host.AgentID != "" && req.Relay(host.AgentID) {
		return &HostLogs{Relayed: true}, nil
	}
	out := &HostLogs{
		Entries:   []logingest.Entry{},
		Counts:    map[string]int{},
		Since:     s.logs.Since(),
		Supported: plugincompat.Resolve(host.AgentSupport).HasFeature(plugincompat.FeatureLogForward),
		Level:     ProjectLogLevel(ctx, s.db, c.Resource.ProjectID),
	}
	if host.AgentID == "" {
		return out, nil
	}
	out.Entries = s.logs.Recent(host.AgentID, logingest.Query{
		Limit:  req.Limit,
		Plugin: logfwd.NormalizeLabel(req.Plugin, true),
		Source: req.Source,
	})
	out.Counts = s.logs.Counts(host.AgentID)
	out.Streaming = s.logs.Status(host.AgentID).Streaming
	return out, nil
}

// ProjectLogLevel is the project's log-forwarding level, or the
// default when it cannot be read.
func ProjectLogLevel(ctx context.Context, db *storage.DB, projectID string) logfwd.Level {
	p, err := db.Projects().GetByID(ctx, projectID)
	if err != nil {
		return logfwd.DefaultLevel
	}
	level, err := logfwd.ParseLevel(p.LogForwardLevel)
	if err != nil {
		return logfwd.DefaultLevel
	}
	return level
}
