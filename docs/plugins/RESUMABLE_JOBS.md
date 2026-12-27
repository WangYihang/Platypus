# Resumable plugin jobs

Some plugin work cannot finish in one invocation. A call is bounded by
the manifest's `max_invocation_ms` and `max_memory_mb`, while the cost
of an audit, a search or an export depends on the host. Such a plugin
can split its work into **segments**. The **server** drives the job: it
invokes one segment, waits a short pause, then invokes the next, until
the plugin says it is done. Every segment is an ordinary
server-initiated call, so it is visible, cancellable and logged. The
agent never does work on its own schedule.

Implementation: `internal/resumable` (runner, protocol helpers),
`internal/storage/resumable_jobs.go` (persistence),
`internal/api/handler_resumable_jobs_v1.go` (REST). Protocol messages:
`PluginContinuation` / `PluginProgress` in `proto/v2/plugin.proto`.

## Protocol

A plugin opts in by returning a continuation marker next to its normal
payload.

### Generic plugin calls (`RpcRequest.plugin_call`)

The request payload is a JSON object. The response marker is its
top-level `continuation` key.

```text
segment 1 request   {"root": "/srv", "continuation": {"token": ""}}
segment 1 response  {"hits": [...], "continuation": {"token": "q-1",
                     "progress": {"done": 120, "total": 900, "note": "/srv/app"}}}
segment 2 request   {"root": "/srv", "continuation": {"token": "q-1"}}
segment 2 response  {"hits": [...]}          <- no marker: the job is done
```

The server sends the `continuation` object on **every** segment, with
an empty token on the first one. Its presence means "the caller drives
continuation, you may stop early". A request without it comes from a
one-shot caller (the plain plugin-call endpoint) that
never sends a next segment. In that case the plugin must finish the
work in that one call, or report truncation in its own result.

| Field                         | Type   | Meaning                                             |
|-------------------------------|--------|-----------------------------------------------------|
| `continuation.token`          | string | Opaque resume token. Empty or absent means done.    |
| `continuation.progress.done`  | uint64 | Units of work done so far (whole job).              |
| `continuation.progress.total` | uint64 | Total units, `0` if not known yet.                  |
| `continuation.progress.note`  | string | Free text shown to the operator.                    |

The counters may be JSON numbers or decimal strings (protojson writes
64-bit integers as strings).

### Typed RPCs

A typed RPC carries the same marker as an optional proto field, so the
agent bridge's protojson round-trip keeps it:

- `ConfigAuditRequest.continuation` (field 6): set on every segment of
  a job (empty token on the first one), unset on a one-shot audit.
- `ConfigAuditResponse.continuation` (field 8): the plugin sets it while
  work remains.

Every JSON key of the marker is a single lower-case word, so the
snake_case and lowerCamelCase spellings are the same.

### Rules for plugin authors

1. **Keep resume state in `host_kv`**, keyed by the token. The token
   itself should stay small.
2. **Return the cumulative result.** Every segment returns the result
   of the whole job so far. The server keeps only the latest one and
   never merges.
3. **An empty token means a new round.** Start from scratch and do
   not resume stale state.
4. **No continuation object means a one-shot caller.** Do not stop
   early, because nobody will call the next segment.
5. **Plugins that do not opt in** never return a marker, so their job
   completes after one segment.
6. A malformed marker (for example a non-string token) fails the job.

## Job lifecycle

| State       | Meaning                                                                    |
|-------------|----------------------------------------------------------------------------|
| `running`   | Segments are being dispatched. The next one is due at `next_run_at_ms`.    |
| `paused`    | The agent is offline, or a transient error happened. Resumes from the token.|
| `done`      | The last segment returned no continuation.                                 |
| `failed`    | Plugin error, too many consecutive transient errors, or too many segments. |
| `cancelled` | An operator cancelled the job. Its in-flight segment is aborted.           |

- **One active job** (`running` or `paused`) per (agent, plugin,
  method). A second start returns `409` with `active_job_id`.
- **Pause between segments:** 5 s by default. Set it server-wide with
  `--resumable-pause` / `PLATYPUS_RESUMABLE_PAUSE`, or per job and per
  schedule with `pause_ms` (at most 1 h).
- **Agent offline:** the job pauses and keeps its token. When the agent
  reconnects, the next segment resumes from that token.
- **Errors:** a plugin error fails the job at once and keeps the last
  good result. Transport errors are retried after 30 s, and the job
  fails after 5 in a row. A job that still asks for more work after
  10,000 segments fails, so a plugin bug cannot loop forever.
- **Server restart:** jobs are stored in the database. After a restart,
  the runner re-runs the interrupted segment from the last token. A
  `security_scan` is a single segment, so it begins again.
- **Permission:** each segment first asks whether who started the job may still
  do so on this host. If not, the job fails and the host is not asked. That is about
  the user: a job goes on when the token that started it has expired. Security scans
  and config audits are also [tasks](../hosts.md#tasks), and end with their token.

## Agent requirements

Resumable jobs need an agent that advertises the `plugin_continuation`
feature flag. Older agents reject the `continuation` field on typed
requests, so the job would fail mid-way. Instead:

- Starting a job on such an agent returns `409` with
  `"code": "needs_agent_upgrade"` and the error
  `needs agent upgrade: missing feature plugin_continuation`.
- A schedule firing for such an agent records a `failed` job carrying the
  same reason, and fires normally once the agent is upgraded.
- An active job whose agent no longer advertises the flag fails with the
  same reason before its next segment.

An agent advertises its features on enroll and on every reconnect; see
`internal/plugincompat`.

## Schedules

A schedule starts a fresh job (a new round, with no token) when it is
due. The cadence is `once`, `hourly`, `daily` or `weekly`. A schedule
targets either one agent or, with an empty `agent_id`, every approved
host of the project that has an agent. A firing is skipped for an agent
whose previous job is still active. If the server was down, missed runs
collapse into one.

## REST API

Reads need `hosts:read`; without `inventory:history` the request of a job that
runs a command is [shortened](../permissions.md#commands-in-the-activity-log). Cancelling a job and deleting a schedule need
`rpc:invoke`. Starting a job and creating a schedule need it too and, for
a method of a system plugin, the permission of the matching operation
([permissions](../permissions.md#calling-a-plugin-by-id-and-method)):
`hosts:scan` for `config_audit` and `security_scan`. A schedule whose creator no longer
holds them is disabled when it fires.

| Method   | Path                                                 | Purpose                                            |
|----------|------------------------------------------------------|----------------------------------------------------|
| `POST`   | `/api/v1/projects/{pid}/resumable-jobs`              | Start: `{agent_id, plugin_id, method, request?, pause_ms?}` |
| `GET`    | `/api/v1/projects/{pid}/resumable-jobs`              | List, newest first. Filters: `agent_id`, `host_id`, `plugin_id`, `method`, `state`, `limit` |
| `GET`    | `/api/v1/projects/{pid}/resumable-jobs/{jid}`        | One job, with its latest `result`                  |
| `POST`   | `/api/v1/projects/{pid}/resumable-jobs/{jid}/cancel` | Cancel (`409` if already finished)                 |
| `POST`   | `/api/v1/projects/{pid}/resumable-job-schedules`     | Create: `{agent_id?, plugin_id, method, request?, pause_ms?, every, first_run_at_ms?}` |
| `GET`    | `/api/v1/projects/{pid}/resumable-job-schedules`     | List (`agent_id` also returns project-wide ones)   |
| `DELETE` | `/api/v1/projects/{pid}/resumable-job-schedules/{sid}` | Delete. Jobs it started keep running.            |

## Config audit

The audit leaves out, without a note, files that a [rule about owners](SECURITY.md) keeps from it.

The pair `com.platypus.sys-config-audit` / `config_audit` goes through
the typed `ConfigAudit` RPC. The stored request is the protojson form
of `ConfigAuditRequest`, for example `{"auditor_ids": ["webapp.config"]}`.
When the job completes, the server saves the final result in
`host_config_audits`, so the Config audit view
shows it. The audit's start time and elapsed time cover the whole job.
`POST /projects/{pid}/hosts/{hid}/config-audit` starts this job, also for some
auditors only, needs `hosts:scan` alone, and answers `202` with the job.

Since sys-config-audit 3.1.0 the plugin spreads a large audit over
segments. Each segment stops after 30 s or 50,000 directory entries,
whichever comes first (`segment.max_ms` / `segment.max_entries` in the
plugin config), saves its queue in host_kv under `cfgaudit.*` keys and
returns the cumulative result with a continuation token. The pause
between segments is the server's.

Each `AuditorResult` carries a `coverage` block (roots, derived app
dirs, dirs excluded / truncated / unreadable, processes, segments,
notes). An auditor that did not cover its whole scope reports status
`truncated`, which the UI shows as "incomplete", never as clean. The
plugin needs the `kv` capability to resume; without it a segmented
audit ends after its first segment with status `truncated`.

## Security scan

`POST /projects/{pid}/hosts/{hid}/security-scan` does the same with `security_scan` of
`com.platypus.sys-security`, or `com.platypus.sys-security-windows` for a host with Windows. The scan
is one segment, and its result is saved in `host_security_scans`.
