package mcpserver

import (
	"fmt"

	"github.com/WangYihang/Platypus/internal/operations"
)

// fileIntegrityTools are the tools for watched files (#466). None shows what is
// in a file, and none accepts a change: that is for people.
func fileIntegrityTools(ops *operations.Service) []Tool {
	summary := func(r *operations.HostFileIntegrity) string {
		n := r.Open.Critical + r.Open.High + r.Open.Medium + r.Open.Low + r.Open.Info
		return fmt.Sprintf("%d watched files on %s, %d with changes nobody has reviewed%s", r.Files, r.HostID, n, partial(r.InventoryHead))
	}
	return []Tool{
		toolFor(ops.GetHostFileIntegrity,
			"Show what the last scan of a host's watched files (accounts, sudo, SSH, PAM, scheduled jobs, services and paths an admin added) covers: how many there are, how many changes nobody has reviewed by severity, since when they are watched, and what could not be looked at."+untrusted,
			func(_ *operations.HostAuditRequest, r *operations.HostFileIntegrity) string { return summary(r) }),
		toolFor(ops.ListFileChanges,
			"List the changes of a host's watched files, the last first, with type, owner, mode and size before and after, optionally of one path or by review: open changes are those nobody has reviewed. A change happened between after_at_unix and seen_at_unix; who made it is not known. The content of the files is not part of it. Paginated: pass next_cursor back as cursor."+untrusted,
			func(_ *operations.FileChangesRequest, r *operations.FileChanges) string {
				return fmt.Sprintf("%d changes on %s%s%s", len(r.Changes), r.HostID, partial(r.InventoryHead), more(r.NextCursor))
			}),
		withGate(toolFor(ops.RefreshHostFileIntegrity,
			"Scan a host's watched files now and record what changed; answers with the number of files and of changes nobody has reviewed. It changes nothing on the host. Rate limited and recorded in the activity log. The host must be online."+untrusted,
			func(_ *operations.RefreshRequest, r *operations.HostFileIntegrity) string { return summary(r) }),
			actionsGate, actionsEnabled),
	}
}
