# Observability: metrics, probes, tracing and profiling

`platypus-server` exposes Kubernetes-style health probes, Prometheus
metrics and Go pprof profiles, and can export OpenTelemetry traces and
push continuous profiles to Pyroscope. The agent can optionally do the
same. Tracing and the profile push are off by default on both.

* [Listeners](#listeners), [probes](#probe-contract),
  [server metrics](#server-metrics), [agent metrics](#agent-metrics)
* [Tracing](#tracing) (OpenTelemetry: Tempo, Jaeger, any OTLP backend)
* [Profiling](#profiling) (pprof, Pyroscope, Grafana Alloy)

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
| `--metrics-listen HOST:PORT` | `PLATYPUS_AGENT_METRICS_LISTEN` | Serve `/metrics`, `/livez` and `/debug/pprof/` (plain HTTP). Off by default. |
| `--metrics-allow-remote` | `PLATYPUS_AGENT_METRICS_ALLOW_REMOTE` | Allow a non-loopback address. Without this flag, the agent refuses to start with anything other than `127.0.0.1`, `[::1]` or `localhost`. |

| Metric | Type | Labels | Meaning |
|---|---|---|---|
| `platypus_agent_build_info` | gauge | `version`, `go_version` | Always 1. |
| `platypus_agent_link_state` | gauge | `state` = `disconnected`, `connecting`, `connected` | 1 for the current link state, 0 for the others. |
| `platypus_agent_link_attempts_total` | counter | `result` = `ok`, `pending`, `rejected`, `denied`, `error` | Link attempts to the server. |
| `platypus_agent_plugin_calls_total` | counter | `plugin`, `method`, `result` = `ok`, `error` | Plugin calls served by this agent. Calls refused before dispatch (plugin not installed or disabled, method not declared) are labelled `other`/`other`. |
| `platypus_agent_plugin_call_duration_seconds` | histogram | `plugin`, `method` | Plugin call latency on the agent. |
| `go_*`, `process_*` | various | | Go runtime and process metrics. |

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
| `sql.conn.query`, `sql.conn.exec`, `sql.conn.begin_tx`, `sql.tx.commit`, ... | client | server, every SQLite statement made **inside** one of the spans above (statements outside a trace, such as background sweeps and metric scrapes, make no span) | `db.system.name=sqlite`, `db.query.text` (with `?` placeholders; bound arguments are never recorded) |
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

Kubernetes (server Deployment):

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
