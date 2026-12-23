package mcpserver

import (
	"fmt"

	"github.com/WangYihang/Platypus/internal/operations"
)

// inventoryChangesTools are the tools for what changed between collections
// (#453).
func inventoryChangesTools(ops *operations.Service) []Tool {
	const about = "what appeared, went or changed in what is collected of hosts (programs, variables, ports, autostart, containers, SSH, hardware, tools, package sources and more) between two collections, the last seen first, optionally by kind, change, severity, user, time or substring of the title or path. " +
		"It happened between after_at_unix and seen_at_unix; who did it is not known. Commands are masked. Paginated: pass next_cursor back as cursor."
	return []Tool{
		toolFor(ops.ListHostChanges, "List "+about+" since_unix says since when each kind is recorded."+untrusted,
			func(_ *operations.HostChangesRequest, r *operations.HostInventoryChanges) string {
				return fmt.Sprintf("%d changes on %s%s", len(r.Changes), r.HostID, more(r.NextCursor))
			}),
		toolFor(ops.ListInventoryChanges, "For all hosts of a project, list "+about+untrusted,
			func(_ *operations.ProjectChangesRequest, r *operations.InventoryChanges) string {
				return fmt.Sprintf("%d changes%s", len(r.Changes), more(r.NextCursor))
			}),
	}
}
