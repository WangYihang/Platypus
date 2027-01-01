# Adding an operation

Server operations that more than one surface exposes live once, in
`internal/operations`. The HTTP API (`internal/api`) and the MCP server
(`internal/mcpserver`) are thin adapters over it: they authenticate the
caller, decode input, call the operation and render the result or
error. No adapter carries business logic, authorization or audit code
of its own.

Today the package holds `list_projects`, `list_hosts`, `get_host`,
`list_processes`, `exec`, the file operations (`fs_list`, `fs_read`,
`fs_stat`, `fs_remove`, `fs_rename`, `fs_mkdir`, `fs_chmod`, and
`fs_download`, `fs_archive`, `fs_scan`, `fs_upload`, `fs_preview_token`
for the streaming routes), the transfer operations (`list_transfers`,
`list_all_transfers`, `cancel_transfer`), the host lifecycle
(`list_pending_hosts`, `count_pending_hosts`, `list_archived_hosts`,
`approve_host`, `reject_host`, `archive_host`, `restore_host`,
`replace_host`, `stop_agent`, `remove_host`), the live
and bulk agent RPCs (`agent_sysinfo`, `host_sysinfo`, `bulk_exec`,
`bulk_connect`,
`bulk_sysinfo`, `bulk_plugin_call`), the stored bulk tasks
(`bulk_task_list`, `bulk_task_get`, `bulk_task_hosts`,
`bulk_task_host`, `bulk_task_cancel`, `bulk_task_retry`), the host control proof
(`get_control_proof`, `rotate_control_proof`), topology (`topology`,
`link_history`), the usage of a host over time (`host_metrics`), what uses its disk space
(`get_host_disk_space`, `search_host_disk_space`), the logs of many hosts (`search_logs`) and agent upgrades (`upgrade_agent`,
`upgrade_summary`, `start_upgrade_batch`, `get_upgrade_batch`), agent
plugins (`list_plugins`, `plugin_logs`, `plugin_compat`, `plugin_reports`,
`install_plugin`, `uninstall_plugin`, `enable_plugin`, `get_plugin_settings`,
`save_plugin_settings`), the plugin
marketplace (`search_marketplace`, `marketplace_versions`,
`marketplace_status`, `refresh_marketplace`), security scans
(`security_scan`, `get_security_scan`, `list_security_scans`,
`list_security_checks`, `list_security_findings`), config audits
(`config_audit`, `get_config_audit`, `list_config_audits`,
`list_config_auditors`), resumable plugin jobs and their schedules
(`list_resumable_jobs`, `get_resumable_job`, `start_resumable_job`,
`cancel_resumable_job`, `list_resumable_schedules`,
`create_resumable_schedule`, `delete_resumable_schedule`), the activity
log (`list_activities`, `list_all_activities`, `export_activities`,
`export_all_activities`), a host's forwarded logs (`host_logs`), the host inventory operations (`get_host_environment`,
`list_command_history`, their refreshes, the inventory policy,
collection status, the fleet search and export, and the host
comparison `compare_hosts`, `export_host_comparison` and
`read_host_lists`, see
docs/host-inventory.md), containers (`container_logs`, `start_container`,
`stop_container`, `restart_container`), project administration (`create_project`,
`get_project`, `delete_project`, `set_project_ai_summaries`,
`set_project_log_forward_level`, `list_project_members`,
`add_project_member`, `remove_project_member`), project secrets
(`list_project_secrets`, `create_project_secret`,
`revoke_project_secret`), users (`list_users`, `get_user`,
`create_user`, `update_user`, `delete_user`), links for new users and new
passwords (`list_account_links`, `create_invitation`, `create_password_link`,
`delete_account_link`, `look_at_account_link`, `use_invitation`,
`use_password_link`) and roles
(`list_permissions`, `list_roles`, `get_role`, `create_role`,
`update_role`, `delete_role`), agent sessions (`list_sessions`,
`list_host_sessions`, `dispatch`), the interactive terminal
(`open_terminal`) and terminal recordings (`list_recordings`,
`get_recording`, `open_recording_cast`, `recording_download_url`,
`update_recording`, `delete_recording`), sign-in and the caller's own
account (`auth_info`, `bootstrap`, `login`, `logout`,
`change_password`, `list_auth_sessions`, `revoke_auth_session`,
`issue_pat`, `issue_cli_code`, `exchange_cli_code`, `list_pats`, `get_pat`,
`new_pat_secret`, `end_old_pat_secret`, `revoke_pat`,
`list_my_permissions`), enrollment (`issue_enrollment_token`,
`list_enrollment_tokens`, `get_enrollment_token`,
`revoke_enrollment_token`, the install artifacts and enrollment
presets), the project PKI (`get_project_ca`, `init_project_ca`,
`list_issued_certs`, `revoke_issued_cert`, `build_crl`), server
settings (`list_settings`, `set_setting`, `reset_setting`, `get_server_backup`,
`get_new_version`, `hide_new_version`, `get_usage_statistics`,
`set_usage_statistics`), backups of the server from the web UI
(`get_backup_job`, `start_backup`, `delete_backup`, `link_backup`,
`open_backup_download`), a backup that a new server restores (`start_restore`,
`get_restore`, `upload_restore_part`, `unlock_restore`, `confirm_restore`,
`cancel_restore`) and what
agents themselves do (`enroll_agent`, `accept_agent_link`,
`renew_agent_cert`).

## Callers

An adapter authenticates the caller before it calls an operation
(`internal/authn`: session and token verification, WebSocket tickets,
agent certificates and enrollment tokens) and names it in a `Caller`
whose `authz.Principal` is one of:

- a **user**, by session or personal access token;
- a **grant**, a verified capability for one resource (a signed
  preview URL);
- an **agent**, authenticated by the enrollment token it redeemed or
  the certificate it proved in the link handshake (#426). An agent is
  not a user: it may perform the agent actions (`agent:enroll`,
  `agent:link`) on its own project and host and nothing else, and no
  user may perform them;
- **nobody**, for the few operations whose action is `authz.Public`
  (sign-in, bootstrap, the public auth info). `Public` is still an
  action: `define` requires every operation to declare one, and an
  operation with any other action refuses an unauthenticated caller.

A personal access token's effective permissions in a project are its
scopes intersected with its owner's role in that project (for a server
permission, the owner's global role), on every surface. A token
without scopes may do nothing.

A resumable job schedule fires through `start_resumable_job` too
(`Service.ScheduledStart`, origin `schedule`), as the schedule's
creator: a creator who may no longer start the job (left the project,
lost `rpc:invoke` or what the plugin's method needs, was deleted) gets a denied audit row instead of a
job, and the schedule is disabled with its `disabled_reason`.

A request that names a plugin and a method sets `Scope.Plugin`; the
authorize interceptor then also checks what `systemPluginRules`
(`internal/operations/plugin_calls.go`) says that method needs. A new
method of a system plugin has to be added there: until then it is
refused, and `TestSystemPluginRulesCoverManifests` fails.

Changes other parts of the server must follow at once go through
`Deps.Hooks`, called after the change is stored: `UserChanged` and
`RoleChanged` invalidate cached tokens (#439), `LogForwardLevel`
relays a project's log level to the agents.

An install resolves its plugin build (inline upload, marketplace
download, staged system bundle) through the request's `Resolve`
callback, which the operation calls only once the caller is
authorized: a refused caller never makes the server download or read a
bundle.

## The three steps

### 1. Write the operation

In `internal/operations/ops_<area>.go`:

```go
// The request type. JSON names and jsonschema descriptions become the
// MCP input schema; fields tagged json:"-" are for in-process adapters.
type RestartServiceRequest struct {
	HostTarget          // host by id or unique hostname, optional project
	Name string `json:"name" jsonschema:"Service name, as systemctl knows it."`
}

// Every request declares the resource it acts on. The authorize
// interceptor reads it; an operation never looks up permissions itself.
func (r *RestartServiceRequest) scope() Scope { return Scope{Host: &r.HostTarget} }

type RestartServiceResult struct {
	OK bool `json:"ok"`
}

func (s *Service) registerServices() {
	s.RestartService = define(s, Spec{
		Name:       "restart_service",
		Action:     authz.HostsExec,          // required: define panics without one
		SideEffect: Destructive,              // ReadOnly, Additive or Destructive
		RateLimited: true,                    // draws on the per-user agent-call budget
		Audit:      &AuditSpec{Category: storage.CategoryAgent, Action: "service.restart"},
	}, s.restartService)
}

func (s *Service) restartService(ctx context.Context, c *Call, req *RestartServiceRequest) (*RestartServiceResult, error) {
	// c.Host is the resolved, authorized host. Return *Error values
	// (Errorf(apierror.CodeInvalidArgument, ...), apierror.CodeOffline, ...) so every
	// adapter maps them the same way.
	...
}
```

Add the field (`RestartService *Op[RestartServiceRequest, RestartServiceResult]`)
to `Service` and call `registerServices()` from `New`.

### 2. Expose it over MCP: one table entry

In `internal/mcpserver/tools.go`:

```go
toolFor(ops.RestartService,
	"Restart a systemd service on a host.",
	func(q *operations.RestartServiceRequest, _ *operations.RestartServiceResult) string {
		return "restarted " + q.Name
	}),
```

The tool's name, input and output schemas and annotations
(`readOnlyHint` / `destructiveHint`) come from the operation. A tool
with side effects that should be opt-in is wrapped in `withGate`, like
`exec` with `--mcp-allow-exec`. Say in the description when the result
carries data read from a host (append `untrusted`). A tool that answers
with a projection of the operation's result (a summary in place of a
large snapshot) uses `toolMapped`. Every tool needs an `AuditSpec`, and
every tool with side effects a gate (`TestToolTable`); bound what the
operation returns for non-REST callers with `c.Caller.Origin.bounded()`.

### 3. Optionally, a REST route

A handler parses HTTP input, builds the caller with `restCaller(c)`,
calls `ops.RestartService.Do(ctx, caller, req)` and gives any error to
`writeError(c, err)` (`internal/api/errors.go`), which answers
`{"error": ..., "code": ...}` with the status of the code. For input it
refuses itself it calls `badRequest(c, "...")`. There is no other way to
answer an error, and a test (`errors_guard_test.go`) holds that. The route
carries `RequireAuth` only: the operation decides. When the body does not
parse, call the operation's `Check` (authorization only) first, so a caller
without access still gets the refusal and not a 400 (`writeUnparsed`). Add
swagger annotations, with `errorJSON` for errors, `deniedJSON` for a 403 and the
operation's name as `@ID`, and run `scripts/task gen -- swagger`. A test
(`spec_test.go`) fails for a route that is not described; one that no client
calls goes on its list `internalRoutes` with the reason. The API reference also
needs [an example and its permission](../../CONTRIBUTING.md#types-of-the-rest-api).

The codes and their statuses are the table in `internal/apierror`. Take the
one that tells a client what to do: `not_configured` when only whoever runs
the server can help, `unavailable` when trying again can, `unsupported` when
the agent is too old. An `internal` error (`apierror.CodeInternal`) is shown to nobody:
its text goes to the log, so never use it for something the caller should
read. A new code is a constant, a row in that table and a line in the
changelog; a code is never renamed. See
[Stable error codes](../design/error-codes.md).

Streaming routes (downloads, uploads, archives) keep their streaming
in the handler. They call an operation that only authorizes and
resolves the host, and returns a `HostFiles` handle: it opens agent
streams of the kinds the operation's action allows (`files:read`:
read, scan, archive; `files:write`: write) and no others. The handler
never touches the agent link or storage itself.

The terminal WebSocket works the same way: `open_terminal`
(`hosts:exec`) authorizes the caller, checks the agent belongs to the
project and resolves its live link (on this replica or, with several
replicas, relayed to the one holding it), and returns a `Terminal`. Its
only stream is the agent's PTY (`OpenShell`); `Moving` tells the
handler whether a cut stream was a drain moving the link, and `Closed`
writes the `shell.close` activity row (the operation writes
`shell.open`, refused attempts included). The WebSocket bridge, the
recording and the drain handling stay in the handler.
With `keep` the shell goes on without its connection: `attach_terminal`
and `close_terminal` ask again for `hosts:exec` on its host and find only
the caller's own, `list_terminals` lists those, and the access is checked
for the sign-in that attached last ([design](../design/terminal-stays.md)).
Who looks on at it or types into it comes through `look_on_terminal`; its
`Viewer` checks the access of that person for as long as they are there
([design](../design/share-terminal.md)). A recording's
cast is read the same way: `open_recording_cast` returns a handle that
reads that one object of the store.

Query parameters that need validating after authorization (a session
page's `limit`, a recording cursor) are passed to the operation as
strings, so a caller without access is refused rather than told what
is wrong with them.

## What the layer does for you

`define` wraps the operation's run function in a fixed interceptor
chain:

```
trace → audit → authorize → rate limit → run
```

- **trace**: a span per call and a log line with the outcome.
- **audit**: one activity-log row (actor, token, project, host, outcome,
  and for MCP the origin and client name/version). Reads are audited
  for MCP calls only (`AuditSpec.Reads`), so the web UI does not flood
  the log. Refused calls are recorded too, under the project the
  request named.
- **authorize**: resolves the request's `Scope` (project, host by id or
  hostname, a transfer or another object of the project such as a
  resumable job, a schedule or a terminal recording, the agents of a bulk call, a
  server-wide resource, an object of the caller's own such as a
  session or token (`Scope.Personal`: another user's reads as not
  found), the agent's own host (`Scope.OwnAgent`), or all visible
  projects) and calls
  `authz.Authorizer.Authorize(ctx, principal, action, resource)`.
  Deny by default: an operation without an `Action` cannot be defined,
  and a chain without `authorize` cannot be built. Tokens are limited to
  their scopes, members to their project role's permissions, and a host,
  a transfer or a recording must belong to the project it is reached through
  (ownership is authz's decision; the lookup only resolves). A
  server-wide resource (`Scope.Global`) needs a global role holding
  every permission of the builtin admin role. A server permission
  (`Scope.Server`: creating and deleting projects, users, roles) needs
  a global role holding that one permission. A request that hands out
  permissions (`Scope.Grants`: a member's or user's role, a role's
  permissions, or the role of the user, project member or role being
  changed or removed) also needs the caller to hold each of them, so
  nobody grants or edits more than they have, or demotes or removes a
  member who holds more; the global admin holds everything. A
  project always keeps one admin (a member whose role holds
  `projects:settings`): removing or demoting the last one is a
  conflict. A signed preview URL is
  an `authz.Grant`: it allows `files:read` on one project, agent and
  path, nothing else. A bulk call (`Scope.Bulk`) is authorized on its
  project, then agent by agent in request order: the first one that is
  unknown or in another project refuses the whole call by name
  (`agent X not in project P`), before any agent is called.
  A stored bulk task (`Scope.BulkTask`) is authorized with the
  permission of what it does, not the operation's own: reading a bulk
  command needs `hosts:exec`.
  Lists filter with authz's visibility answers instead of deriving
  their own: `VisibleProjects` for projects and hosts,
  `SeesAllGlobalActivity` for the project-less activity rows a
  project's log may merge in (all of them for a global admin, the
  caller's own otherwise).
- **rate limit**: one token from the caller's RPC budget for
  `RateLimited` operations, from every transport. It runs after
  authorize, so a refused caller gets its 403 and is not charged, and
  once per call: REST routes carry no rate-limit middleware of their
  own. Running out is a refusal (429, code `rate_limited`).

Classify every check you move: permissions, ownership ("this host or
transfer belongs to this project") and visibility go into
`internal/authz`; input validation and business rules stay in the
operation; what the agent enforces itself (path limits, plugin
capabilities) stays there as defence in depth.

Actions are permission slugs from the `role_permissions` table
(`hosts:read`, `files:read`, `hosts:exec`, ...). A new kind of action
needs a constant in `internal/authz` and, if no existing permission
fits, a migration granting it to the right roles.

## Tests

`internal/api/operations_guard_test.go` is the guard: it fails when a
non-test file of `internal/api` calls storage (`storage.DB` or a
repository), the agent link (`core.AgentLinkService`,
`link.Session`, `core.CallAgentRPC`) or the activity recorder
(`activity.Record`, an `activity.Recorder`) directly. There is no
allowlist: every handler goes through an operation (#441), and the
guard proves it still sees each kind of bypass on the files in
`internal/api/testdata/guardfixture`. An operation's activity row is
written by its audit interceptor; one written later, when a transfer
finishes, goes through `operations.TransferAudit`, and the server's own
start and stop through `operations.RecordServerEvent`.

Routes carry only HTTP concerns: authentication (`RequireAuth`,
`RequireAuthWS`, `RequireFsReadAuth`), CORS, compression, tracing and
metrics. There is no permission middleware left to mount; /notify
events reach only the connections whose user holds the event's
permission in its project (`NotifyVisibility`, from
`authz.CanSeeProject`).

`internal/operations/operations_test.go` checks that every registered
operation declares an action and runs the role × operation matrix; add
the new operation's expected outcomes there. The MCP tests in
`internal/api/handler_mcp_v1_test.go` show how to call a tool through a
real MCP client against an in-process agent.
