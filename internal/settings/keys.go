// Package settings holds what an administrator changes while the server runs,
// such as lifetimes of tokens and the release channel. What the server needs
// to start is in internal/utils/config.
//
// The server carries two kinds of config today:
//   - Bootstrap config (YAML/env): infrastructure that the process needs
//     to start at all — bind addresses, TLS certs, DB path, secrets.
//     Lives in internal/utils/config and is read once on startup.
//   - Policy config (this package): admin-tunable knobs that operators
//     legitimately want to change without editing YAML + restarting the
//     server. Token TTLs, release channel.
//
// Policy reads go through Registry. Resolution order is:
//  1. in-process cache                      (hot path)
//  2. admin_settings DB row (UI-written)    (admin override)
//  3. YAML field on *config.Config          (operator default)
//  4. hardcoded default constants here      (safety net)
//
// Writes go through Set/Reset, which invalidate the cache entry for the
// touched key. The next read picks up the new value, so changes take
// effect immediately — no restart, no goroutine signalling, no polling.
// Every Set/Reset is audited via internal/activity with CategoryAdmin.
package settings

import "time"

// Registered Phase-1 keys. Adding a new one requires: a constant below,
// a typed accessor on Registry, a default constant, and a descriptor
// row in allDescriptors.
const (
	// The two below name token *lifetimes*; gosec's G101 heuristic
	// sees "token" in a string constant and assumes a credential.
	KeyAuthAccessTokenTTL         = "auth.access_token_ttl"  //nolint:gosec // G101: setting key, not a credential
	KeyAuthRefreshTokenTTL        = "auth.refresh_token_ttl" //nolint:gosec // G101: setting key, not a credential
	KeyAuthPATDefaultTTL          = "auth.pat_default_ttl"
	KeyAuthRequireSecondFactor    = "auth.require_second_factor"
	KeyDistributorChannel         = "distributor.channel"
	KeyDistributorPresignedTTL    = "distributor.presigned_ttl"
	KeyAuditRetentionDays         = "audit.retention_days"
	KeyEnrollmentRequireApproval  = "enrollment.require_approval"
	KeyResumableJobRetentionDays  = "resumable.retention_days"
	KeyClosedSessionRetentionDays = "sessions.retention_days"
	// Host inventory storage lifecycle.
	KeyInventoryHistoryRetentionDays     = "inventory.history_retention_days"
	KeyInventoryHistoryMaxEntriesPerHost = "inventory.history_max_entries_per_host"
	KeyInventoryAuthEventsRetentionDays  = "inventory.auth_events_retention_days"
	KeyInventoryAuthEventsMaxPerHost     = "inventory.auth_events_max_per_host"
	KeyInventoryChangesRetentionDays     = "inventory.changes_retention_days"
	KeyInventoryNeighboursRetentionDays  = "inventory.neighbours_retention_days"
	KeyInventoryBackupHistoryRetention   = "inventory.backup_history_retention_days"
	KeyInventoryChangesMaxPerHost        = "inventory.changes_max_per_host"
	KeyInventoryFileVersionsRetention    = "inventory.file_versions_retention_days"
	KeyInventoryScheduleIntervalHours    = "inventory.schedule_interval_hours"
	KeyInventoryAccessIntervalHours      = "inventory.access_interval_hours"
	KeyInventoryServicesIntervalMinutes  = "inventory.services_interval_minutes"
	// Plugin publisher trust.
	KeyPluginsAllowUnknownPublishers = "plugins.allow_unknown_publishers"
	// The official plugin directory.
	KeyPluginsOfficialIndex = "plugins.official_index"
	// Terminal recording switch and retention.
	KeyRecordingsEnabled       = "recordings.enabled"
	KeyRecordingsRetentionDays = "recordings.retention_days"
	// Bulk task retention.
	KeyBulkTaskRetentionDays = "bulk_tasks.retention_days"
	// Alert retention.
	KeyAlertRetentionDays = "alerts.retention_days"
	// KeyAlertTimeZone: the time zone of the messages of a new channel.
	KeyAlertTimeZone = "alerts.time_zone"

	// KeyBackupWarnDays: the web UI warns when the last backup of the server
	// is older. 0 = never.
	KeyBackupWarnDays = "backup.warn_days"

	// KeyNewVersionNotice: ask GitHub once a day for a new version, and tell
	// the administrators.
	KeyNewVersionNotice = "updates.notice"
	// Host report retention.
	KeyReportRetentionDays = "reports.retention_days"
	// KeyInspectionRetentionDays bounds how long the runs of inspections are
	// kept.
	KeyInspectionRetentionDays = "inspections.retention_days"
	// Uploads in parts.
	KeyUploadKeepDays  = "uploads.keep_days"
	KeyUploadMaxSizeMB = "uploads.max_size_mb"
	// Resource usage of hosts over time.
	KeyMetricsIntervalMinutes      = "metrics.interval_minutes"
	KeyMetricsMinutesRetentionDays = "metrics.minutes_retention_days"
	KeyMetricsHoursRetentionDays   = "metrics.hours_retention_days"
	// Port forwarding.
	KeyTunnelsEnabled               = "tunnels.enabled"
	KeyTunnelsMaxPerUser            = "tunnels.max_per_user"
	KeyTunnelsMaxPerHost            = "tunnels.max_per_host"
	KeyTunnelsMaxPerServer          = "tunnels.max_per_server"
	KeyTunnelsConnectionIdleMinutes = "tunnels.connection_idle_minutes"
	KeyTunnelsIdleMinutes           = "tunnels.idle_minutes"
	KeyTunnelsMaxHours              = "tunnels.max_hours"

	KeyDesktopsEnabled = "desktops.enabled"

	KeyRelayEnabled = "relay.enabled"

	KeyDirectEnabled = "direct.enabled"

	// How agents find the public address of their host.
	KeyPublicAddressWebsites    = "public_address.websites"
	KeyPublicAddressSTUNServers = "public_address.stun_servers"

	// Known vulnerabilities of installed packages.
	KeyVulnerabilitiesEnabled  = "vulnerabilities.enabled"
	KeyVulnerabilitiesDownload = "vulnerabilities.download"
)

// Hardcoded defaults — the last line of the resolution chain. Must
// match (or be sensible replacements for) the historical YAML
// defaults so behaviour is unchanged when no override is present.
const (
	DefaultAccessTokenTTL     = 15 * time.Minute
	DefaultRefreshTokenTTL    = 14 * 24 * time.Hour
	DefaultPATDefaultTTL      = time.Hour
	DefaultDistributorChannel = "stable"
	DefaultPresignedTTL       = 5 * time.Minute
	// Off in a new deployment. Migration 000085 wrote "on" for
	// the deployments that existed before the setting.
	// 0 = keep forever. Default is conservative: don't silently
	// delete user audit data. Admins can set a finite value when
	// disk / compliance constraints require it.
	DefaultAuditRetentionDays = 0
	// Finished (done / failed / cancelled) resumable jobs are pruned
	// after this many days. Unlike the audit log, finished jobs are
	// transient operational state, so a finite default is safe and
	// keeps the table from growing without bound. 0 = keep forever.
	DefaultResumableJobRetentionDays = 30
	// Closed (disconnected) sessions are pruned after this many days.
	// The audit log (activities) keeps its own record of connects, so
	// the session history table itself can be bounded. 0 = keep
	// forever.
	DefaultClosedSessionRetentionDays = 90
	// Finished bulk tasks, command output included, are kept until an
	// admin sets a limit. 0 = keep forever.
	DefaultBulkTaskRetentionDays = 0
	// Finished alerts are kept until an admin sets a limit. 0 = keep
	// forever.
	DefaultAlertRetentionDays = 0

	DefaultBackupWarnDays = 7

	DefaultNewVersionNotice = true
	// Host reports are kept until an admin sets a limit. 0 = keep
	// forever.
	DefaultReportRetentionDays = 0

	// DefaultInspectionRetentionDays keeps the runs of inspections forever.
	DefaultInspectionRetentionDays = 0
	// An upload that does not go on is given up after this many days.
	DefaultUploadKeepDays = 7
	// Only the free space of the host limits an upload. 0 = no limit.
	DefaultUploadMaxSizeMB = 0
	// Usage is measured each minute. Minutes are condensed into hours,
	// and only the hours are kept until an admin sets a limit.
	DefaultMetricsIntervalMinutes      = 1
	DefaultMetricsMinutesRetentionDays = 7
	DefaultMetricsHoursRetentionDays   = 0
	// The comparison with known vulnerabilities is off until an admin turns it on:
	// it downloads from others.
	DefaultVulnerabilitiesEnabled  = false
	DefaultVulnerabilitiesDownload = true
	// Port forwarding is off until an admin turns it on. A tunnel in use
	// has no longest life; 0 = no limit in each of the numbers.
	DefaultTunnelsEnabled               = false
	DefaultDesktopsEnabled              = false
	DefaultRelayEnabled                 = false
	DefaultDirectEnabled                = false
	DefaultPublicAddressWebsites        = true
	DefaultTunnelsMaxPerUser            = 5
	DefaultTunnelsMaxPerHost            = 10
	DefaultTunnelsMaxPerServer          = 100
	DefaultTunnelsConnectionIdleMinutes = 30
	DefaultTunnelsIdleMinutes           = 30
	DefaultTunnelsMaxHours              = 0
	// Command history entries not seen on their host for this many
	// days are pruned by the inventory GC. 0 = keep forever.
	DefaultInventoryHistoryRetentionDays = 180
	// Per-host cap on stored command history entries; the
	// least recently seen go first. 0 = no cap.
	DefaultInventoryHistoryMaxEntriesPerHost = 100000
	// Login events are kept forever, on every host, unless an
	// admin sets a limit.
	DefaultInventoryAuthEventsRetentionDays = 0
	DefaultInventoryAuthEventsMaxPerHost    = 0
	// Changes between collections are pruned as command history is.
	DefaultInventoryChangesRetentionDays = 180
	DefaultInventoryChangesMaxPerHost    = 20000
	// Versions of watched files are kept forever unless an admin
	// sets a limit.
	DefaultInventoryFileVersionsRetention = 0
	// Machines on the networks of the hosts are kept forever unless an
	// admin sets a limit.
	DefaultInventoryNeighboursRetentionDays = 0
	// The newest backups over time are kept forever unless an admin sets
	// a limit.
	DefaultInventoryBackupHistoryRetention = 0
	// Connected hosts are re-collected this often. 0 turns
	// scheduled collection off.
	DefaultInventoryScheduleIntervalHours = 24
	// The SSH audit and the login events, which alert rules read,
	// are collected more often.
	DefaultInventoryAccessIntervalHours = 1
	// A failed service is noticed within this time.
	DefaultInventoryServicesIntervalMinutes = 5
	// Strict by default — every fresh agent enrollment lands in
	// `pending` until an admin clicks Approve. Operators can flip
	// this off for low-trust environments where every host is known
	// to be friendly (dev clusters, ephemeral CI fleets).
	DefaultEnrollmentRequireApproval = true
	// Refuse plugin installs signed by a publisher key that is not
	// trusted. The migration that added the setting seeded it
	// true on a deployment that already had data, so only fresh
	// deployments start strict.
	DefaultPluginsAllowUnknownPublishers = false
	// A server asks the website for plugins only when an admin said so.
	DefaultPluginsOfficialIndex = false
	// Terminal sessions are recorded unless an admin turns it off
	// (#519).
	DefaultRecordingsEnabled = true
	// Finished recordings are deleted (cast and row) after this many
	// days. 0 = keep forever, the default for new and upgraded
	// deployments alike: recordings are audit evidence, so nothing is
	// deleted until an admin opts in.
	DefaultRecordingsRetentionDays = 0
)

// How the server and the web UI read and check a setting: the Type of its
// descriptor.
const (
	typeDurationSeconds = "duration_seconds"
	typeBool            = "bool"
	typeString          = "string"
	typeInt             = "int"
	typeStringList      = "string_list"
	typeChoice          = "choice" // a string out of Options
)
