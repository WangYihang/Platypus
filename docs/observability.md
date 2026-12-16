# Observability: metrics and health probes

`platypus-server` exposes Kubernetes-style health probes and Prometheus
metrics. The agent can optionally expose its own metrics.

## Listeners

| Listener | Address | Serves |
|---|---|---|
| Main (public) | `--listen` | `/livez`, `/healthz`, `/readyz` (plus the API and Web UI) |
| Ops (internal) | `--metrics-listen` / `PLATYPUS_METRICS_LISTEN`, default `127.0.0.1:9464` | `/metrics`, `/livez`, `/healthz`, `/readyz` |

Metrics describe the fleet: agent counts, plugin usage and error rates.
They are therefore **never** served on the public listener. The ops
listener uses plain HTTP and has no authentication:

* With the single binary, the default binds loopback only. Scrape it
  from the same host, or through a tunnel.
* In Kubernetes, set `PLATYPUS_METRICS_LISTEN=0.0.0.0:9464` and expose
  that port on a cluster-internal Service (or a PodMonitor) only. Do
  not route it through the public Ingress.
* An empty value disables the ops listener: `--metrics-listen=`,
  `PLATYPUS_METRICS_LISTEN=` or `metrics-listen: ""` in the config file.
  `off` works anywhere and also disables it.

If the ops listener cannot bind (for example, the port is taken), the
server exits at startup.

The ops listener runs on its own `http.ServeMux`. Later operational
handlers, such as pprof (#417), are added to the same mux.

## Probe contract

All probes are `GET` requests, unauthenticated, and return
`Content-Type: application/json` and `Cache-Control: no-store`.

### `/livez` (alias `/healthz`)

The process is up and serving HTTP. It checks nothing else, so a slow
database never gets the pod restarted.

```
200 {"status":"ok"}
```

### `/readyz`

Runs every check, each with a 2 s timeout:

| Check | Passes when |
|---|---|
| `database` | a ping of the SQLite database succeeds |
| `migrations` | `schema_migrations` is at the version this binary migrates to |
| `data_dir` | a temp file can be created, written and removed in `--data-dir`. The result is cached for 5 s, so frequent probes cannot hammer the disk |

When every check passes, the probe answers `200`:

```
200 {"status":"ok","checks":{"data_dir":{"status":"ok"},"database":{"status":"ok"},"migrations":{"status":"ok"}}}
```

When any check fails, it answers `503`. Each failing check carries a
short reason. Reasons never include paths, addresses or driver errors;
those go to the server log as `readyz.check_failed` (logged once per
transition, with `readyz.check_recovered` when the check passes again):

```
503 {"status":"fail","checks":{"data_dir":{"status":"fail","error":"data dir not writable"},"database":{"status":"ok"},"migrations":{"status":"ok"}}}
```

Suggested Kubernetes settings: point `livenessProbe` at `/livez` and
`readinessProbe` at `/readyz` (period 10 s, timeout 3 s or more).

## Server metrics

All metrics come from a private registry, not the client library's
global one. Label values are bounded:

* HTTP routes are gin route templates (`/api/v1/projects/:pid/hosts`),
  never raw paths. Requests that match no route are labelled
  `unmatched`.
* HTTP methods outside GET/HEAD/POST/PUT/PATCH/DELETE/OPTIONS are
  labelled `other`.
* Results and reasons come from fixed sets. Fixed sets are pre-created
  at zero, plus `other`.
* A plugin id becomes a label only when it is a system plugin or a
  marketplace catalogue entry. At most 256 plugins and 32 methods per
  plugin get their own label; everything else is `other`.
* No metric is labelled by host, agent id or request path.

| Metric | Type | Labels | Meaning |
|---|---|---|---|
| `platypus_build_info` | gauge | `version`, `go_version` | Always 1. Carries the build. |
| `platypus_http_requests_total` | counter | `route`, `method`, `code` | Requests served by the main listener. |
| `platypus_http_request_duration_seconds` | histogram | `route`, `method` | Request latency. Protocol upgrades (WebSocket, status 101) are not observed. |
| `platypus_http_requests_in_flight` | gauge | | Requests being served, including open WebSockets (agent links, terminals). |
| `platypus_agents_connected` | gauge | | Agents with a live link to this server. |
| `platypus_agents_enrolled` | gauge | `os`, `agent_version` | Non-archived hosts. Values are lower-cased. The 16 most common of each dimension keep their own label; the rest are `other`. Missing values are `unknown`. |
| `platypus_agent_link_connects_total` | counter | `result` = `ok`, `pending`, `rejected`, `denied`, `error`, `handshake_failed` | Agent link attempts, by the welcome the server sent (or a failed Noise handshake). |
| `platypus_agent_link_disconnects_total` | counter | `reason` = `peer_closed`, `server_closed`, `error` | Established links that ended. |
| `platypus_agent_link_displaced_total` | counter | | Links replaced by a newer link from the same agent. |
| `platypus_agent_rpc_calls_total` | counter | `rpc_method`, `result` = `ok`, `app_error`, `transport_error`, `agent_offline` | Server-to-agent RPCs. `rpc_method` is the typed RPC name (`exec`, `list_dir`, `sys_info`, ... or `plugin_call`). |
| `platypus_agent_rpc_duration_seconds` | histogram | `rpc_method` | RPC latency. Offline calls are not observed. |
| `platypus_plugin_calls_total` | counter | `plugin`, `method`, `result` (as above) | Plugin calls dispatched to agents. A plugin that reports an error counts as `app_error`. |
| `platypus_plugin_call_duration_seconds` | histogram | `plugin`, `method` | Plugin call latency. Offline calls are not observed. |
| `platypus_resumable_jobs` | gauge | `state` = `running`, `paused`, `done`, `failed`, `cancelled` | Resumable plugin jobs by state, read from the store at scrape time. |
| `platypus_resumable_segments_total` | counter | `outcome` = `ok`, `agent_offline`, `plugin_error`, `transient_error`, `refused` | Segments the runner ran. `refused` means the agent needs an upgrade. |
| `platypus_resumable_jobs_failed_total` | counter | | Jobs the runner moved to `failed`. |
| `platypus_db_schema_version` | gauge | | Applied schema migration version. |
| `platypus_db_file_size_bytes` | gauge | `file` = `db`, `wal` | SQLite file sizes on disk. |
| `platypus_db_query_duration_seconds` | histogram | `query` = `ping`, `schema_version`, `agents_enrolled`, `resumable_jobs` | Latency of the server's own probe and metrics queries. This is a cheap proxy for database latency. |
| `go_sql_*{db_name="platypus"}` | various | `db_name` | `database/sql` pool statistics (`collectors.NewDBStatsCollector`): open, in-use and idle connections, wait count and duration, closed-connection counters. |
| `go_*` | various | | Go runtime (goroutines, GC, memory). |
| `process_*` | various | | Process CPU, memory, file descriptors and start time. |
| `promhttp_metric_handler_errors_total` | counter | `cause` | Errors while serving `/metrics`. |

The scrape-time families (`platypus_agents_enrolled`,
`platypus_resumable_jobs`, `platypus_db_schema_version`) query SQLite
with a 2 s timeout. If a query fails, its family is left out of that
scrape; the rest of the scrape still succeeds.
`platypus_agents_enrolled` is absent while no host is enrolled.

## Agent metrics

`platypus-agent` serves metrics only when asked:

| Flag | Env | Meaning |
|---|---|---|
| `--metrics-listen HOST:PORT` | `PLATYPUS_AGENT_METRICS_LISTEN` | Serve `/metrics` and `/livez` (plain HTTP). Off by default. |
| `--metrics-allow-remote` | `PLATYPUS_AGENT_METRICS_ALLOW_REMOTE` | Allow a non-loopback address. Without this flag, the agent refuses to start with anything other than `127.0.0.1`, `[::1]` or `localhost`. |

| Metric | Type | Labels | Meaning |
|---|---|---|---|
| `platypus_agent_build_info` | gauge | `version`, `go_version` | Always 1. |
| `platypus_agent_link_state` | gauge | `state` = `disconnected`, `connecting`, `connected` | 1 for the current link state, 0 for the others. |
| `platypus_agent_link_attempts_total` | counter | `result` = `ok`, `pending`, `rejected`, `denied`, `error` | Link attempts to the server. |
| `platypus_agent_plugin_calls_total` | counter | `plugin`, `method`, `result` = `ok`, `error` | Plugin calls served by this agent. Calls refused before dispatch (plugin not installed or disabled, method not declared) are labelled `other`/`other`. |
| `platypus_agent_plugin_call_duration_seconds` | histogram | `plugin`, `method` | Plugin call latency on the agent. |
| `go_*`, `process_*` | various | | Go runtime and process metrics. |
