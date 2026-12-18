# Adding an operation

Server operations that more than one surface exposes live once, in
`internal/operations`. The HTTP API (`internal/api`) and the MCP server
(`internal/mcpserver`) are thin adapters over it: they authenticate the
caller, decode input, call the operation and render the result or
error. No adapter carries business logic, authorization or audit code
of its own.

Today the package holds `list_projects`, `list_hosts`, `get_host`,
`list_processes`, `fs_list`, `fs_read` and `exec`. Other handlers move
over as they are touched (#441).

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
	// (Errorf(KindInvalidArgument, ...), KindOffline, ...) so every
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
carries data read from a host (append `untrusted`).

### 3. Optionally, a REST route

A handler parses HTTP input, builds the caller with `restCaller(c)`,
calls `ops.RestartService.Do(ctx, caller, req)` and maps errors with
`operations.HTTPStatus(err)` (see `writeOpJSONError` in
`internal/api/operations_adapter.go`). Add swagger annotations and run
`scripts/task gen -- swagger`.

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
  the log. Refused calls are recorded too.
- **authorize**: resolves the request's `Scope` (project, host by id or
  hostname, or all visible projects) and calls
  `authz.Authorizer.Authorize(ctx, principal, action, resource)`.
  Deny by default: an operation without an `Action` cannot be defined,
  and a chain without `authorize` cannot be built. Tokens are limited to
  their scopes, members to their project role's permissions, and a host
  must belong to the project it is reached through.
- **rate limit**: for `RateLimited` operations called from MCP (REST
  routes keep their route middleware for now).

Actions are permission slugs from the `role_permissions` table
(`hosts:read`, `files:read`, `hosts:exec`, ...). A new kind of action
needs a constant in `internal/authz` and, if no existing permission
fits, a migration granting it to the right roles.

## Tests

`internal/operations/operations_test.go` checks that every registered
operation declares an action and runs the role × operation matrix; add
the new operation's expected outcomes there. The MCP tests in
`internal/api/handler_mcp_v1_test.go` show how to call a tool through a
real MCP client against an in-process agent.
