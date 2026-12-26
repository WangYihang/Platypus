# Observability: metrics, health checks, logs, tracing and profiling

The server has health checks and Prometheus metrics, and writes its log and that
of its agents as JSON. Traces, log export over OTLP and profiles for
Pyroscope are off until you set them up. An agent can do the same.

For a stack that is ready to use, with Prometheus, Grafana and its dashboards, Loki, Tempo and
Pyroscope, see [Docker Compose](deploy-compose.md#observability-profile) or
[Kubernetes](deploy-kubernetes.md#observability).

## Listeners

| Listener | Address | Serves |
|---|---|---|
| Public | `--listen` | `/livez`, `/healthz`, `/readyz`, the API and the web UI |
| Internal | `--metrics-listen` / `PLATYPUS_METRICS_LISTEN`, default `127.0.0.1:9464` | `/metrics`, `/debug/pprof/` and the health checks |

**The internal one has no password and no TLS**, and shows much about your hosts and
the server's memory. By default only the machine itself can reach it. In Kubernetes
set `0.0.0.0:9464`, and open the port only inside the cluster, never through the public Ingress.

`off` or an empty value switches it off. If its port is taken, the server does not start.

<a id="probe-contract"></a>

## Health checks

They need no login.

### `/livez` (alias `/healthz`)

Answers `200` as long as the server runs. In Kubernetes use it as `livenessProbe`.

### `/readyz`

Answers `200`, or `503` if a check below fails. Use it as `readinessProbe`, with a
period of 10 s and a timeout of 3 s or more.

| Check | Fails when |
|---|---|
| `database` | The database does not answer within 2 s. |
| `migrations` | Its structure is too old, or too new, for this server: see [upgrading](upgrading.md#the-two-release-rule). |
| `data_dir` | The server cannot write to `--data-dir`. If only its disk is full: `degraded`, see below. |
| `database_writes` | A server that starts cannot store anything. Later it is `degraded`, see below, until about 20 s after writes work again. |
| `objects` | The bucket does not answer; only with `--objects-backend s3`. |

A server that ran well and then can no longer save, such as when its [disk is
full](database.md#when-the-disk-of-the-server-is-full), stays ready: `200` with the status `degraded` for the check and for the whole. Pages,
terminals and commands still work, and a restart would lose the entries of the activity log that wait in memory. So watch
the status, not only the code.

The answer names the check and a short reason. The whole error is in the log, as
`readyz.check_failed`:

```
503 {"status":"fail","checks":{"data_dir":{"status":"fail","error":"data dir not writable"},"database":{"status":"ok"},"migrations":{"status":"ok"}}}
```

## Server status in the web UI

*Admin → Server status* says in one sentence whether the server is well, and has a row for each thing it checks. The status bar of every page
tells administrators how many problems there are.

| Row | Warning | Problem | Not known |
|---|---|---|---|
| Database, file storage | | The checks of `/readyz` above fail. | |
| Disk, one row each | Less than a tenth is free: at least 1 GB, at most 10 GB. | Less than 200 MB is free. | Its free space cannot be read. |
| Backup | Older than the setting `backup.warn_days`, or there is none. | | The database is [PostgreSQL](backup.md#postgresql-and-s3), which the server does not back up. |
| Alert channel | | The last message did not arrive. | Nothing was sent to it yet. |
| Replicas, with `--cluster` | One vanished without a proper stop; for 1 hour. | None runs the background work. | One is online, but says nothing of itself. |
| TLS certificate | It ends in 14 days; one that the server makes itself, in 5. | It has ended. | |
| Security updates | A newer version fixes a known security problem. | | GitHub has not answered for 3 days. |

- **Not known is never shown as good.** The row says how you find out.
- Warnings and problems are counted, but one cause counts once: if the disk is full and the database cannot write for that reason, that is one problem.
- "OK" for a channel means that its last message arrived. The row shows when that was.
- `backup.warn_days` = 0 takes the row of the backup away, and the setting `updates.notice` = off that of the security updates.
- "Since" is missing for what was already wrong when the server started, if it cannot know since when.
- With several replicas each checks its own disks, data directory and certificate once a minute, and the page shows those of all.
- Without `alerts:manage` in a project you see that one of its channels fails, but not which and why.

If the database does not answer at all, nobody can sign in and open this page: watch `/readyz` from outside as well.
For programs: `GET /api/v1/admin/checks`, with `admin:settings`.

## Server metrics

No metric has a host, an agent or a path as a label. Values that are rare or unknown are counted
as `other`. If the database does not answer, the metrics that come from it are missing.

| Metric | Labels | Meaning |
|---|---|---|
| `platypus_build_info` | `version`, `go_version` | Always 1. |
| `platypus_http_requests_total` | `route`, `method`, `code` | Requests on the public listener. |
| `platypus_http_request_duration_seconds` | `route`, `method` | How long they took. |
| `platypus_http_requests_in_flight` | | Open now, with agents and terminals. |
| `platypus_agents_connected` | | Agents connected to this server. |
| `platypus_agents_enrolled` | `os`, `agent_version` | Hosts that are not archived. Missing without any host. |
| `platypus_agent_link_connects_total` | `result` = `ok`, `pending`, `rejected`, `denied`, `error`, `handshake_failed` | Attempts of agents to connect. |
| `platypus_agent_link_disconnects_total` | `reason` = `peer_closed`, `server_closed`, `error` | Connections that ended. |
| `platypus_agent_link_displaced_total` | | Connections replaced by a newer one of the same agent. |
| `platypus_agent_rpc_calls_total` | `rpc_method`, `result` = `ok`, `app_error`, `transport_error`, `agent_offline` | Requests to agents. |
| `platypus_agent_rpc_duration_seconds` | `rpc_method` | How long they took. |
| `platypus_plugin_calls_total` | `plugin`, `method`, `result` as above | Calls of plugins on agents. |
| `platypus_plugin_call_duration_seconds` | `plugin`, `method` | How long they took. |
| `platypus_resumable_jobs` | `state` = `running`, `paused`, `done`, `failed`, `cancelled` | Long plugin jobs. |
| `platypus_resumable_segments_total` | `outcome` = `ok`, `agent_offline`, `plugin_error`, `transient_error`, `refused` | Their parts. `refused`: upgrade the agent. |
| `platypus_resumable_jobs_failed_total` | | Jobs that failed. |
| `platypus_db_schema_version` | | Version of the database structure. |
| `platypus_last_backup_timestamp_seconds` | | When the server was last [backed up](backup.md). Missing before the first time. |
| `platypus_db_file_size_bytes` | `file` = `db`, `wal` | Size of the SQLite files. |
| `platypus_db_query_duration_seconds` | `query` | Time of the server's own small queries, a hint how fast the database is. |
| `platypus_activity_lost_total` | `reason` = `queue_full`, `refused`, `server_ended` | Rows missing in the activity log. The server's log names each one: `activity.lost`. |
| `platypus_log_ingest_lines_total` | `level`, `source` = `agent`, `plugin` | [Log lines](#agent-log-forwarding) received from agents. |
| `platypus_log_ingest_bytes_total` | | Their size. |
| `platypus_log_ingest_dropped_total` | `reason` = `rate_limited`, `below_level`, `batch_too_large` | Lines that the server dropped. |
| `platypus_log_ingest_truncated_total` | | Lines that the server cut. |
| `platypus_log_ingest_streams` | | Agents that send their log now. |
| `platypus_agent_logs_dropped_total` | `reason` = `buffer_full`, `rate_limited` | Lines that agents dropped. |
| `platypus_agent_logs_truncated_total` | | Lines that agents cut. |
| `platypus_objects_operations_total` | `backend`, `op`, `result` = `ok`, `not_found`, `error` | Use of the [object store](object-storage.md). |
| `platypus_objects_operation_duration_seconds` | `backend`, `op` | How long it took. |
| `platypus_objects_bytes_total` | `backend`, `op` = `put`, `get` | Bytes written and read. |
| `platypus_inventory_stored_rows`, `platypus_inventory_stored_bytes` | `kind` | Size of the [host inventory](host-inventory.md), counted once an hour. With PostgreSQL the numbers of the command history and login events are estimates from 100,000 rows on. `env_snapshot_raw` is the size before compression. |
| `platypus_inventory_gc_deleted_total` | `reason` = `retention`, `per_host_cap`, `unused` | Old rows of it that were deleted. |
| `platypus_inventory_gc_duration_seconds` | | How long that took. |
| `platypus_db_writers_waiting` | | Transactions that wait to write: for others of this server, or for another server. Short peaks are normal; if it stays high, the database is slow or another server holds the lock. |
| `go_sql_*` | `db_name` = `platypus`, `platypus_writer`, `platypus_host_writers` | Connections to the database. With PostgreSQL, `platypus_writer` is the one for transactions that write, `platypus_host_writers` are those for login events and command history, and `platypus` are the others. |
| `go_*`, `process_*`, `promhttp_*` | | The program itself: memory, CPU, open files. |

With several replicas (`--cluster`) also:

| Metric | Labels | Meaning |
|---|---|---|
| `platypus_cluster_replica_info` | `replica` | Always 1. |
| `platypus_cluster_replicas_live` | | Replicas that run. |
| `platypus_cluster_leader` | | 1 on the replica that does the background work. |
| `platypus_cluster_leader_changes_total` | | How often this replica became that one or stopped being it. |
| `platypus_cluster_forwarded_streams_total` | `direction`, `kind` = `agent_stream`, `http`; `result` = `ok`, `not_here`, `error` | Requests passed between replicas. |
| `platypus_cluster_forward_open_seconds` | `kind` | How long it took to pass one on. |
| `platypus_cluster_bus_events_total` | `direction`, `result` = `ok`, `error`, `dropped` | Events between replicas. |

## Agent metrics

Off by default. Set `--metrics-listen HOST:PORT` (`PLATYPUS_AGENT_METRICS_LISTEN`) to
serve `/metrics`, `/livez` and `/debug/pprof/`, without password and TLS. For an
address that other machines can reach, the agent also needs
`--metrics-allow-remote` (`PLATYPUS_AGENT_METRICS_ALLOW_REMOTE`), or it does not start.

| Metric | Labels | Meaning |
|---|---|---|
| `platypus_agent_build_info` | `version`, `go_version` | Always 1. |
| `platypus_agent_link_state` | `state` = `disconnected`, `connecting`, `connected` | 1 for the state now. |
| `platypus_agent_link_attempts_total` | `result` | Attempts to connect. |
| `platypus_agent_plugin_calls_total` | `plugin`, `method`, `result` = `ok`, `error` | Calls of plugins. |
| `platypus_agent_plugin_call_duration_seconds` | `plugin`, `method` | How long they took. |
| `platypus_agent_plugin_pool_max_instances`, `platypus_agent_plugin_pool_instances`, `platypus_agent_plugin_pool_in_use` | `plugin` | How often a plugin can run at once (4 times, or 16 for one with streams, such as terminals), how many copies are loaded, and how many work now. |
| `platypus_agent_plugin_pool_wait_seconds` | `plugin` | Time that calls waited for a free copy. |
| `platypus_agent_log_forward_sent_total`, `platypus_agent_log_forward_dropped_total`, `platypus_agent_log_forward_truncated_total` | `reason` for the dropped ones | Log lines sent, dropped and cut. |
| `platypus_agent_log_forward_buffered_lines`, `platypus_agent_log_forward_buffered_bytes` | | Log that waits to be sent. |
| `go_*`, `process_*` | | The program itself. |

## Logging

### Server log output

The server writes one JSON object per line to **stdout**.

| Flag | Env | Default | Meaning |
|---|---|---|---|
| `--log-level` | `PLATYPUS_LOG_LEVEL` | `info` | Lowest level of the server's own lines. |
| `--log-file` | `PLATYPUS_LOG_FILE` | empty | Write the same to this file too (mode 0600). |
| `--log-file-max-size` | `PLATYPUS_LOG_FILE_MAX_SIZE` | `100` | Start a new file at this size, in MiB. |
| `--log-file-max-backups` | `PLATYPUS_LOG_FILE_MAX_BACKUPS` | `5` | How many old files to keep: `<file>.1` is the newest. |

You need no `logrotate`. Old files are not compressed and have no age limit.

The agent writes its log to **stderr**; `--log-format text`
(`PLATYPUS_AGENT_LOG_FORMAT=text`) makes it easier to read. Its `--log-level` does not
change what it sends to the server.

### Agent log forwarding

Agents send their log, and that of their plugins, to the server over their connection.
The server writes it to its own log. So if you collect the log of the server, you have all
of them.

The newest lines of a host are in the panel at the bottom of its page, under **Log**. At the
right, choose the agent or one plugin; a plugin that wrote something shows how many lines. They
are kept in memory only: after a restart of the server they are gone. Reading them needs
`hosts:logs`. The first entry, **Host preparation**, is about [how its plugins were
installed](hosts.md#a-new-host).

Each project sets which lines are sent, in **Settings → Data collection**:

| Level | Sent |
|---|---|
| `off` | nothing |
| `error` | errors |
| `warn` (default) | also warnings: failed connections, crashed plugins, refused calls |
| `info` | also what is normal: connected, plugin loaded, requests served |
| `debug` | everything. That is much; use it to look for a problem in one project |

A change works at once. If the page of a host says that its agent does not forward logs, install the
agent again.

What is too much is dropped and counted in the metrics:

| | Limit |
|---|---|
| A line | 4 KiB, and 16 fields of up to 512 bytes. The rest is cut |
| An agent | 50 lines a second, 500 at once |
| While the agent is offline | It keeps the newest 2000 lines or 1 MiB, and sends them later. A line can come twice |
| The page of a host | The last 1000 lines or 512 KiB |

### Labels

| Key | Value |
|---|---|
| `time`, `level`, `msg` | When the server wrote the line, how serious it is, the text |
| `service` | `platypus-server`, or `platypus-agent` for a line of an agent |
| `source` | `agent` or `plugin` |
| `project`, `host_id`, `agent_id` | Their ids |
| `hostname`, `agent_version` | |
| `plugin` | Id of the plugin, only for its lines |
| `agent_time` | When the agent wrote the line |
| `attrs` | Other fields of the line |
| `trace_id`, `span_id` | Only while [tracing](#tracing) is on |

In Loki, use only `service`, `source`, `level` and `project` as stream labels, and `hostname` if
you have few hosts. The others have too many values.

### Collectors

Any collector that reads the output of containers or journald works. Let it read each line as
JSON.

Grafana Alloy with Docker:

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

Fluent Bit with a systemd unit:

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

### OTLP log export

The server can also send its log, with that of the agents, to a receiver for OTLP. For Loki 3.0
or later:

```sh
export OTEL_LOGS_EXPORTER=otlp
export OTEL_EXPORTER_OTLP_LOGS_ENDPOINT=http://loki:3100/otlp/v1/logs
```

If [tracing](#tracing) already sends to an Alloy or Collector, `OTEL_LOGS_EXPORTER=otlp` alone is
enough. The other variables are those of tracing, with `LOGS` in place of `TRACES`. When it is on, the server
logs `log_export_started`.

## Tracing

Server and agent can send traces to Grafana Tempo, Jaeger, an OpenTelemetry Collector, Grafana
Alloy or anything else that takes OTLP. A trace shows what one request did on the server, in the
database and on the agent. It never has the content of requests, commands, files or SQL
values in it.

### Turning it on

Set the standard OpenTelemetry variables for the server:

```sh
export OTEL_EXPORTER_OTLP_ENDPOINT=http://tempo:4318
export OTEL_RESOURCE_ATTRIBUTES=deployment.environment.name=prod
platypus-server ...
```

It then logs `tracing_started`. If the traces cannot be sent, it logs `otel_error` and
goes on working.

An agent sends traces only if its own environment has these variables, for example in
`Environment=` of its systemd unit.

### Settings

| Variable | Default | Meaning |
|---|---|---|
| `OTEL_EXPORTER_OTLP_ENDPOINT` | | Where to send: `http://tempo:4318` (HTTP) or `http://tempo:4317` (gRPC). `http://` means without TLS. |
| `OTEL_EXPORTER_OTLP_TRACES_ENDPOINT` | | The same for traces only. For HTTP, the full address with its path. |
| `OTEL_EXPORTER_OTLP_PROTOCOL` | `http/protobuf` | Or `grpc`. |
| `OTEL_EXPORTER_OTLP_HEADERS` | | Such as `Authorization=Basic%20...` or `X-Scope-OrgID=tenant`. |
| `OTEL_EXPORTER_OTLP_CERTIFICATE` | | PEM file of the CA to trust. |
| `OTEL_TRACES_EXPORTER` | `otlp` with an endpoint | `none` keeps traces off. |
| `OTEL_SDK_DISABLED` | `false` | `true` switches off traces and log export. |
| `OTEL_TRACES_SAMPLER` | `parentbased_always_on` | To keep only a part, `parentbased_traceidratio`. |
| `OTEL_TRACES_SAMPLER_ARG` | `1.0` | That part, such as `0.1`. |
| `OTEL_SERVICE_NAME` | `platypus-server` / `platypus-agent` | |

The [other variables of OpenTelemetry](https://opentelemetry.io/docs/specs/otel/configuration/sdk-environment-variables/)
work too. `http/json`, exporters other than `otlp`, and unknown samplers do not: the server
says so and does not start.

For Grafana Cloud:

```sh
export OTEL_EXPORTER_OTLP_ENDPOINT=https://otlp-gateway-prod-eu-west-2.grafana.net/otlp
export OTEL_EXPORTER_OTLP_HEADERS="Authorization=Basic%20$(printf '%s:%s' "$INSTANCE_ID" "$TOKEN" | base64 -w0)"
```

## Profiling

Profiles show where the program uses CPU and memory. You need them when something is slow or when
somebody asks for them in a bug report.

### pprof on the ops listener

`/debug/pprof/` is on the [internal listener](#listeners) of the server, and on that of an agent
if you switched it on:

```sh
go tool pprof http://127.0.0.1:9464/debug/pprof/profile?seconds=30
go tool pprof -http=:8080 http://127.0.0.1:9464/debug/pprof/heap
curl -s 'http://127.0.0.1:9464/debug/pprof/goroutine?debug=2' > goroutines.txt
```

`mutex` and `block` are empty unless the program also sends to Pyroscope. Alloy can
fetch the profiles with `pyroscope.scrape`.

### Pushing to Pyroscope

With `--pyroscope-url` the server sends profiles every 15 s:

| Flag | Env | Meaning |
|---|---|---|
| `--pyroscope-url URL` | `PLATYPUS_PYROSCOPE_URL` | Such as `http://pyroscope:4040`, Grafana Cloud or an Alloy. Without credentials in it. |
| `--pyroscope-user USER` | `PLATYPUS_PYROSCOPE_USER` | Only together with the password. |
| `--pyroscope-password PASSWORD` | `PLATYPUS_PYROSCOPE_PASSWORD` | Password or token. |
| `--pyroscope-password-file PATH` | `PLATYPUS_PYROSCOPE_PASSWORD_FILE` | Read it from a file instead. |
| `--pyroscope-tenant ID` | `PLATYPUS_PYROSCOPE_TENANT` | `X-Scope-OrgID`, for a Pyroscope with tenants. |

An agent has the same flags; its variables begin with `PLATYPUS_AGENT_PYROSCOPE_`. If Pyroscope does
not answer, the program logs `pyroscope_error` and goes on working.
