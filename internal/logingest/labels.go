package logingest

import (
	"context"
	"log/slog"
	"time"

	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/logfwd"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// Labels identify where a forwarded line came from. The server fills
// them from its own records (the agent's certificate and hosts row),
// never from the agent's lines.
type Labels struct {
	ProjectID    string
	HostID       string
	Hostname     string
	AgentID      string
	AgentVersion string
}

// Normalized bounds every label (see logfwd.NormalizeLabel); host
// names are lower-cased. Empty values become "unknown" so a label is
// always present.
func (l Labels) Normalized() Labels {
	return Labels{
		ProjectID:    orUnknown(logfwd.NormalizeLabel(l.ProjectID, false)),
		HostID:       orUnknown(logfwd.NormalizeLabel(l.HostID, false)),
		Hostname:     orUnknown(logfwd.NormalizeLabel(l.Hostname, true)),
		AgentID:      orUnknown(logfwd.NormalizeLabel(l.AgentID, false)),
		AgentVersion: orUnknown(logfwd.NormalizeLabel(l.AgentVersion, false)),
	}
}

func orUnknown(s string) string {
	if s == "" {
		return "unknown"
	}
	return s
}

// Keys of the labels on every forwarded line in the server's output.
const (
	KeyService      = "service"
	KeySource       = "source"
	KeyProject      = "project"
	KeyHostID       = "host_id"
	KeyHostname     = "hostname"
	KeyAgentID      = "agent_id"
	KeyAgentVersion = "agent_version"
	KeyPlugin       = "plugin"
	KeyAgentTime    = "agent_time"
	KeyAttrs        = "attrs"
	// ServiceAgent is the service label of forwarded lines.
	ServiceAgent = "platypus-agent"
)

// Attrs are the slog attributes a forwarded line is written with.
func (l Labels) Attrs(rec *v2pb.LogRecord) []slog.Attr {
	attrs := []slog.Attr{
		slog.String(KeyService, ServiceAgent),
		slog.String(KeySource, sourceName(rec.GetSource())),
		slog.String(KeyProject, l.ProjectID),
		slog.String(KeyHostID, l.HostID),
		slog.String(KeyHostname, l.Hostname),
		slog.String(KeyAgentID, l.AgentID),
		slog.String(KeyAgentVersion, l.AgentVersion),
	}
	if rec.GetPluginId() != "" {
		attrs = append(attrs, slog.String(KeyPlugin, rec.GetPluginId()))
	}
	attrs = append(attrs, slog.Time(KeyAgentTime, time.Unix(0, rec.GetUnixNano()).UTC()))
	if len(rec.GetAttrs()) > 0 {
		attrs = append(attrs, slog.Any(KeyAttrs, rec.GetAttrs()))
	}
	return attrs
}

// Emit writes rec to the server's forwarded-line logger (stdout JSON,
// the log file when configured, and the OTLP export when on) at the
// line's own level.
func Emit(ctx context.Context, l Labels, rec *v2pb.LogRecord) {
	log.Forwarded().LogAttrs(ctx, logfwd.SlogLevel(rec.GetLevel()), rec.GetMessage(), l.Attrs(rec)...)
}
