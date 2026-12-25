package storage

import "time"

// Hosts that go offline together, such as those of one site, are noticed one
// after the other. A channel is told of them once no other host is silent, so
// that they are one message; a host that goes alone waits for nobody.

const (
	// hostSilent is longer than an online host is ever quiet: it is heard of
	// every 20 seconds (operations.hostHeartbeatInterval).
	hostSilent = 30 * time.Second
	// HostsTogether is the longest that news about a host waits for others.
	HostsTogether = 90 * time.Second
)

// channelsThatWait are the channels for which a host is silent and not yet
// noted as offline, and that have no news which has waited long enough. Its
// arguments are waitArgs.
var channelsThatWait = `SELECT c.id FROM alert_channels c
	WHERE EXISTS (SELECT 1 FROM host_presence p JOIN hosts s ON s.id = p.host_id
	       WHERE p.online = 1 AND (c.project_id IS NULL OR s.project_id = c.project_id)
	         AND s.archived_at IS NULL AND s.approval_status = 'approved' AND s.last_seen_at < ?)
	  AND NOT EXISTS (SELECT 1 FROM host_notices WHERE host_notices.channel_id = c.id AND host_notices.online = 0 AND ` + noticeReady("host_notices") + `)`

func waitArgs(ms int64) []any {
	return append([]any{time.UnixMilli(ms).Add(-hostSilent).UTC()}, readyArgs("host_notices", ms-HostsTogether.Milliseconds(), ms)...)
}
