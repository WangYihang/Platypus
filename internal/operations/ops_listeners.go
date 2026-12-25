package operations

import (
	"context"
	"slices"
	"strings"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/inventory"
	"github.com/WangYihang/Platypus/internal/storage"
)

// What a host listens on now, and the processes behind it.
//
// Command lines are masked under the host's policy, as in the environment
// view. The names of containers are inventory data, so they need
// inventory:read as well.

// MaxListeners cuts the list for bounded origins (MCP).
const MaxListeners = 200

// HostListenersRequest asks a host what it listens on.
type HostListenersRequest struct {
	HostTarget
	Port     int    `json:"port,omitempty" jsonschema:"Only this port."`
	Exposure string `json:"exposure,omitempty" jsonschema:"Only loopback, any (all addresses) or address (one that is not loopback)."`
}

func (r *HostListenersRequest) scope() Scope { return Scope{Host: &r.HostTarget} }

// HostListeners is what a host listens on, by port.
type HostListeners struct {
	HostID    string                `json:"host_id"`
	Listeners []*inventory.Listener `json:"listeners"`
	// Total counts those that match, before the cut for MCP.
	Total int `json:"total"`
	// Incomplete: the host has more than were read.
	Incomplete bool `json:"incomplete,omitempty" jsonschema:"The host listens on more than could be read."`
	// OwnersSupported is false when the host's plugin does not look for
	// processes: an old one, or another OS than Linux.
	OwnersSupported     bool                `json:"owners_supported" jsonschema:"False when the host's plugin cannot tell which process listens."`
	UnreadableProcesses int                 `json:"unreadable_processes" jsonschema:"Processes the agent may not look into: a listener without an owner may be theirs."`
	OwnersLimited       bool                `json:"owners_limited,omitempty" jsonschema:"The host has too many open files to look at all, so owners may be missing."`
	Redaction           inventory.Redaction `json:"redaction"`
	MaskedValues        int                 `json:"masked_values,omitempty"`
}

func (s *Service) registerListeners() {
	s.ListHostListeners = define(s, Spec{
		Name:        "list_host_listeners",
		Action:      authz.RPCInvoke,
		Reach:       ReachHost,
		HostUser:    HostUserReport,
		RateLimited: true,
		Audit:       &AuditSpec{Category: storage.CategoryAgent, Action: "network.listeners", Target: TargetHost, Reads: true},
	}, s.listHostListeners)
}

func (s *Service) listHostListeners(ctx context.Context, c *Call, req *HostListenersRequest) (*HostListeners, error) {
	switch req.Exposure {
	case "", inventory.ExposureLoopback, inventory.ExposureAny, inventory.ExposureAddress:
	default:
		return nil, Errorf(apierror.CodeInvalidArgument, "exposure must be loopback, any or address")
	}
	if s.links == nil {
		return nil, Errorf(apierror.CodeNotConfigured, "agent links not configured")
	}
	pol, err := s.redactionPolicy(ctx, c, c.Host)
	if err != nil {
		return nil, err
	}
	cctx, cancel := context.WithTimeout(ctx, inventory.Timeout)
	defer cancel()
	read, err := inventory.ReadListeners(cctx, s.links, c.Host)
	if err != nil {
		return nil, collectErr(err)
	}
	list := slices.DeleteFunc(read.Items, func(l *inventory.Listener) bool {
		return (req.Port != 0 && l.Port != req.Port) || (req.Exposure != "" && l.Exposure != req.Exposure)
	})
	out := &HostListeners{
		HostID: c.Host.ID, Total: len(list), Incomplete: read.Total > 0, OwnersSupported: read.OwnersSupported,
		UnreadableProcesses: read.UnreadableProcesses, OwnersLimited: read.OwnersLimited,
	}
	if c.Caller.Origin.bounded() && len(list) > MaxListeners {
		list = list[:MaxListeners]
	}
	out.Listeners = list
	red := historyRedactor(pol)
	maskCommands(red, list, c.Caller.Origin.bounded())
	out.Redaction, out.MaskedValues = historyRedaction(red), red.Masked()
	return out, s.nameContainers(ctx, c, list)
}

// maskCommands writes the command lines that may be shown, cut if so asked.
func maskCommands(red *inventory.Redactor, list []*inventory.Listener, clip bool) {
	for _, l := range list {
		for i := range l.Owners {
			o := &l.Owners[i]
			o.Command = strings.Join(red.Cmdline(o.Args), " ")
			if clip {
				var cut bool
				o.Command, cut = clipText(o.Command, MaxSummaryCmdlineBytes)
				o.CommandTruncated = o.CommandTruncated || cut
			}
		}
	}
}

// nameContainers names the containers behind listeners, if the caller may
// see the host's containers.
func (s *Service) nameContainers(ctx context.Context, c *Call, list []*inventory.Listener) error {
	inContainer := func(o inventory.ListenerOwner) bool { return o.ContainerID != "" || o.Name == dockerProxy }
	if !slices.ContainsFunc(list, func(l *inventory.Listener) bool { return slices.ContainsFunc(l.Owners, inContainer) }) {
		return nil
	}
	may, err := s.authz.Uses(ctx, &c.Caller.Principal, authz.InventoryRead, c.Resource)
	if err != nil {
		return &Error{Kind: apierror.CodeInternal, Msg: "authorization lookup", Err: err}
	}
	if !may {
		return nil
	}
	known, err := s.everyContainer(ctx, c.Host.ID)
	if err != nil {
		return err
	}
	for _, l := range list {
		for i := range l.Owners {
			o := &l.Owners[i]
			at := slices.IndexFunc(known, func(ct *storage.Container) bool {
				return ct.ID == o.ContainerID || (o.Name == dockerProxy && publishes(ct, l))
			})
			if at >= 0 {
				o.ContainerID, o.ContainerName = known[at].ID, known[at].Name
			}
		}
	}
	return nil
}

// dockerProxy listens for the published ports of Docker's containers.
const dockerProxy = "docker-proxy"

func publishes(ct *storage.Container, l *inventory.Listener) bool {
	return ct.State == "running" && slices.ContainsFunc(ct.Ports, func(p storage.ContainerPort) bool {
		return p.HostPort == l.Port && p.Protocol == l.Protocol && (p.HostIP == l.Address || p.HostIP == "")
	})
}

func (s *Service) everyContainer(ctx context.Context, hostID string) ([]*storage.Container, error) {
	var all []*storage.Container
	for cursor := ""; ; {
		page, next, _, err := s.db.Containers().List(ctx, storage.ContainerFilter{HostID: hostID}, storage.PageOpts{Limit: 200, Cursor: cursor})
		if err != nil {
			return nil, &Error{Kind: apierror.CodeInternal, Msg: "list containers", Err: err}
		}
		all = append(all, page...)
		if cursor = next; next == "" {
			return all, nil
		}
	}
}
