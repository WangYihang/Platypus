package mcpserver

import (
	"fmt"

	"github.com/WangYihang/Platypus/internal/operations"
)

// notRestored is what no check can say.
const notRestored = " It says that a file is there, not that it can be restored."

// backupTools are the tools for backups (#585). None changes a check: that is for
// people.
func backupTools(ops *operations.Service) []Tool {
	summary := func(r *operations.HostBackups) string {
		bad := 0
		for _, b := range r.Backups {
			if b.State == "problem" {
				bad++
			}
		}
		return fmt.Sprintf("%d backup checks on %s, %d with a problem%s", len(r.Backups), r.HostID, bad, partial(r.InventoryHead))
	}
	return []Tool{
		toolFor(ops.GetHostBackups,
			"Show how the project's backup checks went on a host, as of the last look: whether the newest file is there, how old and how large it is, or when a systemd unit last ended well. Without a check nothing is known of the host's backups. State unchecked is neither good nor bad."+notRestored+untrusted,
			func(_ *operations.HostAuditRequest, r *operations.HostBackups) string { return summary(r) }),
		toolFor(ops.ListHostBackups,
			"List what a backup check found on a host over time, the newest first: path, size and time of each new newest file, or of each good run of a unit. Files that were deleted since are in it too. Paginated: pass next_cursor back as cursor."+untrusted,
			func(_ *operations.BackupFilesRequest, r *operations.BackupFiles) string {
				return fmt.Sprintf("%d backups of %q%s", len(r.Files), r.Check.Name, more(r.NextCursor))
			}),
		withGate(toolFor(ops.RefreshHostBackups,
			"Look for a host's backups now and store the result; answers like get_host_backups. It opens no file and changes nothing on the host. Rate limited and recorded in the activity log. The host must be online."+untrusted,
			func(_ *operations.RefreshRequest, r *operations.HostBackups) string { return summary(r) }),
			actionsGate, actionsEnabled),
		toolFor(ops.ListBackupChecks,
			"List the backup checks of a project: the path or systemd unit, the hosts they apply to by tag, the limits, and on how many hosts they are good, have a problem or could not be checked. Without checks nothing is known of the backups."+notRestored+untrusted,
			func(_ *operations.BackupChecksRequest, r *operations.BackupChecks) string {
				bad := 0
				for _, c := range r.Checks {
					bad += min(c.States["problem"], 1)
				}
				return fmt.Sprintf("%d backup checks, %d with a problem on a host", len(r.Checks), bad)
			}),
		toolFor(ops.ListBackupCheckHosts,
			"List the hosts that a backup check applies to and how it went there, those with a problem first, optionally only with one state. Paginated: pass next_cursor back as cursor."+untrusted,
			func(_ *operations.BackupCheckHostsRequest, r *operations.BackupCheckHosts) string {
				return fmt.Sprintf("%d hosts%s", len(r.Hosts), more(r.NextCursor))
			}),
	}
}
