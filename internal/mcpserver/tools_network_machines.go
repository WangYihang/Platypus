package mcpserver

import (
	"fmt"
	"strings"

	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/storage"
)

// networkMachineTools are the tools for the machines on the networks of the
// hosts (#490).
func networkMachineTools(ops *operations.Service) []Tool {
	return []Tool{
		toolFor(ops.GetHostNeighbours,
			"Show what the last collection of the machines on a host's networks covers: their number and what is missing. The host's kernel remembers who it spoke to lately; nothing was sent into the network. Off unless an inventory policy switches it on. Use list_host_neighbours for the machines."+untrusted,
			auditText("neighbours")),
		toolFor(ops.ListHostNeighbours,
			"List the machines a host spoke to on its networks, who answered last first, optionally by a part of the MAC or address: MAC, addresses, the host's interface, whether it is a router, and what the project knows of it (state). Paginated: pass next_cursor back as cursor."+untrusted,
			func(_ *operations.AuditItemsRequest, r *operations.HostNeighbours) string {
				return fmt.Sprintf("%d of %d neighbours of %s%s%s", len(r.Items), r.Total, r.HostID, partial(r.InventoryHead), more(r.NextCursor))
			}),
		withGate(toolFor(ops.RefreshHostNeighbours,
			"Read a host's table of neighbours now and store it; answers with their number. Nothing is sent into the network. Refused unless the host's inventory policy switches it on. Rate limited and recorded in the activity log. The host must be online."+untrusted,
			auditRefreshedText("neighbours")),
			actionsGate, actionsEnabled),
		toolFor(ops.ListNetworkMachines,
			fmt.Sprintf("List the machines that hosts of a project spoke to on their networks, by MAC, the last seen first, optionally by state (%s) or a part of the MAC, address or note. state no_agent means only that no host of this server has the MAC or an address of it: it may be a printer, a phone, a virtual machine or a server without an agent. Machines that did not speak to a host lately are missing. Paginated: pass next_cursor back as cursor.", strings.Join(storage.MachineStates, ", "))+untrusted,
			func(_ *operations.NetworkMachinesRequest, r *operations.NetworkMachines) string {
				if !r.Collecting && r.Kept == 0 {
					return "The collection of neighbours is not switched on in this project"
				}
				return fmt.Sprintf("%d machines, %d without an agent in all%s", len(r.Machines), r.Counts[storage.MachineUnknown], more(r.NextCursor))
			}),
	}
}
