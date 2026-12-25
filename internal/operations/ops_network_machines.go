package operations

import (
	"context"
	"errors"
	"net"
	"slices"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/hostfacts/neighbours"
	"github.com/WangYihang/Platypus/internal/storage"
)

// Machines on the networks of the hosts: what each host saw at its last
// collection, and what a project knows from all of them, over time.

// maxMachineNoteLen is for a line about what a machine is.
const maxMachineNoteLen = 500

// maxMCPAddresses of a machine are for bounded origins.
const maxMCPAddresses = 10

func (s *Service) registerNeighbours() {
	kind := storage.InventoryKindNeighbours
	s.GetHostNeighbours = define(s, auditSpec(kind, "get", "view"), s.getHostAudit(kind))
	s.ListHostNeighbours = define(s, auditSpec(kind, "list", "list"), s.listHostNeighbours(
		listAuditItems(s, kind, []string{neighbours.Type}, func(n *neighbours.Neighbour) []*string { return []*string{&n.Interface} })))
	s.RefreshHostNeighbours = define(s, auditRefreshSpec(kind), s.refreshHostAudit(kind))
	s.ListNetworkMachines = define(s, Spec{
		Name:   "list_network_machines",
		Action: authz.InventoryRead,
		Reach:  ReachFiltered,
		Audit:  &AuditSpec{Category: storage.CategoryProject, Action: "inventory.machines.list"},
	}, s.listNetworkMachines)
	s.MarkNetworkMachine = define(s, Spec{
		Name:       "mark_network_machine",
		Action:     authz.HostsAnnotate,
		Reach:      ReachFiltered,
		SideEffect: Destructive,
		Audit:      &AuditSpec{Category: storage.CategoryProject, Action: "inventory.machines.mark"},
	}, s.markNetworkMachine)
}

// listHostNeighbours adds to a page what the project knows of the machines.
func (s *Service) listHostNeighbours(
	list func(context.Context, *Call, *AuditItemsRequest) (*HostNeighbours, error),
) func(context.Context, *Call, *AuditItemsRequest) (*HostNeighbours, error) {
	return func(ctx context.Context, c *Call, req *AuditItemsRequest) (*HostNeighbours, error) {
		out, err := list(ctx, c, req)
		if err != nil || len(out.Items) == 0 {
			return out, err
		}
		macs := distinct(out.Items, func(n *neighbours.Neighbour) string { return n.MAC })
		machines, _, err := s.db.NetworkMachines().List(ctx, c.visible(),
			storage.NetworkMachineFilter{ProjectID: c.Host.ProjectID, MACs: macs}, storage.PageOpts{Limit: storage.MaxPageLimit})
		if err != nil {
			return nil, listError("load what is known of the neighbours", err)
		}
		known, err := s.knownMachines(ctx, c.visible(), c.Host.ProjectID, machines)
		if err != nil {
			return nil, err
		}
		for _, n := range out.Items {
			n.Known = known[n.MAC]
			n.MadeUp = neighbours.MadeUp(n.MAC)
		}
		return out, nil
	}
}

// knownMachines says by MAC what the project knows of machines, with the name
// of the host that has the MAC or the address.
func (s *Service) knownMachines(ctx context.Context, reach storage.HostReach, projectID string, machines []*storage.NetworkMachine) (map[string]neighbours.Known, error) {
	// of are the MAC and the addresses by which to find the host.
	of := func(m *storage.NetworkMachine) []string {
		switch m.State {
		case storage.MachineAgent:
			return []string{m.MAC}
		case storage.MachineHostAddress:
			return m.Lately()
		}
		return nil
	}
	var addresses []string
	for _, m := range machines {
		addresses = append(addresses, of(m)...)
	}
	hosts, err := s.db.NetworkMachines().HostsOf(ctx, reach, projectID, distinct(addresses, func(a string) string { return a }))
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "load the hosts of the machines", Err: err}
	}
	names, err := hostNames(ctx, s, hosts, func(h storage.HostOfAddress) string { return h.HostID })
	if err != nil {
		return nil, err
	}
	out := make(map[string]neighbours.Known, len(machines))
	for _, m := range machines {
		k := neighbours.Known{MadeUp: neighbours.MadeUp(m.MAC), State: m.State, Note: m.Note}
		if i := slices.IndexFunc(hosts, func(h storage.HostOfAddress) bool { return slices.Contains(of(m), h.Address) }); i >= 0 {
			k.HostID, k.HostName = hosts[i].HostID, names[hosts[i].HostID]
		}
		out[m.MAC] = k
	}
	return out, nil
}

// NetworkMachinesRequest pages the machines a project knows from its hosts.
type NetworkMachinesRequest struct {
	Project string   `json:"project"`
	States  []string `json:"states,omitempty" jsonschema:"Only machines with one of these states: agent, expected, on_server, router, host_address, no_agent. Omit for all."`
	Query   string   `json:"query,omitempty" jsonschema:"Case-insensitive part of the MAC, an address or the note."`
	SortBy
	ListPage
}

func (r *NetworkMachinesRequest) scope() Scope { return Scope{Project: r.Project} }

// NetworkMachine is a machine by its MAC.
type NetworkMachine struct {
	MAC string `json:"mac"`
	// Addresses, the last seen first, at most 100 are kept.
	Addresses     []storage.MachineAddress `json:"addresses"`
	Router        bool                     `json:"router,omitempty"`
	FirstSeenUnix int64                    `json:"first_seen_unix"`
	LastSeenUnix  int64                    `json:"last_seen_unix"`
	// SeenBy are the hosts that saw it at their last collection, first the one
	// that saw it last of all, which may have forgotten it since. At most 20 of
	// SeenByTotal.
	SeenBy      []HostRef `json:"seen_by"`
	SeenByTotal int       `json:"seen_by_total"`
	neighbours.Known
	MarkedBy     string `json:"marked_by,omitempty"`
	MarkedAtUnix int64  `json:"marked_at_unix,omitempty"`
}

// HostRef names a host; Name is empty when it is gone.
type HostRef struct {
	ID   string `json:"id"`
	Name string `json:"name,omitempty"`
}

// maxSeenBy hosts are named for a machine.
const maxSeenBy = 20

// NetworkMachines is one page of them, the last seen first.
type NetworkMachines struct {
	Machines []*NetworkMachine `json:"machines"`
	// Counts are by state and match the query, whatever states are asked for.
	Counts map[string]int `json:"counts" jsonschema:"Number of machines by state that match the query, over all pages."`
	// Kept is how many the project has, Limit how many it can have: no new
	// ones are added when it is reached.
	Kept  int `json:"kept"`
	Limit int `json:"limit"`
	// Collecting: the policy of the project or of one of its hosts switches
	// the collection on.
	Collecting bool          `json:"collecting" jsonschema:"False when no inventory policy of the project switches the collection of neighbours on, as by default."`
	CanMark    bool          `json:"can_mark"`
	NextCursor string        `json:"next_cursor,omitempty" jsonschema:"Pass as cursor for the next page; absent on the last page."`
	Cut        *InventoryCut `json:"cut,omitempty"`
}

func (s *Service) listNetworkMachines(ctx context.Context, c *Call, req *NetworkMachinesRequest) (*NetworkMachines, error) {
	page, err := req.page()
	if err != nil {
		return nil, err
	}
	if slices.ContainsFunc(req.States, func(state string) bool { return !slices.Contains(storage.MachineStates, state) }) {
		return nil, Errorf(apierror.CodeInvalidArgument, "unknown state; use %s", strings.Join(storage.MachineStates, ", "))
	}
	setSearchMeta(c, map[string]string{"states": strings.Join(req.States, ","), "query": req.Query})
	repo, reach := s.db.NetworkMachines(), c.visible()
	filter := storage.NetworkMachineFilter{ProjectID: c.Resource.ProjectID, States: req.States, Query: req.Query, SortOpts: req.opts()}
	machines, next, err := repo.List(ctx, reach, filter, page)
	if err != nil {
		return nil, listError("list machines", err)
	}
	out := &NetworkMachines{Machines: make([]*NetworkMachine, len(machines)), Limit: storage.MaxNetworkMachines, NextCursor: next}
	if out.Counts, out.Kept, err = repo.Count(ctx, reach, filter); err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "count machines", Err: err}
	}
	if out.Collecting, err = s.db.InventoryPolicies().AnyCollects(ctx, reach, c.Resource.ProjectID, storage.InventoryKindNeighbours); err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "load inventory policies", Err: err}
	}
	if out.CanMark, err = s.authz.Can(ctx, &c.Caller.Principal, authz.HostsAnnotate, c.Resource); err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "authorization lookup", Err: err}
	}
	known, err := s.knownMachines(ctx, reach, c.Resource.ProjectID, machines)
	if err != nil {
		return nil, err
	}
	seenBy, err := s.seenBy(ctx, reach, c.Resource.ProjectID, machines)
	if err != nil {
		return nil, err
	}
	cut := &InventoryCut{Rows: map[string]int{}}
	for i, m := range machines {
		out.Machines[i] = &NetworkMachine{
			MAC: m.MAC, Addresses: m.Addresses, Router: m.Router, FirstSeenUnix: m.FirstSeenUnix, LastSeenUnix: m.LastSeenUnix,
			SeenByTotal: len(seenBy[m.MAC]), Known: known[m.MAC], MarkedBy: m.MarkedBy, MarkedAtUnix: m.MarkedAtUnix,
		}
		out.Machines[i].SeenBy = seenBy[m.MAC][:min(len(seenBy[m.MAC]), maxSeenBy)]
		if c.Caller.Origin.bounded() {
			cutRows(cut, "addresses", &out.Machines[i].Addresses, maxMCPAddresses)
		}
	}
	out.Cut = cut.orNil()
	c.setMeta("returned", len(out.Machines))
	return out, nil
}

// seenBy returns by MAC the hosts that saw the machines.
func (s *Service) seenBy(ctx context.Context, reach storage.HostReach, projectID string, machines []*storage.NetworkMachine) (map[string][]HostRef, error) {
	hosts, err := s.db.NetworkMachines().SeenBy(ctx, reach, projectID, distinct(machines, func(m *storage.NetworkMachine) string { return m.MAC }))
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "load who saw the machines", Err: err}
	}
	last := distinct(machines, func(m *storage.NetworkMachine) string { return m.LastHostID })
	visible, err := s.db.Hosts().Reached(ctx, reach, last...)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "host lookup", Err: err}
	}
	var all []string
	for _, m := range machines {
		if visible[m.LastHostID] {
			hosts[m.MAC] = distinct(append([]string{m.LastHostID}, hosts[m.MAC]...), func(id string) string { return id })
		}
		all = append(all, hosts[m.MAC]...)
	}
	names, err := hostNames(ctx, s, all, func(id string) string { return id })
	if err != nil {
		return nil, err
	}
	out := make(map[string][]HostRef, len(hosts))
	for mac, ids := range hosts {
		for _, id := range ids {
			out[mac] = append(out[mac], HostRef{ID: id, Name: names[id]})
		}
	}
	return out, nil
}

// MarkNetworkMachineRequest says that a machine is expected, or no longer.
type MarkNetworkMachineRequest struct {
	Project string `json:"-"`
	MAC     string `json:"-"`
	// Expected: it is known what the machine is, and it needs no agent.
	Expected bool `json:"expected"`
	// Note says what it is, at most 500 bytes. One that is not expected has
	// none.
	Note string `json:"note,omitempty"`
}

func (r *MarkNetworkMachineRequest) scope() Scope { return Scope{Project: r.Project} }

func (s *Service) markNetworkMachine(ctx context.Context, c *Call, req *MarkNetworkMachineRequest) (*Done, error) {
	mac, err := net.ParseMAC(req.MAC)
	if err != nil {
		return nil, Errorf(apierror.CodeInvalidArgument, "not a MAC address")
	}
	note := strings.TrimSpace(req.Note)
	if len(note) > maxMachineNoteLen {
		return nil, Errorf(apierror.CodeInvalidArgument, "note too long (max %d bytes)", maxMachineNoteLen)
	}
	c.setMeta("mac", mac.String())
	c.setMeta("expected", req.Expected)
	if err := s.sawMachine(ctx, c, mac.String()); err != nil {
		return nil, err
	}
	err = s.db.NetworkMachines().Mark(ctx, c.Resource.ProjectID, mac.String(), req.Expected, note, c.Caller.Username, time.Now().UTC().Unix())
	if errors.Is(err, storage.ErrNotFound) {
		return nil, errNoSuchMachine
	}
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "mark the machine", Err: err}
	}
	return &Done{}, nil
}

// sawMachine is an error if no host that the caller sees saw the machine.
func (s *Service) sawMachine(ctx context.Context, c *Call, mac string) error {
	reach := c.visible()
	if !reach.Limited() {
		return nil
	}
	found, _, err := s.db.NetworkMachines().List(ctx, reach, storage.NetworkMachineFilter{ProjectID: c.Resource.ProjectID, MACs: []string{mac}}, storage.PageOpts{Limit: 1})
	if err != nil {
		return &Error{Kind: apierror.CodeInternal, Msg: "look up the machine", Err: err}
	}
	if len(found) == 0 {
		return errNoSuchMachine
	}
	return nil
}

var errNoSuchMachine = Errorf(apierror.CodeNotFound, "the project knows no such machine")
