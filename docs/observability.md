# Observability: metrics, probes, logs, tracing and profiling

`platypus-server` exposes Kubernetes-style health probes, Prometheus
metrics and Go pprof profiles, writes JSON logs (its own and the lines
its agents forward), and can export OpenTelemetry traces and logs and
push continuous profiles to Pyroscope. The agent can optionally do the
same. Tracing, OTLP log export and the profile push are off by default
on both.

* [Listeners](#listeners), [probes](#probe-contract),
  [server metrics](#server-metrics), [agent metrics](#agent-metrics)
* [Logging](#logging) (agent log forwarding, labels, Loki, Promtail,
  Alloy, Fluent Bit, Vector, OTLP)
* [Tracing](#tracing) (OpenTelemetry: Tempo, Jaeger, any OTLP backend)
* [Profiling](#profiling) (pprof, Pyroscope, Grafana Alloy)

For a ready-made local stack (Prometheus, Grafana with dashboards,
Loki, Tempo and Pyroscope, wired to the server), see the
`observability` profile in [Docker Compose](deploy-compose.md#observability-profile);
on Kubernetes, the Helm chart's [observability stack](deploy-kubernetes.md#observability).
The dashboards are in `deploy/grafana/dashboards`.

## Listeners

| Listener | Address | Serves |
|---|---|---|
| Main (public) | `--listen` | `/livez`, `/healthz`, `/readyz` (plus the API and Web UI) |
| Ops (internal) | `--metrics-listen` / `PLATYPUS_METRICS_LISTEN`, default `127.0.0.1:9464` | `/metrics`, `/debug/pprof/`, `/livez`, `/healthz`, `/readyz` |

Metrics describe the fleet: agent counts, plugin usage and error rates.
Profiles expose code paths, memory contents by allocation site and
symbol names. Both are therefore **never** served on the public
listener. The ops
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

The ops listener runs on its own `http.ServeMux`; see
[Profiling](#profiling) for the pprof endpoints it serves.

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
| `database` | a ping of the database succeeds |
| `migrations` | the version in `schema_migrations` is not older than the one this binary needs; if it is newer, its contract migrations must also allow this binary |
| `data_dir` | a temp file can be created, written and removed in `--data-dir`. The result is cached for 5 s, so frequent probes cannot hammer the disk |
| `objects` | only with `--objects-backend s3`: a `HEAD` of one key in the bucket answers (found or not found). Cached for 10 s. See [object storage](object-storage.md) |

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
| `platypus_log_ingest_lines_total` | counter | `level` = `debug`, `info`, `warn`, `error`; `source` = `agent`, `plugin` | Forwarded log lines accepted from agents ([logging](#logging)). |
| `platypus_log_ingest_bytes_total` | counter | | Wire bytes of accepted forwarded lines. |
| `platypus_log_ingest_dropped_total` | counter | `reason` = `rate_limited`, `below_level`, `batch_too_large` | Forwarded lines the server discarded: over an agent's line or byte budget, under the project's level, or in an oversized batch. |
| `platypus_log_ingest_truncated_total` | counter | | Forwarded lines the server cut to its size bounds. |
| `platypus_log_ingest_streams` | gauge | | Agents with an open log forwarding stream. |
| `platypus_agent_logs_dropped_total` | counter | `reason` = `buffer_full`, `rate_limited` | Lines agents report they could not forward, summed over agents. |
| `platypus_agent_logs_truncated_total` | counter | | Lines agents report they cut to size, summed over agents. |
| `platypus_objects_operations_total` | counter | `backend` = `local`, `s3`; `op` = `put`, `get`, `stat`, `delete`, `list`; `result` = `ok`, `not_found`, `error` | [Object store](object-storage.md) operations. |
| `platypus_objects_operation_duration_seconds` | histogram | `backend`, `op` | Object store latency. A `get` lasts until its body is closed. |
| `platypus_objects_bytes_total` | counter | `backend`, `op` = `put`, `get` | Bytes written to and read from the object store. |
| `platypus_cluster_replica_info` | gauge | `replica` | Always 1 with `--cluster`; carries the replica id ([multi-replica](design/multi-replica.md#observability)). |
| `platypus_cluster_leader` | gauge | | 1 while this replica holds the leader lease and runs the singleton work. |
| `platypus_cluster_leader_changes_total` | counter | | Times this replica gained or lost the leader lease. |
| `platypus_cluster_forwarded_streams_total` | counter | `direction` = `in`, `out`; `kind` = `agent_stream`, `http`; `result` = `ok`, `not_here`, `error` | Agent streams and requests forwarded between replicas. |
| `platypus_cluster_forward_open_seconds` | histogram | `kind` | Time to open a forwarded stream on the replica holding the agent. |
| `platypus_cluster_bus_events_total` | counter | `direction` = `in`, `out`; `result` = `ok`, `error`, `dropped` | Cross-replica bus events. |
| `platypus_cluster_replicas_live` | gauge | | Replicas with a recent heartbeat. |
| `platypus_inventory_stored_rows` | gauge | `kind` = `env_snapshot`, `command_history`, `ssh_audit`, `ssh_key`, `auth_event`, `autostart_entry`, `container`, `container_image`, `credential_files`, `network_security`, `package_audit`, `hardware`, `developer_tools`, `git_repositories`, `file_version`, `file_content`, `neighbours`, `services`, `backups` | Stored [host inventory](host-inventory.md#storage-lifecycle) rows, as of the last inventory GC sweep (leader only). |
| `platypus_inventory_stored_bytes` | gauge | `kind` = `env_snapshot`, `env_snapshot_raw`, `command_history`, `ssh_audit`, `ssh_key`, `auth_event`, `autostart_entry`, `container`, `container_image`, `credential_files`, `network_security`, `package_audit`, `hardware`, `developer_tools`, `git_repositories`, `file_version`, `file_content`, `neighbours`, `services`, `backups` | Stored inventory payload bytes; `env_snapshot_raw` is the uncompressed size of the stored snapshots. |
| `platypus_inventory_gc_duration_seconds` | histogram | | Duration of one inventory GC sweep. |
| `platypus_inventory_gc_deleted_total` | counter | `reason` = `retention`, `per_host_cap`, `unused` | Rows the inventory GC deleted; `unused` are contents of watched files that no version has any more. |
| `platypus_db_query_duration_seconds` | histogram | `query` = `ping`, `schema_version`, `agents_enrolled`, `resumable_jobs` | Latency of the server's own probe and metrics queries. This is a cheap proxy for database latency. |
| `go_sql_*{db_name="platypus"}` | various | `db_name` | `database/sql` pool statistics (`collectors.NewDBStatsCollector`): open, in-use and idle connections, wait count and duration, closed-connection counters. |
| `go_*` | various | | Go runtime (goroutines, GC, memory). |
| `process_*` | various | | Process CPU, memory, file descriptors and start time. |
| `promhttp_metric_handler_errors_total` | counter | `cause` | Errors while serving `/metrics`. |

The scrape-time families (`platypus_agents_enrolled`,
`platypus_resumable_jobs`, `platypus_db_schema_version`) query the
database with a 2 s timeout. If a query fails, its family is left out of that
scrape; the rest of the scrape still succeeds.
`platypus_agents_enrolled` is absent while no host is enrolled.

## Agent metrics

`platypus-agent` serves metrics only when asked:

| Flag | Env | Meaning |
|---|---|---|
| `--metrics-listen HOST:PORT` | `PLATYPUS_AGENT_METRICS_LISTEN` | Serve `/metrics`, `/livez` and `/debug/pprof/` (plain HTTP). Off by default. |
| `--metrics-allow-remote` | `PLATYPUS_AGENT_METRICS_ALLOW_REMOTE` | Allow a non-loopback address. Without this flag, the agent refuses to start with anything other than `127.0.0.1`, `[::1]` or `localhost`. |

| Metric | Type | Labels | Meaning |
|---|---|---|---|
| `platypus_agent_build_info` | gauge | `version`, `go_version` | Always 1. |
| `platypus_agent_link_state` | gauge | `state` = `disconnected`, `connecting`, `connected` | 1 for the current link state, 0 for the others. |
| `platypus_agent_link_attempts_total` | counter | `result` = `ok`, `pending`, `rejected`, `denied`, `error` | Link attempts to the server. |
| `platypus_agent_plugin_calls_total` | counter | `plugin`, `method`, `result` = `ok`, `error` | Plugin calls served by this agent. Calls refused before dispatch (plugin not installed or disabled, method not declared) are labelled `other`/`other`. |
| `platypus_agent_plugin_call_duration_seconds` | histogram | `plugin`, `method` | Plugin call latency on the agent. |
| `platypus_agent_plugin_pool_max_instances` | gauge | `plugin` | Cap of the plugin's wasm instance pool: 4, or the manifest's `resources.max_instances`, lowered so instances × `max_memory_mb` fit in 512 MiB. |
| `platypus_agent_plugin_pool_instances` | gauge | `plugin` | Live instances, idle or in use. Instances are made on demand; 0 for a plugin nobody used for 5 minutes. |
| `platypus_agent_plugin_pool_in_use` | gauge | `plugin` | Instances serving a call or stream now. |
| `platypus_agent_plugin_pool_wait_seconds` | histogram | `plugin` | Time calls and streams waited for a free instance. Sustained waits mean the pool is saturated (for example by long streams). |
| `platypus_agent_log_forward_sent_total` | counter | | Log lines written to the forwarding stream. |
| `platypus_agent_log_forward_dropped_total` | counter | `reason` = `buffer_full`, `rate_limited` | Log lines this agent could not forward. |
| `platypus_agent_log_forward_truncated_total` | counter | | Log lines cut to the size bounds before forwarding. |
| `platypus_agent_log_forward_buffered_lines`, `platypus_agent_log_forward_buffered_bytes` | gauge | | What waits in the forwarding buffer (for example while the link is down). |
| `go_*`, `process_*` | various | | Go runtime and process metrics. |

## Logging

### Server log output

`platypus-server` writes one JSON object per line to **stdout**, for
the container runtime or the service manager to collect. Every line
has `time`, `level`, `msg`, `service` (`platypus-server`), `version`
and `hostname`, plus `trace_id`/`span_id` while a span is active
([log correlation](#log-correlation)). Lines from libraries that log
through Go's `log` or `log/slog` defaults (mesh discovery, for
example) are written the same way; nothing goes to stderr.

| Flag | Env | Default | Meaning |
|---|---|---|---|
| `--log-level` | `PLATYPUS_LOG_LEVEL` | `info` | Minimum level of the server's own lines. Forwarded agent lines follow each project's forwarding level instead. |
| `--log-file` | `PLATYPUS_LOG_FILE` | empty | Also write the same JSON to this file (mode 0600). Empty means stdout only. The Docker image and the Compose files set it empty. |
| `--log-file-max-size` | `PLATYPUS_LOG_FILE_MAX_SIZE` | `100` | Rotate the file once it would grow past this many MiB. |
| `--log-file-max-backups` | `PLATYPUS_LOG_FILE_MAX_BACKUPS` | `5` | Rotated copies to keep: `<file>.1` is the newest, `<file>.5` the oldest. `0` keeps none. |

Rotation is size-based and done in-process (rename the file to `.1`,
shift the older copies, reopen), so `logrotate` with `copytruncate`
is not needed. It has no compression and no age limit; use a
collector if you need either.

The agent writes its own log to **stderr**, as JSON by default.
`--log-format text` (`PLATYPUS_AGENT_LOG_FORMAT=text`) switches to
`key=value` text, for reading by hand. The agent's `--log-level` and
format only affect stderr; what it forwards is set by the server.

### Agent log forwarding

Each agent sends its own log lines and its plugins' log lines to the
server it is linked to, over the existing encrypted agent link (a
`STREAM_TYPE_LOG_FORWARD` stream inside the Noise session; nothing
else is opened). The server:

* writes each line to its own log output (stdout, the log file when
  set, and OTLP when [log export](#otlp-log-export) is on), with the
  labels below, so one collector covers the server and every agent;
* keeps the most recent lines per host in memory, served to the Web
  UI (host page, **Logs & plugins → Logs**; and a plugin's **Logs**
  drawer) by `GET /api/v1/projects/:pid/hosts/:hid/logs`. This window
  is not stored: it is empty after a server restart, and long-term
  storage is the collector's job.

Agents advertise the `log_forward` capability. An agent without it
(installed before this feature) keeps working; the host page says its
logs are not forwarded.

**Levels.** Each project has a forwarding level, `warn` by default:
lines at that level and above are forwarded. Project admins change it
in the project's **Settings → Data collection** (or `PATCH /api/v1/projects/:pid`
with `{"log_forward_level": "info"}`); the server pushes it to every
connected agent at once, without a reinstall or restart.

| Level | Forwarded |
|---|---|
| `off` | nothing |
| `error` | errors |
| `warn` (default) | warnings and errors: failed links, plugin crashes, refused calls |
| `info` | also routine events: link up, plugin loaded, RPCs served |
| `debug` | everything; noisy, for troubleshooting one project |

**Labels.** A forwarded line keeps its own `time` (when the server
wrote it), `level` and `msg`, and gets:

| Key | Value |
|---|---|
| `service` | `platypus-agent` (server lines have `platypus-server`) |
| `source` | `agent` or `plugin` |
| `project` | project id |
| `host_id` | host id (stable across reinstalls of the same host row) |
| `hostname` | the host's hostname, lower-cased |
| `agent_id` | the agent's id |
| `agent_version` | the agent's build version |
| `plugin` | the plugin id (only when `source` is `plugin`) |
| `agent_time` | when the agent logged the line |
| `attrs` | the line's own key/value fields, as an object |

Label values are normalised so they are safe as Loki or Prometheus
labels: at most 64 bytes, characters outside `A-Z a-z 0-9 . _ + -`
replaced with `_`, empty values become `unknown`, plugin ids and
hostnames lower-cased. Index (promote to stream labels) only the
bounded ones: `service`, `source`, `level`, `project`, and if you have
few hosts `hostname`. Keep `host_id`, `agent_id`, `plugin` and
`attrs` as structured metadata or log content.

Example (one line on server stdout, wrapped here):

```json
{"time":"2026-12-16T10:00:01.52Z","level":"WARN","msg":"plugin call failed",
 "service":"platypus-agent","source":"plugin","project":"5b1d...","host_id":"9f0e...",
 "hostname":"web-01","agent_id":"a1b2...","agent_version":"v2.4.0","plugin":"com.example.scan",
 "agent_time":"2026-12-16T10:00:01.31Z","attrs":{"error":"permission denied"}}
```

**Limits.** Forwarding never blocks the agent and never takes the
link down; lines that do not fit are dropped and counted.

| Where | Limit | Default |
|---|---|---|
| line | message | 4 KiB (cut on a UTF-8 boundary) |
| line | fields | 16, keys 64 bytes, values 512 bytes |
| agent | buffer | 2000 lines or 1 MiB; the oldest lines are evicted first (`buffer_full`) |
| agent | rate | 50 lines/s, bursts of 500 (`rate_limited`) |
| agent | batch | 200 lines or 128 KiB, sent at least every second |
| server | per agent | 100 lines/s (bursts of 1000) and 256 KiB/s (bursts of 1 MiB) (`rate_limited`) |
| server | batch | 1000 lines (`batch_too_large`) |
| server | recent window | 1000 lines or 512 KiB per host |

While the link is down the agent keeps buffering within these bounds
and sends what is still buffered after it reconnects. A batch is only
removed from the buffer once written, so a line can arrive twice if
the link breaks mid-write. The agent reports its drop counts to the
server, which exports them summed over agents as
`platypus_agent_logs_dropped_total{reason}`; per-agent counts are on
the agent's own `/metrics` (`platypus_agent_log_forward_*`). See
[server metrics](#server-metrics) for the ingest counters.

### Collectors

Any collector that reads container or journald output works. Parse
each line as JSON and keep the result as structured data.

Promtail (Docker service discovery to Loki):

```yaml
scrape_configs:
  - job_name: platypus
    docker_sd_configs: [{ host: unix:///var/run/docker.sock }]
    relabel_configs:
      - source_labels: [__meta_docker_container_name]
        regex: /.*platypus-server.*
        action: keep
    pipeline_stages:
      - json:
          expressions: { level: level, service: service, source: source, project: project, hostname: hostname }
      - labels: { level: "", service: "", source: "", project: "" }
      - structured_metadata: { hostname: "" }
```

Grafana Alloy:

```alloy
discovery.docker "platypus" { host = "unix:///var/run/docker.sock" }
loki.source.docker "platypus" {
  host       = "unix:///var/run/docker.sock"
  targets    = discovery.docker.platypus.targets
  forward_to = [loki.process.platypus.receiver]
}
loki.process "platypus" {
  stage.json   { expressions = { level = "", service = "", source = "", project = "" } }
  stage.labels { values = { level = "", service = "", source = "", project = "" } }
  forward_to = [loki.write.default.receiver]
}
loki.write "default" { endpoint { url = "http://loki:3100/loki/api/v1/push" } }
```

Fluent Bit (systemd unit, to Loki):

```ini
[INPUT]
    Name            systemd
    Systemd_Filter  _SYSTEMD_UNIT=platypus-server.service
[FILTER]
    Name      parser
    Match     *
    Key_Name  MESSAGE
    Parser    json
[OUTPUT]
    Name        loki
    Match       *
    Host        loki
    labels      job=platypus
    label_keys  $service,$source,$level,$project
```

Vector:

```toml
[sources.platypus]
type = "docker_logs"
include_containers = ["platypus-server"]

[transforms.parse]
type = "remap"
inputs = ["platypus"]
source = ". = merge(., object!(parse_json!(.message)))"

[sinks.loki]
type = "loki"
inputs = ["parse"]
endpoint = "http://loki:3100"
encoding.codec = "json"
labels.service = "{{ service }}"
labels.source = "{{ source }}"
labels.level = "{{ level }}"
labels.project = "{{ project }}"
```

### OTLP log export

The server can also send its log lines, forwarded agent lines
included, to an OTLP receiver (an OpenTelemetry Collector, Grafana
Alloy, or Loki 3's native OTLP endpoint). It is **off by default** and
turns on by the same rule as [tracing](#turning-it-on), with the logs
variables:

* `OTEL_LOGS_EXPORTER=otlp`, or
* `OTEL_EXPORTER_OTLP_ENDPOINT` or `OTEL_EXPORTER_OTLP_LOGS_ENDPOINT`
  set while `OTEL_LOGS_EXPORTER` is unset.

`OTEL_LOGS_EXPORTER=none` or `OTEL_SDK_DISABLED=true` keeps it off;
any other `OTEL_LOGS_EXPORTER` value stops startup. The protocol is
`OTEL_EXPORTER_OTLP_LOGS_PROTOCOL` (else `OTEL_EXPORTER_OTLP_PROTOCOL`):
`http/protobuf` (default, `/v1/logs` is appended to the base endpoint)
or `grpc`. Headers, timeouts, compression and TLS come from the
standard `OTEL_EXPORTER_OTLP_LOGS_*` / `OTEL_EXPORTER_OTLP_*`
variables, and `OTEL_BLRP_*` tune the batch processor. The server logs
`log_export_started` when it is on.

Each record carries the same keys as the JSON line as log attributes
(`attrs` as a map), the severity, the active trace and span ids, and
the server's resource (`service.name=platypus-server`, unless
`OTEL_SERVICE_NAME` says otherwise). The export receives every
forwarded line the server accepts, and the server's own lines at
`--log-level` and above. Agents do not export logs over OTLP
themselves: their lines reach the backend through the server.

Straight to Loki (3.0 or later):

```sh
export OTEL_LOGS_EXPORTER=otlp
export OTEL_EXPORTER_OTLP_LOGS_ENDPOINT=http://loki:3100/otlp/v1/logs
```

With tracing already sending to an Alloy or Collector relay, setting
`OTEL_LOGS_EXPORTER=otlp` is enough: logs go to the same
`OTEL_EXPORTER_OTLP_ENDPOINT`. In Alloy, add
`logs = [otelcol.exporter.otlphttp.loki.input]` to the receiver's
`output` with an `otelcol.exporter.otlphttp "loki"` pointing at
`http://loki:3100/otlp`. To promote attributes such as `source` and
`project` to Loki stream labels, list them in Loki's
`limits_config.otlp_config.log_attributes` with `action: index_label`.

## Tracing

Both binaries can export OpenTelemetry traces over OTLP to Grafana
Tempo, Jaeger, an OpenTelemetry Collector, Grafana Alloy or any other
OTLP backend. Tracing is configured only through the standard
`OTEL_*` environment variables; there are no Platypus flags for it.

### Turning it on

Tracing is **off by default**. With it off, the global tracer provider
stays the OpenTelemetry no-op: no exporter is built, no goroutine or
connection is started, spans cost a few nanoseconds and nothing is
added to the agent link. It turns on when either:

* `OTEL_EXPORTER_OTLP_ENDPOINT` or `OTEL_EXPORTER_OTLP_TRACES_ENDPOINT`
  is set (and `OTEL_TRACES_EXPORTER` is unset), or
* `OTEL_TRACES_EXPORTER=otlp` (the exporter then uses its default
  endpoint, `localhost:4318` for HTTP or `localhost:4317` for gRPC).

`OTEL_TRACES_EXPORTER=none` or `OTEL_SDK_DISABLED=true` keeps it off
whatever else is set. The server logs `tracing_started` when it is on.

### Settings

| Variable | Default | Meaning |
|---|---|---|
| `OTEL_EXPORTER_OTLP_ENDPOINT` | | Base URL of the OTLP receiver, e.g. `http://tempo:4318` (HTTP) or `http://tempo:4317` (gRPC). For HTTP, `/v1/traces` is appended. An `http://` URL disables TLS. |
| `OTEL_EXPORTER_OTLP_TRACES_ENDPOINT` | | Like the above, for traces only. For HTTP it is the full URL (no path is appended). |
| `OTEL_TRACES_EXPORTER` | `otlp` when an endpoint is set | `otlp` or `none`. Anything else (`zipkin`, `console`, ...) stops startup with an error. |
| `OTEL_SDK_DISABLED` | `false` | `true` turns tracing off. |
| `OTEL_EXPORTER_OTLP_PROTOCOL`, `OTEL_EXPORTER_OTLP_TRACES_PROTOCOL` | `http/protobuf` | `http/protobuf` or `grpc`. `http/json` is not supported and stops startup. The traces-specific one wins. |
| `OTEL_EXPORTER_OTLP_HEADERS`, `OTEL_EXPORTER_OTLP_TRACES_HEADERS` | | Extra request headers, `key1=value1,key2=value2` (URL-encoded values), e.g. `Authorization=Basic%20...` or `X-Scope-OrgID=tenant`. |
| `OTEL_EXPORTER_OTLP_TIMEOUT`, `OTEL_EXPORTER_OTLP_TRACES_TIMEOUT` | `10000` | Export timeout in milliseconds. |
| `OTEL_EXPORTER_OTLP_COMPRESSION`, `OTEL_EXPORTER_OTLP_TRACES_COMPRESSION` | none | `gzip` to compress exports. |
| `OTEL_EXPORTER_OTLP_INSECURE`, `OTEL_EXPORTER_OTLP_TRACES_INSECURE` | `false` | `true` for plain-text gRPC to an endpoint without a scheme. |
| `OTEL_EXPORTER_OTLP_CERTIFICATE`, `OTEL_EXPORTER_OTLP_CLIENT_CERTIFICATE`, `OTEL_EXPORTER_OTLP_CLIENT_KEY` (and `_TRACES_` variants) | | PEM files: CA to trust, and a client certificate/key for mTLS. |
| `OTEL_SERVICE_NAME` | `platypus-server` / `platypus-agent` | `service.name` of every span. |
| `OTEL_RESOURCE_ATTRIBUTES` | | Extra resource attributes, e.g. `deployment.environment.name=prod,service.namespace=platypus`. `service.version` is set to the build version; `host.name` and the SDK attributes are added automatically. |
| `OTEL_TRACES_SAMPLER` | `parentbased_always_on` | `always_on`, `always_off`, `traceidratio`, `parentbased_always_on`, `parentbased_always_off` or `parentbased_traceidratio`. Any other value stops startup. |
| `OTEL_TRACES_SAMPLER_ARG` | `1.0` | Ratio for the `traceidratio` samplers, e.g. `0.1`. |
| `OTEL_BSP_SCHEDULE_DELAY`, `OTEL_BSP_EXPORT_TIMEOUT`, `OTEL_BSP_MAX_QUEUE_SIZE`, `OTEL_BSP_MAX_EXPORT_BATCH_SIZE` | `5000`, `30000`, `2048`, `512` | Batch span processor tuning. |
| `OTEL_SPAN_ATTRIBUTE_COUNT_LIMIT`, `OTEL_SPAN_EVENT_COUNT_LIMIT`, `OTEL_SPAN_LINK_COUNT_LIMIT`, `OTEL_ATTRIBUTE_VALUE_LENGTH_LIMIT` | SDK defaults | Span limits. |

Export failures are logged as `otel_error` warnings; they never fail a
request. Buffered spans are flushed (5 s at most) when the process
shuts down cleanly.

### Spans

| Span | Kind | Where | Attributes |
|---|---|---|---|
| `GET /api/v1/projects/:pid/hosts` (method + gin route template) | server | server, every HTTP request on the public listener except WebSocket upgrades (agent links, terminals, event streams) and `/livez`, `/healthz`, `/readyz` | `http.request.method`, `http.route`, `http.response.status_code`; status error on 5xx |
| `agent.rpc <method>`, `agent.rpc plugin_call <plugin>/<method>` | client | server, every RPC to an agent (`core.CallAgentRPC`) | `rpc.system=platypus`, `rpc.method`, `platypus.agent_id`, `platypus.plugin_id`, `platypus.plugin_method`, `platypus.rpc.result` (`ok`, `app_error`, `transport_error`, `agent_offline`); status error unless `ok` |
| `resumable.segment` | internal | server, one per segment of a resumable plugin job (a new trace per segment) | `platypus.job_id`, `platypus.agent_id`, `platypus.plugin_id`, `platypus.plugin_method`, `platypus.job_segment`, `platypus.segment_outcome`, `platypus.job_state` |
| `sql.conn.query`, `sql.conn.exec`, `sql.conn.begin_tx`, `sql.tx.commit`, ... | client | server, every database statement made **inside** one of the spans above (statements outside a trace, such as background sweeps and metric scrapes, make no span) | `db.system.name=sqlite` (`postgresql` on PostgreSQL), `db.query.text` (with `?` placeholders; bound arguments are never recorded) |
| `objects.put`, `objects.get`, `objects.stat`, `objects.delete`, `objects.list` | internal | server, every [object store](object-storage.md) operation inside a trace | `objects.backend`, `objects.key`, `objects.bytes` (bytes moved), `objects.size`, `objects.range_offset`, `objects.range_length`; status error on failure (not on a missing key) |
| `rpc.serve <method>` | server | agent, every RPC it serves; the child of the server's `agent.rpc` span | `rpc.system`, `rpc.method`, `platypus.correlation_id`; status error on an RPC-level error |
| `agent.stream <STREAM_TYPE>` | server | agent, a non-RPC stream (such as `STREAM_TYPE_FILE_SCAN`) whose header carried trace context; streams without one make no span | `platypus.correlation_id` |
| `plugin.call <plugin>/<method>` | internal | agent, every plugin call (the typed RPCs such as `list_dir` are plugin calls too) | `platypus.plugin_id`, `platypus.plugin_method`, `platypus.plugin_request_bytes`; status error when the call fails |

Request and response payloads, command lines, file contents and SQL
arguments are never recorded.

### Server to agent propagation

The server puts the W3C trace context (`traceparent`, `tracestate`,
`baggage`) of the calling span into the `trace_context` map of the
stream header it sends over the agent link (`StreamHeader.trace_context`
in `proto/v2/common.proto`). RPCs, and file-scan streams, carry it. The
agent continues that trace, so one API request shows the server's HTTP
span, its `agent.rpc` span, and the agent's `rpc.serve` and
`plugin.call` spans in one trace, even though each process exports to
its own endpoint.

* Server tracing on, agent tracing off: the agent ignores the header;
  the trace shows the server side only.
* Server tracing off, agent tracing on: the header is empty and each
  RPC the agent serves starts its own trace.
* The header carries propagation headers only; nothing is sent when
  the server has tracing off.

The public API also continues a `traceparent` sent by an HTTP client
(for example a reverse proxy or a load balancer that starts traces).

### Log correlation

While a span is active, log lines carry `trace_id` and `span_id`
(32 and 16 hex characters), so a backend such as Grafana can jump from
a log line to its trace. This applies to lines logged with the request
context, which includes the `rpc.call.*` lines on the server and the
`rpc.serve.*` lines on the agent. With tracing off the fields are
absent.

### Examples

Grafana Tempo (OTLP/HTTP on 4318, or gRPC on 4317):

```sh
export OTEL_EXPORTER_OTLP_ENDPOINT=http://tempo:4318
export OTEL_RESOURCE_ATTRIBUTES=deployment.environment.name=prod
platypus-server ...
```

Grafana Cloud Traces (OTLP gateway, basic auth with the stack's
instance id and an access-policy token):

```sh
export OTEL_EXPORTER_OTLP_ENDPOINT=https://otlp-gateway-prod-eu-west-2.grafana.net/otlp
export OTEL_EXPORTER_OTLP_HEADERS="Authorization=Basic%20$(printf '%s:%s' "$INSTANCE_ID" "$TOKEN" | base64 -w0)"
```

Jaeger (all-in-one accepts OTLP directly):

```sh
docker run -d --name jaeger -p 16686:16686 -p 4317:4317 -p 4318:4318 jaegertracing/all-in-one
export OTEL_EXPORTER_OTLP_ENDPOINT=http://localhost:4317 OTEL_EXPORTER_OTLP_PROTOCOL=grpc
```

Grafana Alloy as a local relay (the server or agent sends to Alloy on
`localhost:4318`, Alloy batches and forwards to Tempo):

```alloy
otelcol.receiver.otlp "default" {
  http { endpoint = "127.0.0.1:4318" }
  output { traces = [otelcol.processor.batch.default.input] }
}
otelcol.processor.batch "default" {
  output { traces = [otelcol.exporter.otlp.tempo.input] }
}
otelcol.exporter.otlp "tempo" {
  client { endpoint = "tempo:4317" }
}
```

Kubernetes (the server's pod):

```yaml
env:
  - name: OTEL_EXPORTER_OTLP_ENDPOINT
    value: http://alloy.monitoring.svc:4318
  - name: OTEL_TRACES_SAMPLER
    value: parentbased_traceidratio
  - name: OTEL_TRACES_SAMPLER_ARG
    value: "0.2"
```

Agents run on customer machines and never trace unless their own
environment sets these variables (for example in the systemd unit's
`Environment=` lines).

## Profiling

### pprof on the ops listener

The ops listener serves Go's `net/http/pprof` under `/debug/pprof/` on
the server whenever the ops listener is on, and on the agent only when
its `--metrics-listen` is set. It is never served on the public
listener.

| Path | Profile |
|---|---|
| `/debug/pprof/` | Index |
| `/debug/pprof/profile?seconds=N` | CPU profile (default 30 s) |
| `/debug/pprof/heap`, `/debug/pprof/allocs` | In-use and allocated memory |
| `/debug/pprof/goroutine` | Goroutine stacks (`?debug=2` for a full dump) |
| `/debug/pprof/mutex`, `/debug/pprof/block` | Lock contention and blocking (see below) |
| `/debug/pprof/threadcreate` | Thread creation |
| `/debug/pprof/trace?seconds=N` | Execution trace |
| `/debug/pprof/symbol` | Symbol lookup for `go tool pprof` |

`/debug/pprof/cmdline` is deliberately not served (404): the agent may
have been started with its install token on the command line.

The mutex and block profiles are empty unless sampling is on. It is
turned on (mutex fraction 5, block rate 10 µs) while a Pyroscope push
is running, and off otherwise, to keep the default overhead at zero.

```sh
go tool pprof http://127.0.0.1:9464/debug/pprof/profile?seconds=30
go tool pprof -http=:8080 http://127.0.0.1:9464/debug/pprof/heap
curl -s 'http://127.0.0.1:9464/debug/pprof/goroutine?debug=2' > goroutines.txt
```

Grafana Alloy can scrape these endpoints into Pyroscope (pull model,
nothing to configure on Platypus):

```alloy
pyroscope.scrape "platypus" {
  targets = [
    {"__address__" = "platypus-server-ops.platypus.svc:9464", "service_name" = "platypus-server"},
  ]
  forward_to = [pyroscope.write.default.receiver]
}
pyroscope.write "default" {
  endpoint { url = "http://pyroscope:4040" }
}
```

### Pushing to Pyroscope

Set `--pyroscope-url` and the process pushes CPU, heap (`alloc_objects`,
`alloc_space`, `inuse_objects`, `inuse_space`), goroutine, mutex
(`mutex_count`, `mutex_duration`) and block (`block_count`,
`block_duration`) profiles every 15 s with the official
[grafana/pyroscope-go](https://github.com/grafana/pyroscope-go) client
(Apache-2.0). The application name is the service (`platypus-server`
or `platypus-agent`); every profile carries the labels `service` and
`version`. Off by default; when off, no profiler goroutine runs and the
runtime's mutex/block sampling stays off.

Server settings (flag, environment or config-file key):

| Flag | Env | Meaning |
|---|---|---|
| `--pyroscope-url URL` | `PLATYPUS_PYROSCOPE_URL` | Pyroscope endpoint, e.g. `http://pyroscope:4040`, Grafana Cloud Profiles (`https://profiles-prod-001.grafana.net`) or an Alloy `pyroscope.receive_http` listener. Empty = off. Must be `http`/`https`, without credentials in the URL. |
| `--pyroscope-user USER` | `PLATYPUS_PYROSCOPE_USER` | Basic-auth user (Grafana Cloud: the stack's Profiles user id). |
| `--pyroscope-password PASSWORD` | `PLATYPUS_PYROSCOPE_PASSWORD` | Basic-auth password or token. Secret: redacted by `config print`. Must be set together with the user. |
| `--pyroscope-password-file PATH` | `PLATYPUS_PYROSCOPE_PASSWORD_FILE` | Read the password from a file (Docker / Kubernetes secret). Mutually exclusive with the above. |
| `--pyroscope-tenant ID` | `PLATYPUS_PYROSCOPE_TENANT` | `X-Scope-OrgID` for a multi-tenant Pyroscope. |

Agent settings: the same flags, with the `PLATYPUS_AGENT_` prefix on
the environment (`PLATYPUS_AGENT_PYROSCOPE_URL`,
`PLATYPUS_AGENT_PYROSCOPE_USER`, `PLATYPUS_AGENT_PYROSCOPE_PASSWORD`,
`PLATYPUS_AGENT_PYROSCOPE_PASSWORD_FILE`,
`PLATYPUS_AGENT_PYROSCOPE_TENANT`). Agents run on customer machines,
so the push is strictly opt-in there.

An invalid combination (bad URL, user without password, credentials
without a URL) stops startup with an error naming the setting. A
Pyroscope that is unreachable at runtime is logged as
`pyroscope_error` and never affects the process otherwise.

Example, self-hosted Pyroscope:

```sh
docker run -d --name pyroscope -p 4040:4040 grafana/pyroscope
PLATYPUS_PYROSCOPE_URL=http://localhost:4040 platypus-server ...
```

Example, Grafana Alloy receiving pushes and forwarding them (useful
for agents behind NAT that should not hold cloud credentials):

```alloy
pyroscope.receive_http "default" {
  http { listen_address = "0.0.0.0"  listen_port = 4040 }
  forward_to = [pyroscope.write.cloud.receiver]
}
pyroscope.write "cloud" {
  endpoint {
    url = "https://profiles-prod-001.grafana.net"
    basic_auth { username = "123456"  password = sys.env("GRAFANA_CLOUD_TOKEN") }
  }
}
```

Traces (Tempo) and profiles (Pyroscope) are separate pipelines: Tempo
stores traces only; continuous profiling always goes to Pyroscope,
either pushed as above or scraped from `/debug/pprof/` by Alloy.
