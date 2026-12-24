package storage

import "time"

// A host is online when it is approved, was heard from within the online
// window, and its agent's links are not all closed. Each link is a row of
// sessions, stamped when it ends or by the sweep. The window is for an agent
// that goes silent, and for the time until the sweep.
//
// Notifications and alerts go by last_seen_at alone, so that an agent that
// reconnects at once is not news. operations.HostOnline is the same rule for a
// row that was read.

// hostUnlinkedSQL is whether the links of the host in table (hosts, or
// its alias) are all closed. A host without any has none to go by, as
// when its first link could not be recorded.
func hostUnlinkedSQL(table string) string {
	return `(` + table + `.id NOT IN (SELECT host_id FROM sessions WHERE disconnected_at IS NULL)
		AND EXISTS (SELECT 1 FROM sessions s WHERE s.host_id = ` + table + `.id))`
}

// OnlineSince is hostOnlineSQL for a loaded host.
func (h *Host) OnlineSince(start time.Time) bool {
	return h.ApprovalStatus == HostApprovalApproved && !h.Unlinked && h.LastSeenAt.After(start)
}

// hostOnlineSQL is whether the host in table is online; its ? is the
// start of the online window.
func hostOnlineSQL(table string) string {
	return `(` + table + `.approval_status = 'approved' AND ` + table + `.last_seen_at > ? AND NOT ` + hostUnlinkedSQL(table) + `)`
}
