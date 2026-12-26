package authz

import (
	"slices"
)

// Action is a named permission, matching a row of the permissions
// table. Every operation declares one.
type Action string

// The actions the operation layer uses today. Their strings are the
// permission slugs seeded by migration 000019.
const (
	// Authenticated needs nothing beyond a verified principal. Used by
	// operations whose result is already filtered to what the caller
	// may see (e.g. listing one's own projects).
	Authenticated Action = "authenticated"
	ProjectsRead  Action = "projects:read"
	HostsRead     Action = "hosts:read"
	HostsExec     Action = "hosts:exec"
	FilesRead     Action = "files:read"
	FilesWrite    Action = "files:write"
	FilesDelete   Action = "files:delete"

	// Host inventory, seeded by migration 000052. Reading the
	// inventory at all shows variable names and masked values; the
	// unredacted values and the command history are separate
	// permissions because they routinely hold credentials.
	InventoryRead    Action = "inventory:read"
	InventorySecrets Action = "inventory:secrets"
	InventoryHistory Action = "inventory:history"
	InventoryRefresh Action = "inventory:refresh"
	InventoryPolicy  Action = "inventory:policy"
	// InventoryAccept accepts changes of watched files and marks
	// problems as expected, seeded by migration 000108.
	InventoryAccept Action = "inventory:accept"
)

// Host lifecycle and agent RPC actions. HostsManage and
// HostsUpgrade are seeded by migration 000051.
const (
	// RPCInvoke covers the programmatic fan-out RPCs (bulk sysinfo,
	// bulk plugin calls).
	RPCInvoke Action = "rpc:invoke"
	// HostsManage approves, rejects, archives and restores hosts.
	HostsManage Action = "hosts:manage"
	// HostsUpgrade upgrades agents, one or a batch at a time.
	HostsUpgrade Action = "hosts:upgrade"
)

// Plugin and host security actions, seeded by migration
// 000056.
const (
	// PluginsRead lists the plugins installed on a host, how they were
	// installed, and their compatibility.
	PluginsRead Action = "plugins:read"
	// PluginsManage installs, upgrades, removes, enables and disables
	// plugins on hosts, and refreshes the server's marketplace index.
	PluginsManage Action = "plugins:manage"
	// HostsScan runs security scans and config audits on hosts. Their
	// stored results are read with HostsRead.
	HostsScan Action = "hosts:scan"
)

// Activity log and host log actions. ActivityRead and
// ActivityExport are seeded by migration 000019, HostsLogs by 000058.
const (
	// ActivityRead lists and searches a project's activity log.
	ActivityRead Action = "activity:read"
	// ActivityExport downloads a project's activity log as JSONL or
	// CSV.
	ActivityExport Action = "activity:export"
	// HostsLogs reads the agent and plugin log lines a host forwards.
	HostsLogs Action = "hosts:logs"
)

// Host annotation actions, seeded by migration 000063. Reading
// a host's notes and tags uses HostsRead; editing them needs
// HostsAnnotate, a permission below host lifecycle (HostsManage) so an
// operator can label hosts without approving or archiving them.
const (
	// HostsAnnotate edits a host's notes and tags.
	HostsAnnotate Action = "hosts:annotate"
)

// Project, user and role administration actions.
// ProjectsSecrets is seeded by migration 000059, the others by 000019.
const (
	// ProjectsCreate creates projects: a server permission (the
	// principal's global role must hold it).
	ProjectsCreate Action = "projects:create"
	// ProjectsDelete deletes projects: a server permission.
	ProjectsDelete Action = "projects:delete"
	// ProjectsSettings edits a project's settings and its members.
	ProjectsSettings Action = "projects:settings"
	// ProjectsSecrets lists, creates and revokes a project's secrets.
	ProjectsSecrets Action = "projects:secrets"
	// AdminUsers manages user accounts: a server permission.
	AdminUsers Action = "admin:users"
	// AdminRoles manages roles: a server permission.
	AdminRoles Action = "admin:roles"
	// AdminSettings edits server-wide settings: a server permission.
	AdminSettings Action = "admin:settings"
)

// Terminal recording actions, seeded by migration
// 000060. Opening a terminal and dispatching a command to a project's
// sessions are HostsExec; listing sessions is HostsRead.
const (
	// RecordingsRead lists a project's recordings, reads their metadata
	// and shows and downloads what was on the screen.
	RecordingsRead Action = "recordings:read"
	// RecordingsReadInput, beside RecordingsRead, also reads what was typed.
	// Seeded by migration 000126.
	RecordingsReadInput Action = "recordings:read-input"
	// RecordingsManage renames and deletes recordings.
	RecordingsManage Action = "recordings:manage"
)

// Alert actions, seeded by migration 000073. Reading alerts and
// rules needs HostsRead and the permission to read what they are about.
const (
	// AlertsAck acknowledges alerts.
	AlertsAck Action = "alerts:ack"
	// AlertsManage changes alert rules.
	AlertsManage Action = "alerts:manage"

	// TunnelsOpen forwards ports through a host.
	TunnelsOpen Action = "tunnels:open"
	// DesktopsOpen shows a host's desktop, with mouse and keyboard.
	DesktopsOpen Action = "desktops:open"
)

// Account, enrollment and agent actions. HostsEnroll
// and ProjectsPKI are seeded by migration 000061.
const (
	// Public needs no principal at all: the request carries its own
	// credential (a password, the bootstrap secret, an enrollment
	// token) or asks for nothing secret. It is still an explicit
	// action, declared by the operation, never a default.
	Public Action = "public"
	// ChangeAccount changes the caller's own account: the password, the
	// sessions, the personal access tokens. It needs no permission, but a
	// browser session: whoever finds a token must not be able to make
	// another one, or to lock its owner out.
	ChangeAccount Action = "account:change"
	// BackUpServer makes, downloads and deletes backups of the whole server.
	// The backup has every password hash and key, so it takes a browser session
	// of a full administrator, and no role or token can be given it.
	BackUpServer Action = "server:backup"
	// ManageSecondFactor reads and changes the caller's own second factor.
	// It takes a browser session, as ChangeAccount does. It and SignOut are
	// all that a principal with MustSetUp may do.
	ManageSecondFactor Action = "account:second_factor"
	// SignOut ends the session or token that the call came with.
	SignOut Action = "account:sign_out"
	// HostsEnroll issues, lists and revokes a project's enrollment
	// tokens and install links, and manages its enrollment presets.
	HostsEnroll Action = "hosts:enroll"
	// ProjectsPKI reads and initialises a project's CA, lists and
	// revokes the certificates it issued and publishes its CRL.
	ProjectsPKI Action = "projects:pki"
	// AgentEnroll is an agent redeeming its enrollment token for a
	// certificate, AgentLink an agent opening its link. Only agent
	// principals perform them, and only for their own project and
	// host; no user ever does.
	AgentEnroll Action = "agent:enroll"
	AgentLink   Action = "agent:link"
)

// serverAction reports whether action is a server permission: the
// global role must hold it, whatever the project.
func serverAction(action Action) bool { return slices.Contains(serverActions, action) }

// agentAction reports whether action is one only agents perform.
func agentAction(action Action) bool { return action == AgentEnroll || action == AgentLink }
