// Package access says what a caller of each route needs. Its tests call every
// route of the whole server and check that this is true; scripts/api_spec
// writes it into docs/swagger.json.
package access

import (
	"fmt"
	"strings"
)

// What a caller needs that is not a permission.
const (
	needNothing   = "nothing"           // or the request carries its own credential
	needAgentCert = "agent certificate" // no user gets in
	needSignedIn  = "signed in"
	needPerson    = "a person" // signed in, not with an access token
	needFullAdmin = "a person who is an administrator"
)

// routeRules says what each route needs: a line for the need, then the
// routes that need it. A new route fails TestEveryRouteHasARule until it
// is here, and TestRoutesNeedTheirPermission checks that the line is true.
// Permissions are those of docs/permissions.md. A caller needs all of
// those in a line; after "everywhere", also the admin role on the server, and
// after "a person" no access token will do.
const routeRules = `
nothing
	GET /
	GET /api/v1/agent/link
	GET /api/v1/admin/backup/download/:key
	POST /api/v1/agents/enroll
	POST /api/v1/auth/bootstrap
	GET /api/v1/auth/info
	POST /api/v1/auth/cli-codes/exchange
	POST /api/v1/auth/terminal-codes/exchange
	POST /api/v1/auth/link
	POST /api/v1/auth/link/account
	POST /api/v1/auth/link/password
	POST /api/v1/auth/login
	POST /api/v1/auth/passkey
	POST /api/v1/auth/passkey/options
	POST /api/v1/auth/refresh
	GET /api/v1/display
	GET /api/v1/install/:token
	DELETE /api/v1/setup/restore
	GET /api/v1/setup/restore
	POST /api/v1/setup/restore
	POST /api/v1/setup/restore/confirm
	PUT /api/v1/setup/restore/part
	POST /api/v1/setup/restore/unlock
	GET /api/v1/tunnels/:id/ws
	GET /api/v1/version
	GET /assets/*filepath
	HEAD /assets/*filepath
	GET /favicon.ico
	GET /healthz
	GET /livez
	GET /readyz
	GET /swagger/*any
	GET /v1/artifacts/:os/:arch/*ref
	GET /v1/manifest/:channel
	GET /v1/manifest/:channel/signature
signed in
	GET /api/v1/shared/:id/owner/ws
	POST /api/v1/projects/:pid/shared/:id/drop
	POST /api/v1/access/check
	GET /api/v1/access/levels
	GET /api/v1/access/schema.json
	GET /api/v1/account/access
	GET /api/v1/account/mcp
	GET /api/v1/account/pat
	GET /api/v1/account/pat/:tid
	GET /api/v1/account/permissions
	POST /api/v1/auth/logout
	GET /api/v1/auth/sessions
	GET /api/v1/info
	GET /api/v1/install/platforms
	GET /api/v1/install/trust
	GET /api/v1/ipinfo
	GET /api/v1/marketplace/plugins
	GET /api/v1/marketplace/plugins/:id/versions
	GET /api/v1/marketplace/plugins/:id/versions/:version
	GET /api/v1/marketplace/status
	DELETE /api/v1/mcp
	GET /api/v1/mcp
	POST /api/v1/mcp
	POST /api/v1/plugins/inspect
	GET /api/v1/projects
	GET /api/v1/system-plugins
	GET /api/v1/terminals
	POST /api/v1/ws/ticket
	GET /notify
a person
	POST /api/v1/account/confirm
	POST /api/v1/account/cli-codes
	POST /api/v1/account/terminal-codes
	POST /api/v1/account/pat
	DELETE /api/v1/account/pat/:tid
	PUT /api/v1/account/pat/:tid
	POST /api/v1/account/pat/:tid/secret
	DELETE /api/v1/account/pat/:tid/old_secret
	PATCH /api/v1/auth/password
	DELETE /api/v1/auth/sessions/:sid
	GET /api/v1/account/second-factor
	PUT /api/v1/account/second-factor
	POST /api/v1/account/second-factor/new
	POST /api/v1/account/second-factor/recovery-codes
	POST /api/v1/account/second-factor/remove
	GET /api/v1/account/passkeys
	POST /api/v1/account/passkeys
	POST /api/v1/account/passkeys/new
	POST /api/v1/account/passkeys/confirm
	PATCH /api/v1/account/passkeys/:id
	POST /api/v1/account/passkeys/:id/remove
a person projects:settings
	POST /api/v1/projects/:pid/displays
a person who is an administrator
	GET /api/v1/admin/backup/file
	POST /api/v1/admin/backup/file
	DELETE /api/v1/admin/backup/file
	POST /api/v1/admin/backup/file/link
a person admin:settings
	PUT /api/v1/admin/usage-statistics
a person admin:users
	POST /api/v1/users/:id/second-factor/remove
	POST /api/v1/users/:id/passkeys/remove
everywhere activity:read
	GET /api/v1/activities
everywhere activity:export
	GET /api/v1/activities/export
everywhere files:read
	GET /api/v1/transfers
everywhere plugins:manage
	POST /api/v1/marketplace/refresh
hosts:read hosts:manage
	DELETE /api/v1/projects/:pid/hosts/:hid/reports/:rid
activity:export
	GET /api/v1/projects/:pid/activities/export
activity:read
	GET /api/v1/projects/:pid/activities
	GET /api/v1/projects/:pid/host_work
admin:roles
	GET /api/v1/admin/permissions
	GET /api/v1/admin/roles
	POST /api/v1/admin/roles
	DELETE /api/v1/admin/roles/:slug
	GET /api/v1/admin/roles/:slug
	PATCH /api/v1/admin/roles/:slug
	PUT /api/v1/admin/roles/:slug
admin:settings
	GET /api/v1/admin/backup
	GET /api/v1/admin/new-version
	GET /api/v1/admin/usage-statistics
	GET /api/v1/admin/checks
	GET /api/v1/admin/storage
	GET /api/v1/admin/protections
	GET /api/v1/admin/old-recordings
	POST /api/v1/admin/new-version/:version/hide
	GET /api/v1/admin/second-factor
	GET /api/v1/admin/settings
	DELETE /api/v1/admin/settings/:key
	PUT /api/v1/admin/settings/:key
	GET /api/v1/admin/alert_channels
	POST /api/v1/admin/alert_channels
	DELETE /api/v1/admin/alert_channels/:id
	PATCH /api/v1/admin/alert_channels/:id
	GET /api/v1/admin/alert_channels/:id/deliveries
	POST /api/v1/admin/alert_channels/account_events
	POST /api/v1/admin/alert_channels/preview
	POST /api/v1/admin/alert_channels/:id/test
	POST /api/v1/admin/alert_deliveries/:id/retry
	GET /api/v1/plugins/publishers
	DELETE /api/v1/plugins/publishers/:key_id
	PUT /api/v1/plugins/publishers/:key_id
admin:users
	GET /api/v1/account-links
	POST /api/v1/account-links
	DELETE /api/v1/account-links/:id
	GET /api/v1/users
	POST /api/v1/users
	DELETE /api/v1/users/:id
	GET /api/v1/users/:id
	PATCH /api/v1/users/:id
	GET /api/v1/users/roles
	POST /api/v1/users/:id/password-link
alerts:ack
	POST /api/v1/projects/:pid/alert_mutes
	DELETE /api/v1/projects/:pid/alert_mutes/:id
	PATCH /api/v1/projects/:pid/alert_mutes/:id
	POST /api/v1/projects/:pid/alerts/:id/comments
	DELETE /api/v1/projects/:pid/alerts/:id/comments/:cid
	POST /api/v1/projects/:pid/alerts/acknowledge
	POST /api/v1/projects/:pid/alerts/release
	POST /api/v1/projects/:pid/alerts/take
alerts:manage
	GET /api/v1/projects/:pid/alert_channels
	POST /api/v1/projects/:pid/alert_channels
	DELETE /api/v1/projects/:pid/alert_channels/:id
	PATCH /api/v1/projects/:pid/alert_channels/:id
	GET /api/v1/projects/:pid/alert_channels/:id/deliveries
	POST /api/v1/projects/:pid/alert_channels/preview
	POST /api/v1/projects/:pid/alert_channels/:id/test
	POST /api/v1/projects/:pid/alert_deliveries/:id/retry
	POST /api/v1/projects/:pid/alert_rules
	DELETE /api/v1/projects/:pid/alert_rules/:id
	PATCH /api/v1/projects/:pid/alert_rules/:id
	POST /api/v1/projects/:pid/alert_rules/preview
	POST /api/v1/projects/:pid/inspections
	DELETE /api/v1/projects/:pid/inspections/:id
	PATCH /api/v1/projects/:pid/inspections/:id
files:delete
	POST /api/v1/projects/:pid/agents/:agent_id/fs/delete
	DELETE /api/v1/projects/:pid/agents/:agent_id/fs/remove
files:read
	GET /api/v1/projects/:pid/hosts/:hid/containers/:cid/logs
	GET /api/v1/projects/:pid/hosts/:hid/disk-space
	POST /api/v1/projects/:pid/hosts/:hid/disk-space/search
	GET /api/v1/projects/:pid/hosts/:hid/file-integrity/changes/:id/diff
	POST /api/v1/projects/:pid/agents/:agent_id/fs/archive
	GET /api/v1/projects/:pid/agents/:agent_id/fs/list
	POST /api/v1/projects/:pid/agents/:agent_id/fs/preview-token
	GET /api/v1/projects/:pid/agents/:agent_id/fs/read
	POST /api/v1/projects/:pid/agents/:agent_id/fs/read/direct
	POST /api/v1/projects/:pid/agents/:agent_id/fs/scan
	POST /api/v1/projects/:pid/logs/search
	GET /api/v1/projects/:pid/agents/:agent_id/fs/stat
	GET /api/v1/projects/:pid/hosts/:hid/transfers
	GET /api/v1/projects/:pid/transfers
files:write
	POST /api/v1/projects/:pid/agents/:agent_id/fs/mkdir
	PATCH /api/v1/projects/:pid/agents/:agent_id/fs/mode
	POST /api/v1/projects/:pid/agents/:agent_id/fs/rename
	POST /api/v1/projects/:pid/agents/:agent_id/fs/trash
	PUT /api/v1/projects/:pid/agents/:agent_id/fs/upload
	POST /api/v1/projects/:pid/agents/:agent_id/fs/uploads
	GET /api/v1/projects/:pid/agents/:agent_id/fs/uploads/:id
	PUT /api/v1/projects/:pid/agents/:agent_id/fs/uploads/:id
	POST /api/v1/projects/:pid/agents/:agent_id/fs/uploads/:id/finish
	POST /api/v1/projects/:pid/agents/:agent_id/fs/uploads/:id/direct
	PUT /api/v1/projects/:pid/agents/:agent_id/fs/write
	POST /api/v1/projects/:pid/files/held
	POST /api/v1/projects/:pid/files/send
	POST /api/v1/projects/:pid/transfers/:id/cancel
hosts:annotate
	PUT /api/v1/projects/:pid/hosts/:hid/note
	DELETE /api/v1/projects/:pid/hosts/:hid/tags
	POST /api/v1/projects/:pid/hosts/:hid/tags
	POST /api/v1/projects/:pid/hosts/bulk/tags
	PUT /api/v1/projects/:pid/network-machines/:mac
hosts:enroll
	GET /api/v1/projects/:pid/enrollment-presets
	POST /api/v1/projects/:pid/enrollment-presets
	DELETE /api/v1/projects/:pid/enrollment-presets/:rid
	GET /api/v1/projects/:pid/enrollment-presets/:rid
	PUT /api/v1/projects/:pid/enrollment-presets/:rid
	POST /api/v1/projects/:pid/enrollment-presets/seed
	GET /api/v1/projects/:pid/install-artifacts
	POST /api/v1/projects/:pid/install-artifacts
	DELETE /api/v1/projects/:pid/install-artifacts/:did
	GET /api/v1/projects/:pid/install-artifacts/:did
	GET /api/v1/projects/:pid/join-keys
	POST /api/v1/projects/:pid/join-keys
	DELETE /api/v1/projects/:pid/join-keys/:kid
	GET /api/v1/projects/:pid/pat-tokens
	POST /api/v1/projects/:pid/pat-tokens
	DELETE /api/v1/projects/:pid/pat-tokens/:tid
	GET /api/v1/projects/:pid/pat-tokens/:tid
desktops:open
	GET /api/v1/projects/:pid/agents/:agent_id/desktop/ws
hosts:exec
	POST /api/v1/projects/:pid/agents/:agent_id/exec
	GET /api/v1/projects/:pid/agents/:agent_id/ssh/ws
	GET /api/v1/projects/:pid/agents/:agent_id/terminal/ws
	DELETE /api/v1/projects/:pid/terminals/:id
	GET /api/v1/projects/:pid/terminals/:id/ws
	POST /api/v1/projects/:pid/agents/bulk/connect
	POST /api/v1/projects/:pid/agents/bulk/exec
	GET /api/v1/projects/:pid/bulk_tasks/:id
	POST /api/v1/projects/:pid/bulk_tasks/:id/cancel
	POST /api/v1/projects/:pid/hosts/:hid/containers/:cid/restart
	POST /api/v1/projects/:pid/hosts/:hid/containers/:cid/start
	POST /api/v1/projects/:pid/hosts/:hid/containers/:cid/stop
	GET /api/v1/projects/:pid/bulk_tasks/:id/hosts
	GET /api/v1/projects/:pid/bulk_tasks/:id/hosts/:seq
	POST /api/v1/projects/:pid/bulk_tasks/:id/restore
	POST /api/v1/projects/:pid/bulk_tasks/:id/retry
	POST /api/v1/projects/:pid/package_updates/check
	POST /api/v1/projects/:pid/package_updates/install
	POST /api/v1/projects/:pid/ssh_keys/add
	POST /api/v1/projects/:pid/ssh_keys/remove
	GET /api/v1/projects/:pid/hosts/:hid/new_host_runs
	GET /api/v1/projects/:pid/ready_scripts
	GET /api/v1/projects/:pid/script_hosts
	GET /api/v1/projects/:pid/scripts
	POST /api/v1/projects/:pid/scripts
	DELETE /api/v1/projects/:pid/scripts/:id
	GET /api/v1/projects/:pid/scripts/:id
	PATCH /api/v1/projects/:pid/scripts/:id
	POST /api/v1/projects/:pid/scripts/:id/run
	POST /api/v1/projects/:pid/dispatch
	POST /api/v1/projects/:pid/hosts/:hid/control-proof/rotate
hosts:logs
	GET /api/v1/projects/:pid/agents/:agent_id/plugins/:plugin_id/logs
	GET /api/v1/projects/:pid/hosts/:hid/logs
hosts:manage
	DELETE /api/v1/projects/:pid/hosts/:hid
	POST /api/v1/projects/:pid/hosts/:hid/approve
	POST /api/v1/projects/:pid/hosts/:hid/reject
	POST /api/v1/projects/:pid/hosts/:hid/remove
	POST /api/v1/projects/:pid/hosts/:hid/replace
	POST /api/v1/projects/:pid/hosts/:hid/restore
	POST /api/v1/projects/:pid/hosts/:hid/stop
hosts:read
	GET /api/v1/projects/:pid/agent_upgrades/summary
	GET /api/v1/projects/:pid/agents/:agent_id/sys
	GET /api/v1/projects/:pid/alert_mutes
	GET /api/v1/projects/:pid/alert_rules
	GET /api/v1/projects/:pid/alerts
	GET /api/v1/projects/:pid/alerts/:id
	GET /api/v1/projects/:pid/alerts/summary
	GET /api/v1/projects/:pid/bulk_tasks
	GET /api/v1/projects/:pid/hosts
	GET /api/v1/projects/:pid/hosts/:hid
	GET /api/v1/projects/:pid/hosts/:hid/annotations
	GET /api/v1/projects/:pid/hosts/:hid/config-audit
	GET /api/v1/projects/:pid/hosts/:hid/config-auditors
	GET /api/v1/projects/:pid/hosts/:hid/config-audits
	GET /api/v1/projects/:pid/hosts/:hid/control-proof
	GET /api/v1/projects/:pid/hosts/:hid/preparation
	GET /api/v1/projects/:pid/hosts/:hid/processes
	GET /api/v1/projects/:pid/hosts/:hid/report/contents
	GET /api/v1/projects/:pid/hosts/:hid/reports
	POST /api/v1/projects/:pid/hosts/:hid/reports
	GET /api/v1/projects/:pid/hosts/:hid/reports/:rid
	GET /api/v1/projects/:pid/hosts/:hid/security-checks
	GET /api/v1/projects/:pid/hosts/:hid/security-scan
	GET /api/v1/projects/:pid/hosts/:hid/security-scans
	GET /api/v1/projects/:pid/hosts/:hid/sessions
	GET /api/v1/projects/:pid/hosts/:hid/sysinfo
	GET /api/v1/projects/:pid/hosts/archived
	GET /api/v1/projects/:pid/hosts/by-tag
	GET /api/v1/projects/:pid/hosts/filters
	GET /api/v1/projects/:pid/hosts/pending
	GET /api/v1/projects/:pid/hosts/pending/count
	GET /api/v1/projects/:pid/hosts/places
	GET /api/v1/projects/:pid/display
	GET /api/v1/projects/:pid/hosts/summary
	GET /api/v1/projects/:pid/inspection_runs/:id
	GET /api/v1/projects/:pid/inspection_runs/:id/results
	GET /api/v1/projects/:pid/inspection_runs/:id/results/export
	GET /api/v1/projects/:pid/inspections
	GET /api/v1/projects/:pid/inspections/:id/runs
	GET /api/v1/projects/:pid/preparations
	GET /api/v1/projects/:pid/resumable-job-schedules
	GET /api/v1/projects/:pid/resumable-jobs
	GET /api/v1/projects/:pid/resumable-jobs/:jid
	GET /api/v1/projects/:pid/security-findings
	GET /api/v1/projects/:pid/security-findings/summary
	GET /api/v1/projects/:pid/sessions
	GET /api/v1/projects/:pid/sessions/stats
	GET /api/v1/projects/:pid/topology
	GET /api/v1/projects/:pid/topology/history
	GET /api/v1/projects/:pid/topology/traffic
	GET /api/v1/projects/:pid/hosts/:hid/metrics
	GET /api/v1/projects/:pid/hosts/:hid/timeline
hosts:scan
	POST /api/v1/projects/:pid/hosts/:hid/config-audit
	POST /api/v1/projects/:pid/hosts/:hid/security-scan
	POST /api/v1/projects/:pid/inspections/:id/run
hosts:upgrade
	POST /api/v1/projects/:pid/agent_upgrades
	GET /api/v1/projects/:pid/agent_upgrades/:batch_id
	POST /api/v1/projects/:pid/agents/:agent_id/upgrade
inventory:accept
	DELETE /api/v1/projects/:pid/problems/expected
	POST /api/v1/projects/:pid/hosts/:hid/file-integrity/accept
	POST /api/v1/projects/:pid/inventory/file-changes/accept
	PUT /api/v1/projects/:pid/problems/expected
inventory:history
	GET /api/v1/projects/:pid/hosts/:hid/auth-events
	GET /api/v1/projects/:pid/hosts/:hid/auth-events/summary
	GET /api/v1/projects/:pid/hosts/:hid/command-history
	GET /api/v1/projects/:pid/inventory/auth-events/export
	GET /api/v1/projects/:pid/inventory/auth-events/search
	GET /api/v1/projects/:pid/inventory/command-history/export
	GET /api/v1/projects/:pid/inventory/command-history/search
inventory:policy
	PUT /api/v1/projects/:pid/hosts/:hid/inventory/policy
	DELETE /api/v1/projects/:pid/inventory/backup-checks/:cid
	POST /api/v1/projects/:pid/inventory/backup-checks
	PUT /api/v1/projects/:pid/inventory/backup-checks/:cid
	PUT /api/v1/projects/:pid/inventory/file-watch
	PUT /api/v1/projects/:pid/inventory/policy
inventory:read
	GET /api/v1/projects/:pid/hosts/:hid/autostart
	GET /api/v1/projects/:pid/hosts/:hid/autostart/entries
	GET /api/v1/projects/:pid/hosts/:hid/containers
	GET /api/v1/projects/:pid/hosts/:hid/containers/images
	GET /api/v1/projects/:pid/hosts/:hid/containers/list
	GET /api/v1/projects/:pid/hosts/:hid/credential-files
	GET /api/v1/projects/:pid/hosts/:hid/credential-files/files
	GET /api/v1/projects/:pid/hosts/:hid/developer-tools
	GET /api/v1/projects/:pid/hosts/:hid/developer-tools/items
	GET /api/v1/projects/:pid/hosts/:hid/env
	GET /api/v1/projects/:pid/hosts/:hid/env/summary
	GET /api/v1/projects/:pid/hosts/:hid/changes
	GET /api/v1/projects/:pid/hosts/:hid/file-integrity
	GET /api/v1/projects/:pid/hosts/:hid/file-integrity/changes
	GET /api/v1/projects/:pid/hosts/:hid/file-integrity/files
	GET /api/v1/projects/:pid/hosts/:hid/git-repositories
	GET /api/v1/projects/:pid/hosts/:hid/git-repositories/items
	GET /api/v1/projects/:pid/hosts/:hid/neighbours
	GET /api/v1/projects/:pid/hosts/:hid/neighbours/items
	GET /api/v1/projects/:pid/hosts/:hid/hardware
	GET /api/v1/projects/:pid/hosts/:hid/hardware/items
	GET /api/v1/projects/:pid/hosts/:hid/backups
	GET /api/v1/projects/:pid/hosts/:hid/backups/:cid
	GET /api/v1/projects/:pid/hosts/:hid/services
	GET /api/v1/projects/:pid/hosts/:hid/services/items
	GET /api/v1/projects/:pid/hosts/:hid/inventory/policy
	GET /api/v1/projects/:pid/hosts/:hid/inventory/status
	GET /api/v1/projects/:pid/hosts/:hid/network-security
	GET /api/v1/projects/:pid/hosts/:hid/network-security/items
	GET /api/v1/projects/:pid/hosts/:hid/package-audit
	GET /api/v1/projects/:pid/hosts/:hid/package-audit/items
	GET /api/v1/projects/:pid/hosts/:hid/ssh-audit
	GET /api/v1/projects/:pid/hosts/:hid/ssh-keys
	GET /api/v1/projects/:pid/inventory/compare
	GET /api/v1/projects/:pid/inventory/compare/export
	GET /api/v1/projects/:pid/inventory/env/export
	GET /api/v1/projects/:pid/inventory/changes
	GET /api/v1/projects/:pid/inventory/env/search
	GET /api/v1/projects/:pid/inventory/file-changes
	GET /api/v1/projects/:pid/inventory/stopped
	GET /api/v1/projects/:pid/inventory/backup-check-preview
	GET /api/v1/projects/:pid/inventory/backup-checks
	GET /api/v1/projects/:pid/inventory/backup-checks/:cid/hosts
	GET /api/v1/projects/:pid/inventory/file-watch
	GET /api/v1/projects/:pid/inventory/policy
	GET /api/v1/projects/:pid/inventory/ssh-keys/search
	GET /api/v1/projects/:pid/network-machines
	GET /api/v1/projects/:pid/problems
	GET /api/v1/projects/:pid/vulnerabilities
	GET /api/v1/projects/:pid/vulnerabilities/hosts
inventory:refresh
	POST /api/v1/projects/:pid/hosts/:hid/auth-events/refresh
	POST /api/v1/projects/:pid/hosts/:hid/autostart/refresh
	POST /api/v1/projects/:pid/hosts/:hid/command-history/refresh
	POST /api/v1/projects/:pid/hosts/:hid/containers/refresh
	POST /api/v1/projects/:pid/hosts/:hid/credential-files/refresh
	POST /api/v1/projects/:pid/hosts/:hid/developer-tools/refresh
	POST /api/v1/projects/:pid/hosts/:hid/env/refresh
	POST /api/v1/projects/:pid/hosts/:hid/file-integrity/refresh
	POST /api/v1/projects/:pid/hosts/:hid/git-repositories/refresh
	POST /api/v1/projects/:pid/hosts/:hid/hardware/refresh
	POST /api/v1/projects/:pid/hosts/:hid/backups/refresh
	POST /api/v1/projects/:pid/hosts/:hid/vulnerabilities/refresh
	POST /api/v1/projects/:pid/hosts/:hid/services/refresh
	POST /api/v1/projects/:pid/hosts/:hid/neighbours/refresh
	POST /api/v1/projects/:pid/hosts/:hid/network-security/refresh
	POST /api/v1/projects/:pid/hosts/:hid/package-audit/check-files
	POST /api/v1/projects/:pid/hosts/:hid/package-audit/refresh
	POST /api/v1/projects/:pid/hosts/:hid/ssh-audit/refresh
plugins:manage
	POST /api/v1/projects/:pid/agents/:agent_id/plugins
	PUT /api/v1/projects/:pid/agents/:agent_id/plugins/:plugin_id/settings
	DELETE /api/v1/projects/:pid/agents/:agent_id/plugins/:plugin_id
	PATCH /api/v1/projects/:pid/agents/:agent_id/plugins/:plugin_id
	POST /api/v1/projects/:pid/agents/:agent_id/plugins/:plugin_id/upgrade
	POST /api/v1/projects/:pid/agents/:agent_id/plugins/install_marketplace
	POST /api/v1/projects/:pid/agents/:agent_id/plugins/install_system
	POST /api/v1/projects/:pid/agents/bulk/install_plugin
	POST /api/v1/projects/:pid/agents/bulk/upgrade_plugin
	POST /api/v1/projects/:pid/hosts/:hid/preparation/retry
plugins:read
	POST /api/v1/projects/:pid/agents/:agent_id/plugins/:plugin_id/upgrade_preview
	GET /api/v1/projects/:pid/agents/:agent_id/plugin_compat
	GET /api/v1/projects/:pid/agents/:agent_id/plugins
	GET /api/v1/projects/:pid/agents/:agent_id/plugins/:plugin_id/settings
	GET /api/v1/projects/:pid/plugins/updates
projects:create
	POST /api/v1/projects
projects:delete
	DELETE /api/v1/projects/:pid
projects:pki
	GET /api/v1/projects/:pid/ca
	POST /api/v1/projects/:pid/ca
	GET /api/v1/projects/:pid/certs
	DELETE /api/v1/projects/:pid/certs/:serial
	GET /api/v1/projects/:pid/crl
projects:read
	GET /api/v1/projects/:pid
	GET /api/v1/projects/:pid/members
	GET /api/v1/projects/:pid/desktop_policy
	GET /api/v1/projects/:pid/join_policy
	GET /api/v1/projects/:pid/relay_policy
	GET /api/v1/projects/:pid/direct_policy
	GET /api/v1/projects/:pid/roles
	GET /api/v1/projects/:pid/ssh_policy
	GET /api/v1/projects/:pid/tunnel_policy
	GET /api/v1/projects/:pid/tunnels
projects:read projects:settings
	DELETE /api/v1/projects/:pid/tunnels/:id
hosts:read recordings:read
	GET /api/v1/projects/:pid/shared/:id/ws
projects:secrets
	GET /api/v1/projects/:pid/secrets
	POST /api/v1/projects/:pid/secrets
	DELETE /api/v1/projects/:pid/secrets/:sid
projects:settings
	PATCH /api/v1/projects/:pid
	GET /api/v1/projects/:pid/displays
	DELETE /api/v1/projects/:pid/displays/:id
	POST /api/v1/projects/:pid/members
	DELETE /api/v1/projects/:pid/members/:uid
	DELETE /api/v1/projects/:pid/shared/:id
	PUT /api/v1/projects/:pid/hosts/:hid/relay
	PUT /api/v1/projects/:pid/join_policy
	PUT /api/v1/projects/:pid/relay_policy
	PUT /api/v1/projects/:pid/direct_policy
	PUT /api/v1/projects/:pid/desktop_policy
	PUT /api/v1/projects/:pid/ssh_policy
	PUT /api/v1/projects/:pid/tunnel_policy
recordings:manage
	DELETE /api/v1/projects/:pid/recordings/:id
	PATCH /api/v1/projects/:pid/recordings/:id
recordings:read
	GET /api/v1/projects/:pid/recordings
	GET /api/v1/projects/:pid/recordings/:id
	GET /api/v1/projects/:pid/recordings/:id/cast
	GET /api/v1/projects/:pid/recordings/:id/desktop
	GET /api/v1/projects/:pid/recordings/:id/desktop_pointer
recordings:read recordings:read-input
	GET /api/v1/projects/:pid/recordings/:id/cast_with_input
	GET /api/v1/projects/:pid/recordings/:id/desktop_input
	GET /api/v1/projects/:pid/recordings/:id/download_url
rpc:invoke
	GET /api/v1/projects/:pid/agents/:agent_id/plugin_reports
	GET /api/v1/projects/:pid/hosts/:hid/listeners
	POST /api/v1/projects/:pid/agents/bulk/plugin_call
	POST /api/v1/projects/:pid/agents/bulk/sys_info
	POST /api/v1/projects/:pid/inventory/compare/read
	POST /api/v1/projects/:pid/resumable-job-schedules
	DELETE /api/v1/projects/:pid/resumable-job-schedules/:sid
	POST /api/v1/projects/:pid/resumable-jobs
	POST /api/v1/projects/:pid/resumable-jobs/:jid/cancel
tunnels:open
	POST /api/v1/projects/:pid/tunnels
`

// Need is what a caller of a route needs.
type Need struct {
	Nobody        bool     // no token: it is public, or carries its own credential
	Session       bool     // signed in, an access token will not do
	Administrator bool     // the role admin on the server
	Permissions   []string // all of them
}

// Routes returns the need of each route, by "GET /api/v1/projects/:pid".
func Routes() (map[string]Need, error) {
	needs, err := parse(routeRules)
	if err != nil {
		return nil, err
	}
	out := map[string]Need{}
	for route, need := range needs {
		switch need {
		case needNothing, needAgentCert:
			out[route] = Need{Nobody: true}
		case needSignedIn:
			out[route] = Need{}
		case needPerson:
			out[route] = Need{Session: true}
		case needFullAdmin:
			out[route] = Need{Session: true, Administrator: true}
		default:
			list, everywhere := strings.CutPrefix(need, "everywhere ")
			list, person := strings.CutPrefix(list, needPerson+" ")
			out[route] = Need{Session: person, Administrator: everywhere, Permissions: strings.Fields(list)}
		}
	}
	return out, nil
}

// parse returns the need of each route or tool.
func parse(rules string) (map[string]string, error) {
	out := map[string]string{}
	need := ""
	for line := range strings.SplitSeq(rules, "\n") {
		name, indented := strings.CutPrefix(line, "\t")
		switch {
		case line == "":
		case !indented:
			need = line
		case out[name] != "":
			return nil, fmt.Errorf("%s has two rules", name)
		default:
			out[name] = need
		}
	}
	return out, nil
}
