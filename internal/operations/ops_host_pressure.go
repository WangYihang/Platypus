package operations

import (
	"cmp"
	"context"
	"slices"
	"time"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/storage"
)

const (
	// oomKillsShown is how many kills an answer lists.
	oomKillsShown = 100
	// servicesShown is how many services a point has.
	servicesShown = 10
)

// ServiceUsage is what a service used at most in a step (#450).
type ServiceUsage struct {
	Name      string  `json:"name" jsonschema:"Systemd unit, container id (12 characters) or program. Untrusted text from the host."`
	Container bool    `json:"container,omitempty"`
	CPU       float64 `json:"cpu" jsonschema:"Percent of all processors together."`
	Memory    float64 `json:"memory" jsonschema:"Percent of the host's memory, without what it shares."`
}

// OomKill is a process the kernel ended because memory ran out (#450).
type OomKill struct {
	At          int64  `json:"at" jsonschema:"Unix time."`
	Process     string `json:"process,omitempty" jsonschema:"Untrusted text from the host. Absent when the agent may not read the kernel's log."`
	PID         int64  `json:"pid,omitempty"`
	MemoryBytes int64  `json:"memory_bytes,omitempty" jsonschema:"What the process had in memory."`
	Service     string `json:"service,omitempty" jsonschema:"Systemd unit or container id (12 characters) it belonged to."`
	Container   bool   `json:"container,omitempty"`
	// ServiceLimit: the service reached its own limit.
	ServiceLimit bool  `json:"service_limit,omitempty" jsonschema:"True when the service reached its own memory limit, not the host."`
	Count        int64 `json:"count" jsonschema:"Processes ended: above 1 only when nothing else is known about them."`
}

func (s *Service) oomKills(ctx context.Context, hostID string, since, until time.Time) ([]OomKill, error) {
	kills, err := s.db.OomKills().List(ctx, hostID, since, until, oomKillsShown)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "load out-of-memory kills", Err: err}
	}
	out := make([]OomKill, len(kills))
	for i, k := range kills {
		out[i] = OomKill{
			At: k.At.Unix(), Process: k.Process, PID: k.PID, MemoryBytes: k.MemoryBytes,
			Service: k.Service, Container: k.Container, ServiceLimit: k.ServiceLimit, Count: max(k.Kills, 1),
		}
	}
	return out, nil
}

// servicesView are the services that used most of processor or memory.
func servicesView(all []storage.ServiceUsage) []ServiceUsage {
	out := make([]ServiceUsage, len(all))
	for i, s := range all {
		out[i] = ServiceUsage(s)
	}
	slices.SortStableFunc(out, func(a, b ServiceUsage) int {
		return cmp.Compare(max(b.CPU, b.Memory), max(a.CPU, a.Memory))
	})
	return out[:min(len(out), servicesShown)]
}
