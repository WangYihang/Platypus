# Stable error codes of the API (#547)

**Status: accepted** (2026-12-22). Built; what is left is to
remove the `Kind` aliases. For users of the API: [the guide](../api.md#errors).

## Facts that shape the design

| Fact | Where | Consequence |
|---|---|---|
| Every operation error has one of 12 kinds, each with a name and a status | `internal/operations/errors.go` | The names become the general codes |
| MCP tools already answer `<kind>: <text>` | `mcpserver/server.go` | REST and MCP share one vocabulary |
| Five codes exist already, all on 409, some with extra fields; the web UI and `platypus-cli` read them | `writePluginError`, `writeResumableError` | They keep their names, fields and place |
| `offline` and `not_found` are both 404 | `HTTPStatus` | The web UI compares the text `agent not connected`; a code replaces that |
| About 80 places write `gin.H{"error": …}` by hand, and about 40 answer files, RPC and bulk routes as plain text | `internal/api`, `internal/core` | Two shapes today, one afterwards |
| `unsupported` and `unavailable` are both used for "not configured on this server" | `ops_*.go` | A client cannot tell whether waiting helps |
| `Retry-After` is sent in one place, to agents | `handler_agent_link_v2.go` | Both rate limits can send it too |

## The answer

```json
{"error": "agent not connected", "code": "offline"}
```

* `error` is text for people and may change. `code` is stable. Both are always
  there, as `application/json`.
* Some codes add fields beside them, as today: `permission`, `active_job_id`,
  `missing`, `key_id`, `scope_change`. The docs list them per code.
* A client that meets a code it does not know goes by the status.

## Where codes come from

One list of constants, `type Code string` in `internal/apierror`, with one
table beside it: status and whether to retry; the comment of a constant says
what it means. It is a package of its own because `internal/core` and
`internal/webui` answer errors too and cannot import `internal/operations`.
`Kind` goes away: its values become codes, so there is one classification and
not two. Until the branches in flight are merged, `Kind` and `KindConflict` are
aliases of `Code` and `CodeConflict`; then a mechanical rename removes them.

| Code | Status | Retry |
|---|---|---|
| `invalid_argument` | 400 | no |
| `unauthenticated` | 401 | after signing in |
| `forbidden` (+`permission`) | 403 | no |
| `not_found` | 404 | no |
| `offline` | 404 | when the host is back |
| `canceled`, new | 408 | no |
| `request_timeout`, new | 408 | yes |
| `conflict` | 409 | no |
| `gone`, new | 410 | no |
| `too_large`, new | 413 | no |
| `range_not_satisfiable`, new | 416 | no |
| `rate_limited` | 429 | after `Retry-After` |
| `internal` | 500 | reads only |
| `unsupported` | 501 | no: upgrade the agent |
| `upstream` | 502 | reads only: a change may have happened |
| `unavailable` | 503 | yes |
| `not_configured`, new | 503 | **no**, though many HTTP libraries retry every 503: ask whoever runs the server |
| `timeout` | 504 | reads only, as `upstream` |

More precise codes, only where a client acts on them:

| Code | Status | Origin |
|---|---|---|
| `needs_agent_upgrade`, `unsupported_plugin`, `publisher_not_trusted`, `publisher_key_conflict`, `scope_change_needs_approval` | 409 | exist |
| `already_exists` | 409 | new: name taken, so a script can go on |
| `changed_meanwhile` | 409 | with `If-Match`: somebody saved it after it was read |
| `already_running` (+`active_job_id`) | 409 | new: resumable jobs |
| `plugin_not_installed` (+`plugin_id`) | 502 | new: the web UI finds this in the text today |

A new code is a constant, a row and a changelog line. A code is not renamed
or given another meaning; one that goes is in the changelog, as [the promise](../api.md#what-stays-stable) says. Outcomes of single hosts in a
bulk task have codes of their own and are not part of this list.

## The places that write errors

* The text of `internal` is fixed, for REST and MCP: the cause may hold a path
  or a query, so it goes to the log only.
* One function, `writeError(c, err)`, writes every error: code, status and
  extra fields (from the cause). Outside `internal/api` it is `apierror.Write`. The ten writers of today go.
* A handler that refuses input itself calls `writeError(c, Errorf(CodeInvalidArgument, …))`.
* The plain-text answers become JSON. So do a panic (empty body today) and an
  unknown path under `/api/`. `HEAD` has no body, as HTTP demands.
* `Retry-After` is sent only where the server knows a time: on both rate
  limits, not with `offline`, `unavailable` or `not_configured`.
* An unknown path under `/api/` answers as before with and without a token, so
  that it does not tell which routes exist.
* **Not covered**, because no API client reads them: the agent link and
  enrollment, install scripts, probes, and `/api/v1/mcp`, whose
  errors have the format of MCP.

## Existing clients

| Client | Effect |
|---|---|
| Web UI | Changed with the server: one error class with `status`, `code` and fields replaces the parsing in `humanizeError`, `deniedPermission` and `installErrors`. Without a code (older server, proxy) it goes by status, as today |
| A web UI tab opened before the upgrade | Works. A failed upload, archive or cancel shows the JSON instead of its text until reloaded |
| `platypus-cli` | Reads `error` and the existing codes; no change needed |
| Agents, any version | Not affected: their routes are not covered |
| Scripts | `error` and nearly all statuses stay. The changes are in the changelog: plain text becomes JSON, "not configured" is always 503 (in some places 501 before), an error a plugin manager reports is 502 (500 before), and 424 is gone |

`offline` stays 404: the web UI relies on it in several places, and the code
now says what the status cannot.

## Spec and docs

* All documented errors refer to one definition, or to one that adds fields to
  it. `swag` lists the constants and their comments as the enum of `code`.
* `docs/api.md` is the guide from the issue: tokens and scopes, paging, errors,
  limits, long-running tasks, stability. A test compares its table of codes
  with the one in Go. The README links it.

## Tests that keep it so

1. **No other writer.** Like `operations_guard_test.go`, it type-checks the
   packages and fails when a handler answers with a status of 400 or more, or
   with one it cannot work out, other than through `writeError`. It has no
   list of exceptions but the routes above, and proves on a fixture that it
   sees each way.
2. **Real answers.** Each registered route is called without a token and with
   a bad one, and a sample per writer with bad input; every error must have
   both fields and a code from the table with that status.
3. **The spec.** Every 4xx and 5xx in `swagger.json` has the common shape. This
   covers what #546 adds.

## Steps

1. Codes, table, `writeError`, its use everywhere, tests 1 and 2.
2. Spec annotations and test 3. #546 can start from here.
3. Web UI.
4. `Retry-After` on both rate limits, guide, stability policy, changelog.

## Decided

| Question | Answer |
|---|---|
| Plain-text errors become JSON, without a transition | Yes: v2.0.0 is the time, and the issue asks for one shape |
| "Not configured" is always `not_configured`, 503 | Yes |
| `offline` keeps 404 | Yes |
| `Kind` is replaced rather than kept beside codes | Yes: many lines, but mechanical, and one list remains |
